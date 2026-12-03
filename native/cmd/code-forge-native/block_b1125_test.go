package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func b1125Git(t *testing.T, top string, args ...string) string {
	t.Helper()
	out, err := gitx.Run(top, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}
func b1125Commit(t *testing.T, top, file, message string) string {
	t.Helper()
	b1125Git(t, top, "add", "--", file)
	b1125Git(t, top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", message)
	return b1125Git(t, top, "rev-parse", "HEAD")
}
func b1125Current(t *testing.T, f *closeReviewFixture) string {
	t.Helper()
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	block := blockObject(blockObject(record.Get("blocks")).Get("B1"))
	base := blockString(block.Get("base_sha"))
	block.Set("tree_at_open", ledger.Object{})
	blocks := blockObject(record.Get("blocks"))
	blocks.Set("B1", block)
	record.Set("blocks", blocks)
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	return base
}
func b1125Owner(t *testing.T, f *closeReviewFixture, base, sha string, legacy bool) {
	t.Helper()
	const run = "foreign-closed"
	record := ledger.Object{{Key: "run_id", Value: run}, {Key: "workspace", Value: f.top}, {Key: "project", Value: "fixture"}, {Key: "status", Value: "ended"}, {Key: "blocks", Value: ledger.Object{{Key: "B90", Value: ledger.Object{{Key: "status", Value: "closed"}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: []any{"foreign.txt"}}}}}}}
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	closeFixtureWrite(t, filepath.Join(f.home, ".code-forge/runs", run+".key"), bytes.Repeat([]byte{9}, 32))
	rows := []ledger.Object{
		{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B90"}, {Key: "owned_files", Value: []any{"foreign.txt"}}, {Key: "base_sha", Value: base}},
		{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B90"}, {Key: "status", Value: "complete"}},
	}
	if !legacy {
		rows[1].Set("commit", sha)
	} else {
		data, _ := json.Marshal(map[string]any{"commit": sha})
		closeFixtureWrite(t, filepath.Join(f.home, ".code-forge/runs", run, "blocks/B90.done.json"), data)
		hash, err := gitx.ContentHash(f.top, "foreign.txt")
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "block", Value: "B90"}, {Key: "file", Value: "foreign.txt"}, {Key: "content_hash", Value: hash}})
	}
	for _, row := range rows {
		if _, err := state.WriteSigned(f.home, run, row); err != nil {
			t.Fatal(err)
		}
	}
}
func b1125Approve(t *testing.T, f *closeReviewFixture) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(f.top, ".code-forge/queue"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range f.parts {
		if err := f.result(p, "approved"); err != nil {
			t.Fatal(err)
		}
	}
}
func TestB1125CloseOtherRun(t *testing.T) {
	for _, kind := range []string{"signed", "legacy", "dirty", "unowned", "unsigned", "wrong_repo", "later_edit", "old_restore"} {
		t.Run(kind, func(t *testing.T) {
			f := newCloseReviewFixture(t, 1)
			base := b1125Current(t, f)
			closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("closed work\n"))
			sha := b1125Commit(t, f.top, "foreign.txt", "B90: closed foreign work")
			b1125Owner(t, f, base, sha, kind == "legacy")
			if kind == "old_restore" {
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("newer base bytes\n"))
				newBase := b1125Commit(t, f.top, "foreign.txt", "new base")
				r, _ := state.ReadRun(f.home, "r-close-fixture")
				blocks := blockObject(r.Get("blocks"))
				b := blockObject(blocks.Get("B1"))
				b.Set("base_sha", newBase)
				blocks.Set("B1", b)
				r.Set("blocks", blocks)
				if err := state.SaveRun(f.home, r); err != nil {
					t.Fatal(err)
				}
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("closed work\n"))
				b1125Commit(t, f.top, "foreign.txt", "unowned old restore")
			}
			if kind == "dirty" {
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("dirty edit\n"))
			}
			if kind == "later_edit" {
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("later unowned commit\n"))
				b1125Commit(t, f.top, "foreign.txt", "unowned edit")
			}
			if kind == "unowned" {
				closeFixtureWrite(t, filepath.Join(f.top, "unowned.txt"), []byte("unowned\n"))
			}
			if kind == "unsigned" {
				closeFixtureWrite(t, filepath.Join(f.home, ".code-forge/runs/foreign-closed.key"), bytes.Repeat([]byte{8}, 32))
			}
			if kind == "wrong_repo" {
				r, _ := state.ReadRun(f.home, "foreign-closed")
				r.Set("workspace", t.TempDir())
				if err := state.SaveRun(f.home, r); err != nil {
					t.Fatal(err)
				}
			}
			b1125Approve(t, f)
			if kind == "signed" {
				r, err := state.ReadRun(f.home, "r-close-fixture")
				if err != nil {
					t.Fatal(err)
				}
				r.Set("orphans", []any{"foreign.txt"})
				if err := state.SaveRun(f.home, r); err != nil {
					t.Fatal(err)
				}
				for _, verb := range []string{"ready", "dry", "settle"} {
					args := []string{verb, "B1", "--run", "r-close-fixture", "--report", f.report, "--transcript", f.transcript, "--json"}
					if verb == "dry" {
						args[0] = "close"
						args = append(args, "--dry-run")
					}
					result := b451Run(t, f.home, args...)
					if result.code != 0 || strings.Contains(result.stdout, "block claim") {
						t.Fatalf("%s: %d %s %s", verb, result.code, result.stdout, result.stderr)
					}
				}
			}
			code, out, errs := f.close()
			wantPass := kind == "signed" || kind == "legacy"
			if wantPass && code != 0 {
				t.Fatalf("second run close exit=%d stdout=%s stderr=%s", code, out, errs)
			}
			if !wantPass && (code == 0 || !strings.Contains(out, "unowned_change")) {
				t.Fatalf("unaccounted changes passed: exit=%d stdout=%s stderr=%s", code, out, errs)
			}
			if wantPass && strings.Contains(out, "block claim") {
				t.Fatalf("foreign work offered for claim: %s", out)
			}
		})
	}
}
func TestB1125MergedOrigins(t *testing.T) {
	for _, kind := range []string{"closed", "release", "resolution", "untagged", "scratch_tag", "self_tag"} {
		t.Run(kind, func(t *testing.T) {
			f := newCloseReviewFixture(t, 1)
			base := b1125Current(t, f)
			branch := b1125Git(t, f.top, "symbolic-ref", "--short", "HEAD")
			b1125Git(t, f.top, "checkout", "-qb", "imported")
			closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("imported work\n"))
			sha := b1125Commit(t, f.top, "foreign.txt", "B90: imported work")
			if kind == "closed" {
				b1125Owner(t, f, base, sha, false)
			}
			if kind == "self_tag" {
				b1125Git(t, f.top, "tag", "v9.9.9")
				local := "main"
				if branch == "main" {
					local = "master"
				}
				b1125Git(t, f.top, "branch", local, sha)
			}
			if kind == "scratch_tag" {
				b1125Git(t, f.top, "tag", "scratch")
			}
			if kind == "release" || kind == "resolution" {
				b1125Git(t, f.top, "tag", "v1.0.0")
			}
			// A fetched integration branch independently establishes owner release provenance.
			trusted := base
			if kind == "release" || kind == "resolution" {
				trusted = sha
			}
			b1125Git(t, f.top, "update-ref", "refs/remotes/origin/main", trusted)
			b1125Git(t, f.top, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
			b1125Git(t, f.top, "checkout", "-q", branch)
			b1125Commit(t, f.top, "file0.txt", "B1: local work")
			b1125Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "merge", "--no-ff", "-qm", "import release", "imported")
			if kind == "resolution" {
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("local resolution\n"))
				b1125Commit(t, f.top, "foreign.txt", "unowned resolution")
			}
			b1125Approve(t, f)
			code, out, errs := f.close()
			wantPass := kind == "closed" || kind == "release"
			if wantPass && code != 0 {
				t.Fatalf("merged origin refused: exit=%d stdout=%s stderr=%s", code, out, errs)
			}
			if !wantPass && (code == 0 || !strings.Contains(out, "unowned_change")) {
				t.Fatalf("untrusted merge accepted: exit=%d stdout=%s stderr=%s", code, out, errs)
			}
		})
	}
}
