package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
)

// B1240: signed pre-commit receipts; the run start audit trusts only them,
// and accepts a commit without one when every changed file is proven.

type b1240Found struct {
	Title string `json:"title"`
}

var b1240FullSha = regexp.MustCompile(`^[0-9a-f]{40}$`)

// audit runs run start (the hook audit) and returns the binnacle's found list.
func (f b1235Fix) audit(t *testing.T, run string) []b1240Found {
	t.Helper()
	f.cf(t, "run", "start", "--cwd", ".", "--run", run)
	bin := f.cf(t, "autopilot", "binnacle", "--run", run, "--json")
	var doc struct {
		Found []b1240Found `json:"found"`
	}
	if err := json.Unmarshal([]byte(bin), &doc); err != nil {
		t.Fatalf("binnacle: %v\n%s", err, bin)
	}
	f.cf(t, "run", "end", "--run", run)
	return doc.Found
}

// wantListed asserts the audit listed exactly sha, by its full 40-hex sha.
func b1240WantListed(t *testing.T, found []b1240Found, sha string) {
	t.Helper()
	if !b1240FullSha.MatchString(sha) {
		t.Fatalf("bad test sha %q", sha)
	}
	if len(found) != 1 || !strings.Contains(found[0].Title, "Commit "+sha+" ") {
		t.Fatalf("audit listed %d commit(s) %+v, want exactly 1: %s", len(found), found, sha)
	}
}

func (f b1235Fix) signedReceiptPath(parent, tree string) string {
	return filepath.Join(f.repo, ".git", "code-forge-hook", "receipts", config.Hash([]string{parent, tree}))
}

func (f b1235Fix) headPair(t *testing.T) (sha, parent, tree string) {
	t.Helper()
	return f.mustGit(t, f.repo, "rev-parse", "HEAD"), f.mustGit(t, f.repo, "rev-parse", "HEAD^"), f.mustGit(t, f.repo, "rev-parse", "HEAD^{tree}")
}

func TestB1240HandMadeReceiptIgnored(t *testing.T) {
	t.Run("plain reviewed file", func(t *testing.T) {
		f := b1235Setup(t)
		f.cf(t, "hook", "install")
		f.stage(t, "src/a.txt", "hello\nHAND-MADE-RECEIPT\n")
		f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "bypass")
		sha, parent, tree := f.headPair(t)
		// The receipt anyone can write: the B1077 plain text file.
		b460Write(t, filepath.Join(f.repo, ".git", "code-forge-hook", "passed", config.Hash([]string{parent, tree})), "reviewed\n")
		b1240WantListed(t, f.audit(t, "r-b1240-plain"), sha)
	})
	t.Run("signed receipt with one byte changed", func(t *testing.T) {
		f := b1235Setup(t)
		f.cf(t, "hook", "install")
		f.stage(t, "src/a.txt", "hello\nREVIEWED-THEN-EDITED\n")
		if code, text := f.git(t, f.repo, "commit", "-qm", "reviewed"); code != 0 {
			t.Fatalf("hook commit = %d\n%s", code, text)
		}
		if calls := f.callPackets(t); len(calls) != 1 {
			t.Fatalf("reviewer calls = %d, want 1", len(calls))
		}
		// The staged review's own ledger approval also proves these bytes;
		// drop it so only the receipt can vouch for the commit.
		f.writeLedger(t, "rvb553")
		sha, parent, tree := f.headPair(t)
		path := f.signedReceiptPath(parent, tree)
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			edited := strings.Replace(string(data), "via=reviewed", "via=reviewer", 1) // one byte: d -> r
			if edited == string(data) {
				t.Fatalf("receipt names no reviewed file:\n%s", data)
			}
			b460Write(t, path, edited)
		}
		b1240WantListed(t, f.audit(t, "r-b1240-edited"), sha)
		if readErr != nil {
			t.Fatalf("no signed receipt was written: %v", readErr)
		}
	})
}

func TestB1240SignedReceiptAccepted(t *testing.T) {
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	proven, reviewed := "hello\nPROVEN-B1240\nthree\n", "one\nREVIEWED-B1240\n"
	row := f.row(t, key, "review.approved", "src/a.txt", proven, nil)
	f.writeLedger(t, "rvb553", row)
	f.cf(t, "hook", "install")
	f.stage(t, "src/a.txt", proven)
	f.stage(t, "src/b.txt", reviewed)
	if code, text := f.git(t, f.repo, "commit", "-qm", "reviewed with hook"); code != 0 {
		t.Fatalf("hook commit = %d\n%s", code, text)
	}
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "REVIEWED-B1240") || strings.Contains(calls[0], "PROVEN-B1240") {
		t.Fatalf("reviewer calls = %d, want 1 for src/b.txt only", len(calls))
	}
	// The ledger rows (the block row and the staged review's own approval)
	// would also prove the files; drop them so only the receipt can vouch.
	f.writeLedger(t, "rvb553")
	if found := f.audit(t, "r-b1240-signed"); len(found) != 0 {
		t.Fatalf("audit listed %d commit(s) %+v, want 0", len(found), found)
	}
	_, parent, tree := f.headPair(t)
	data, err := os.ReadFile(f.signedReceiptPath(parent, tree))
	if err != nil {
		t.Fatalf("signed receipt: %v", err)
	}
	text := string(data)
	cut := strings.LastIndex(strings.TrimSuffix(text, "\n"), "\n") + 1
	body, macLine := text[:cut], strings.TrimSpace(text[cut:])
	signer, err := os.ReadFile(filepath.Join(f.home, ".code-forge", "store", "hook-receipt.key"))
	if err != nil {
		t.Fatalf("user hook signer: %v", err)
	}
	m := hmac.New(sha256.New, signer)
	m.Write([]byte(body))
	if want := "mac " + hex.EncodeToString(m.Sum(nil)); macLine != want {
		t.Fatalf("receipt MAC line = %q, want %q", macLine, want)
	}
	files := []string{}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "file ") {
			files = append(files, line)
		}
	}
	want := []string{
		"file " + strconv.Quote("src/a.txt") + " sha256=" + b1235Sha(proven) + " via=proven run=" + b1235Run + " mac=" + row["mac"].(string),
		"file " + strconv.Quote("src/b.txt") + " sha256=" + b1235Sha(reviewed) + " via=reviewed",
	}
	if len(files) != 2 || files[0] != want[0] || files[1] != want[1] {
		t.Fatalf("receipt file lines (%d) =\n%s\nwant\n%s", len(files), strings.Join(files, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(body, "parent "+parent+"\n") || !strings.Contains(body, "tree "+tree+"\n") {
		t.Fatalf("receipt does not name parent %s and tree %s:\n%s", parent, tree, body)
	}
}

func TestB1240CherryPicksOfProvenAccepted(t *testing.T) {
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	content := func(i int) string { return fmt.Sprintf("block file %d\nAPPROVED-%d\n", i, i) }
	file := func(i int) string { return fmt.Sprintf("src/p%d.txt", i) }
	// Block approvals name the review context a commit of the same new file
	// on main computes (parent: absent, HEAD's config, rules and lenses).
	rows := []map[string]any{}
	for i := 0; i < 11; i++ {
		rows = append(rows, f.row(t, key, "review.approved", file(i), content(i), nil))
	}
	f.writeLedger(t, "rvb553", rows...)
	f.mustGit(t, f.repo, "switch", "-qc", "block")
	for i := 0; i < 11; i++ {
		f.stage(t, file(i), content(i))
		if i == 10 {
			f.stage(t, "src/unproven.txt", "NOT-REVIEWED-ANYWHERE\n")
		}
		f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "block step "+strconv.Itoa(i))
	}
	f.mustGit(t, f.repo, "switch", "-q", "main")
	f.cf(t, "hook", "install")
	// Customer sample: lands cherry-pick each proven block commit (no hook run).
	for i := 0; i < 10; i++ {
		f.mustGit(t, f.repo, "cherry-pick", "block~"+strconv.Itoa(10-i))
	}
	if found := f.audit(t, "r-b1240-picks"); len(found) != 0 {
		t.Fatalf("after 10 proven cherry-picks the audit listed %d commit(s), want 0: %+v", len(found), found)
	}
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("reviewer calls = %d, want 0", len(calls))
	}
	// One more: a proven file and an unproven one.
	f.mustGit(t, f.repo, "cherry-pick", "block")
	unproven := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	b1240WantListed(t, f.audit(t, "r-b1240-picks-next"), unproven)
}
