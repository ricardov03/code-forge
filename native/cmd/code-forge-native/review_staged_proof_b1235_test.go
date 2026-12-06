package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/sign"
)

// B1235: a staged file whose exact bytes hold a valid signed approval (or
// answer) in this project's ledger is not sent to the reviewer again.

const b1235Run = "r-b1235-block"

// b1235Skip is one entry of the --json proven_skipped list.
type b1235Skip struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Run    string `json:"run"`
	MAC    string `json:"mac"`
}

type b1235Fix struct {
	b1077Fixture
	calls string // the fake reviewer's own call log, one packet per call
}

func b1235Setup(t *testing.T) b1235Fix {
	t.Helper()
	f := b1235Fix{b1077Setup(t), ""}
	f.calls = filepath.Join(f.dir, "reviewer-calls")
	approve := filepath.Join(f.bin, "approved-reviewer")
	b460Write(t, approve, b553Claude)
	if err := os.Chmod(approve, 0755); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nprintf '%s' \"$in\" | '"+approve+"'\n")
	return f
}

// callPackets is one packet per reviewer call, from the fake's log.
func (f b1235Fix) callPackets(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(f.calls)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(data), "===CALL===\n")
	return parts[1:]
}

// key writes the run's signer under the test HOME and returns it.
func (f b1235Fix) key(t *testing.T, run string) []byte {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*7 + len(run))
	}
	path := filepath.Join(f.home, ".code-forge", "runs", run+".key")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, key, 0600); err != nil {
		t.Fatal(err)
	}
	return key
}

func (f b1235Fix) ledgerPath(slug string) string {
	return filepath.Join(f.home, ".code-forge", "ledger", slug+".jsonl")
}

// row signs one ledger row for file at content with the run's key.
func b1235Row(t *testing.T, key []byte, event, file, content string, extra map[string]any) map[string]any {
	t.Helper()
	row := map[string]any{"event": event, "run": b1235Run, "block": "B1", "file": file, "content_hash": b1235Sha(content), "ts": "2026-12-05T00:00:00.000Z"}
	for k, v := range extra {
		row[k] = v
	}
	signed, err := sign.SignRow(row, key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

// context is the review context the staged review of the current index
// computes for file: HEAD's parent of file, the lens texts, HEAD's reviewer
// config, HEAD's rules and lessons, and no intent or acceptance. A block
// approval that names it was judged under the same context.
func (f b1235Fix) context(t *testing.T, file string) string {
	t.Helper()
	t.Setenv("HOME", f.home) // as the child review sees it
	head := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	tree, err := stagedIndexTree(f.repo)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := stagedConfig(f.repo, head, tree)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := stagedCacheFields(f.repo, head, tree, cfg, cliParsed{})
	if err != nil {
		t.Fatal(err)
	}
	parent := "absent"
	if data, ok := stagedTreeBlob(f.repo, head, file); ok {
		parent = b1235Sha(string(data))
	}
	return config.Hash([]string{"staged-proof-v1", file, parent, fields.Lens, fields.Reviewer, stagedContextHash(f.repo, head, cfg), fields.Acceptance})
}

// row signs a proving row that names the current review context of file.
func (f b1235Fix) row(t *testing.T, key []byte, event, file, content string, extra map[string]any) map[string]any {
	t.Helper()
	all := map[string]any{"review_context": f.context(t, file)}
	for k, v := range extra {
		all[k] = v
	}
	return b1235Row(t, key, event, file, content, all)
}

func b1235Sha(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (f b1235Fix) writeLedger(t *testing.T, slug string, rows ...map[string]any) {
	t.Helper()
	lines := ""
	for _, r := range rows {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		lines += string(data) + "\n"
	}
	path := f.ledgerPath(slug)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
}

func (f b1235Fix) stage(t *testing.T, file, content string) {
	t.Helper()
	b460Write(t, filepath.Join(f.repo, file), content)
	f.mustGit(t, f.repo, "add", "--", file)
}

// receipt is the receipt text for the commit of parent with tree.
func (f b1235Fix) receipt(t *testing.T, parent, tree string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.repo, ".git", "code-forge-hook", "passed", config.Hash([]string{parent, tree})))
	if err != nil {
		t.Fatalf("receipt for %s/%s: %v", parent, tree, err)
	}
	return string(data)
}

func (f b1235Fix) stagedReceiptNow(t *testing.T) string {
	t.Helper()
	return f.receipt(t, f.mustGit(t, f.repo, "rev-parse", "HEAD"), f.mustGit(t, f.repo, "write-tree"))
}

func b1235ProvenLine(r map[string]any) string {
	return "proven \"" + r["file"].(string) + "\" sha256=" + r["content_hash"].(string) + " run=" + r["run"].(string) + " mac=" + r["mac"].(string)
}

// stagedJSON runs review --staged --json and returns its proven_skipped list.
func (f b1235Fix) stagedJSON(t *testing.T) []b1235Skip {
	t.Helper()
	code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
	if code != 0 {
		t.Fatalf("review --staged = %d\n%s", code, text)
	}
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var out struct {
			OK      bool        `json:"ok"`
			Skipped []b1235Skip `json:"proven_skipped"`
		}
		if json.Unmarshal([]byte(line), &out) == nil && out.OK {
			return out.Skipped
		}
	}
	t.Fatalf("no ok JSON line:\n%s", text)
	return nil
}

func TestB1235ProvenFileSkipsReviewer(t *testing.T) {
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	content := "hello\nAPPROVED-IN-BLOCK\nthree\n"
	// The block's commit, made before any hook is installed.
	f.mustGit(t, f.repo, "switch", "-qc", "block")
	f.stage(t, "src/a.txt", content)
	f.mustGit(t, f.repo, "commit", "-qm", "block work")
	f.mustGit(t, f.repo, "switch", "-q", "main")
	row := f.row(t, key, "review.approved", "src/a.txt", content, map[string]any{"round": float64(1)})
	f.writeLedger(t, "rvb553", row)
	f.cf(t, "hook", "install", "--force")
	parent := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	// Customer sample: the approved content lands as a normal commit.
	f.mustGit(t, f.repo, "cherry-pick", "-n", "block")
	if code, text := f.git(t, f.repo, "commit", "-qm", "land block content"); code != 0 {
		t.Fatalf("commit with proven content refused: %d\n%s", code, text)
	}
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("reviewer calls = %d, want 0:\n%s", len(calls), strings.Join(calls, "\n"))
	}
	if after := f.mustGit(t, f.repo, "rev-parse", "HEAD^"); after != parent {
		t.Fatalf("commit parent = %s, want %s", after, parent)
	}
	got := f.receipt(t, parent, f.mustGit(t, f.repo, "rev-parse", "HEAD^{tree}"))
	if want := "reviewed\n" + b1235ProvenLine(row) + "\n"; got != want {
		t.Fatalf("receipt =\n%q\nwant\n%q", got, want)
	}
}

func TestB1235ProofFailsClosed(t *testing.T) {
	content := "hello\nPROVEN-BYTES\nthree\n"
	cases := []struct {
		name    string
		break_  func(t *testing.T, f b1235Fix, row map[string]any)
		refused bool // the ledger cannot be read: the commit is refused before any reviewer runs
	}{
		{"one changed byte", func(t *testing.T, f b1235Fix, row map[string]any) {
			f.stage(t, "src/a.txt", "hello\nPROVEN-BYTEs\nthree\n")
		}, false},
		{"edited MAC", func(t *testing.T, f b1235Fix, row map[string]any) {
			bad := map[string]any{}
			for k, v := range row {
				bad[k] = v
			}
			mac := row["mac"].(string)
			last := "0"
			if mac[len(mac)-1] == '0' {
				last = "1"
			}
			bad["mac"] = mac[:len(mac)-1] + last
			f.writeLedger(t, "rvb553", bad)
		}, false},
		{"run signer removed", func(t *testing.T, f b1235Fix, row map[string]any) {
			if err := os.Remove(filepath.Join(f.home, ".code-forge", "runs", b1235Run+".key")); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"waived row only", func(t *testing.T, f b1235Fix, row map[string]any) {
			key := f.key(t, b1235Run)
			f.writeLedger(t, "rvb553", f.row(t, key, "review.waived", "src/a.txt", content, map[string]any{"finding": "F1", "by": "human", "reason": "accepted"}))
		}, false},
		{"row from another project slug", func(t *testing.T, f b1235Fix, row map[string]any) {
			if err := os.Remove(f.ledgerPath("rvb553")); err != nil {
				t.Fatal(err)
			}
			f.writeLedger(t, "other-project", row)
		}, false},
		{"unreadable ledger file (a line that is not JSON) refuses the commit", func(t *testing.T, f b1235Fix, row map[string]any) {
			// The ledger reader stops at a broken line that is not the last one.
			data, err := os.ReadFile(f.ledgerPath("rvb553"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.ledgerPath("rvb553"), append([]byte("{not json\n"), data...), 0600); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"ledger file without read permission refuses the commit", func(t *testing.T, f b1235Fix, row map[string]any) {
			if os.Geteuid() == 0 {
				t.Skip("root reads a mode 000 file")
			}
			// The proving row sits in a rotated part the reader cannot open.
			rotated := filepath.Join(f.home, ".code-forge", "ledger", "rvb553.1.jsonl")
			if err := os.Rename(f.ledgerPath("rvb553"), rotated); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(rotated, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(rotated, 0600) })
		}, true},
		{"malformed ledger row", func(t *testing.T, f b1235Fix, row map[string]any) {
			data, err := os.ReadFile(f.ledgerPath("rvb553"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.ledgerPath("rvb553"), append([]byte("[\"not a row\"]\n"), data...), 0600); err != nil {
				t.Fatal(err)
			}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := b1235Setup(t)
			key := f.key(t, b1235Run)
			row := f.row(t, key, "review.approved", "src/a.txt", content, nil)
			f.writeLedger(t, "rvb553", row)
			f.stage(t, "src/a.txt", content)
			// The valid proof skips the file: the setup itself works.
			if skipped := f.stagedJSON(t); len(skipped) != 1 || skipped[0].File != "src/a.txt" || skipped[0].MAC != row["mac"] {
				t.Fatalf("valid proof: skipped = %+v, want src/a.txt with the row's MAC", skipped)
			}
			if calls := f.callPackets(t); len(calls) != 0 {
				t.Fatalf("valid proof: reviewer calls = %d, want 0", len(calls))
			}
			tc.break_(t, f, row)
			if tc.refused {
				code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
				if code != 1 || strings.Contains(text, "proven_skipped") || !strings.Contains(text, "the ledger of project rvb553 cannot be read") || !strings.Contains(text, "commit refused") {
					t.Fatalf("%s: review --staged = %d, want 1 (refused, no skip):\n%s", tc.name, code, text)
				}
				// Fail closed (C2): the proof check refuses before any reviewer
				// runs, and nothing is marked proven.
				if calls := f.callPackets(t); len(calls) != 0 {
					t.Fatalf("%s: reviewer calls = %d, want 0 (review refused before any call):\n%s", tc.name, len(calls), strings.Join(calls, "\n"))
				}
				return
			}
			if skipped := f.stagedJSON(t); len(skipped) != 0 {
				t.Fatalf("%s: skipped = %+v, want none", tc.name, skipped)
			}
			calls := f.callPackets(t)
			if len(calls) != 1 || !strings.Contains(calls[0], "src/a.txt") {
				t.Fatalf("%s: reviewer calls = %d, want 1 for src/a.txt:\n%s", tc.name, len(calls), strings.Join(calls, "\n"))
			}
			if got := f.stagedReceiptNow(t); got != "reviewed\n" {
				t.Fatalf("%s: receipt = %q, want no proven line", tc.name, got)
			}
		})
	}
}

func TestB1235AnsweredRowCounts(t *testing.T) {
	content := "hello\nANSWERED\nthree\n"
	t.Run("answered row skips", func(t *testing.T) {
		f := b1235Setup(t)
		key := f.key(t, b1235Run)
		row := f.row(t, key, "review.answered", "src/a.txt", content, map[string]any{"finding": "F1", "by_file": "src/b.txt", "by_hash": b1235Sha("one\n"), "ticket": "t-1"})
		f.writeLedger(t, "rvb553", row)
		f.stage(t, "src/a.txt", content)
		skipped := f.stagedJSON(t)
		if len(skipped) != 1 || skipped[0] != (b1235Skip{File: "src/a.txt", SHA256: b1235Sha(content), Run: b1235Run, MAC: row["mac"].(string)}) {
			t.Fatalf("skipped = %+v, want the answered row for src/a.txt", skipped)
		}
		if calls := f.callPackets(t); len(calls) != 0 {
			t.Fatalf("reviewer calls = %d, want 0", len(calls))
		}
		if got, want := f.stagedReceiptNow(t), "reviewed\n"+b1235ProvenLine(row)+"\n"; got != want {
			t.Fatalf("receipt = %q, want %q", got, want)
		}
	})
	t.Run("later non-approving review cancels the approval", func(t *testing.T) {
		f := b1235Setup(t)
		key := f.key(t, b1235Run)
		approved := f.row(t, key, "review.approved", "src/a.txt", content, nil)
		denied := b1235Row(t, key, "review.result", "src/a.txt", content, map[string]any{"approved": false, "status": "reviewed", "ticket": "t-2", "open": []any{map[string]any{"id": "F2", "severity": "major"}}})
		f.stage(t, "src/a.txt", content)
		// The approval alone proves the bytes.
		f.writeLedger(t, "rvb553", approved)
		if skipped := f.stagedJSON(t); len(skipped) != 1 || skipped[0].MAC != approved["mac"] {
			t.Fatalf("approval alone: skipped = %+v, want src/a.txt", skipped)
		}
		if calls := f.callPackets(t); len(calls) != 0 {
			t.Fatalf("approval alone: reviewer calls = %d, want 0", len(calls))
		}
		// A later non-approving review of the same bytes takes it back.
		f.writeLedger(t, "rvb553", approved, denied)
		if skipped := f.stagedJSON(t); len(skipped) != 0 {
			t.Fatalf("skipped = %+v, want none", skipped)
		}
		if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "src/a.txt") {
			t.Fatalf("reviewer calls = %d, want 1 for src/a.txt", len(calls))
		}
	})
}

func TestB1235MixedCommitReviewsUnproven(t *testing.T) {
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	a, b := "hello\nPROVEN-A\nthree\n", "one\nPROVEN-B\n"
	rowA := f.row(t, key, "review.approved", "src/a.txt", a, nil)
	rowB := f.row(t, key, "review.approved", "src/b.txt", b, nil)
	f.writeLedger(t, "rvb553", rowA, rowB)
	f.stage(t, "src/a.txt", a)
	f.stage(t, "src/b.txt", b)
	f.stage(t, "src/c.txt", "UNPROVEN-C\n")
	skipped := f.stagedJSON(t)
	if len(skipped) != 2 || skipped[0].File != "src/a.txt" || skipped[1].File != "src/b.txt" {
		t.Fatalf("skipped = %+v, want src/a.txt and src/b.txt", skipped)
	}
	calls := f.callPackets(t)
	if len(calls) != 1 {
		t.Fatalf("reviewer calls = %d, want 1:\n%s", len(calls), strings.Join(calls, "\n"))
	}
	if !strings.Contains(calls[0], "UNPROVEN-C") || strings.Contains(calls[0], "PROVEN-A") || strings.Contains(calls[0], "PROVEN-B") {
		t.Fatalf("the one call must carry only src/c.txt:\n%s", calls[0])
	}
	if got, want := f.stagedReceiptNow(t), "reviewed\n"+b1235ProvenLine(rowA)+"\n"+b1235ProvenLine(rowB)+"\n"; got != want {
		t.Fatalf("receipt =\n%q\nwant\n%q", got, want)
	}
}

// TestB1235ChangedContextReviewsAgain: the same bytes judged under other rules
// prove nothing. An approval that names no review context (rows written
// before B1235) proves nothing.
func TestB1235ChangedContextReviewsAgain(t *testing.T) {
	content := "hello\nSAME-BYTES\nthree\n"
	t.Run("same bytes, changed rules file", func(t *testing.T) {
		f := b1235Setup(t)
		base, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
		if err != nil {
			t.Fatal(err)
		}
		b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(base)+"context:\n  rules:\n    - rules.md\n")
		b460Write(t, filepath.Join(f.repo, "rules.md"), "RULE-ONE-B1235\n")
		f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore", "rules.md")
		f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "rules one")
		key := f.key(t, b1235Run)
		f.stage(t, "src/a.txt", content)
		row := f.row(t, key, "review.approved", "src/a.txt", content, nil)
		f.writeLedger(t, "rvb553", row)
		if skipped := f.stagedJSON(t); len(skipped) != 1 || skipped[0].MAC != row["mac"] {
			t.Fatalf("under the approving rules: skipped = %+v, want src/a.txt", skipped)
		}
		// HEAD's rules change; the staged bytes do not.
		f.mustGit(t, f.repo, "reset", "-q", "--", "src/a.txt")
		b460Write(t, filepath.Join(f.repo, "rules.md"), "RULE-TWO-B1235\n")
		f.mustGit(t, f.repo, "add", "rules.md")
		f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "rules two")
		f.stage(t, "src/a.txt", content)
		if skipped := f.stagedJSON(t); len(skipped) != 0 {
			t.Fatalf("after a rules change: skipped = %+v, want none", skipped)
		}
		calls := f.callPackets(t)
		if len(calls) != 1 || !strings.Contains(calls[0], "src/a.txt") || !strings.Contains(calls[0], "RULE-TWO-B1235") {
			t.Fatalf("reviewer calls = %d, want 1 for src/a.txt under RULE-TWO:\n%s", len(calls), strings.Join(calls, "\n"))
		}
		if got := f.stagedReceiptNow(t); got != "reviewed\n" {
			t.Fatalf("receipt = %q, want no proven line", got)
		}
	})
	t.Run("approval that names no review context", func(t *testing.T) {
		f := b1235Setup(t)
		key := f.key(t, b1235Run)
		f.stage(t, "src/a.txt", content)
		// The shape block reviews wrote before B1235: file, content hash, round.
		f.writeLedger(t, "rvb553", b1235Row(t, key, "review.approved", "src/a.txt", content, map[string]any{"round": float64(1)}))
		if skipped := f.stagedJSON(t); len(skipped) != 0 {
			t.Fatalf("skipped = %+v, want none", skipped)
		}
		if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "src/a.txt") {
			t.Fatalf("reviewer calls = %d, want 1 for src/a.txt", len(calls))
		}
	})
}
