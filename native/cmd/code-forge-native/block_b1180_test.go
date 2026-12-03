package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

// Close real blocks in two runs before combining their edits to one file.
func b1180CloseOrigin(t *testing.T, f *closeReviewFixture, run, base string, closeBlock bool) {
	t.Helper()
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	record.Set("run_id", run)
	record.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "open"}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: []any{"foreign.txt"}}}}})
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	closeFixtureWrite(t, filepath.Join(f.home, ".code-forge/runs", run+".key"), bytes.Repeat([]byte{9}, 32))
	if _, err := state.WriteSigned(f.home, run, ledger.Object{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: []any{"foreign.txt"}}}); err != nil {
		t.Fatal(err)
	}
	if !closeBlock {
		return
	}
	hash, err := gitx.ContentHash(f.top, "foreign.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.top, ".code-forge/queue"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := f.result(ticket.Parts{Run: run, Block: "B1", File: "foreign.txt", ContentHash: hash}, "approved"); err != nil {
		t.Fatal(err)
	}
	result := b451Run(t, f.home, "close", "B1", "--run", run, "--report", f.report, "--transcript", f.transcript)
	if result.code != 0 {
		t.Fatalf("origin %s close: %d %s %s", run, result.code, result.stdout, result.stderr)
	}
}

func TestB1180MergedClosedOwnership(t *testing.T) {
	for _, kind := range []string{"merged", "dirty", "later_edit", "unclosed", "resolution", "owned_later_edit"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RUN_ID", "")
			f := newCloseReviewFixture(t, 1)
			text := "first\n" + strings.Repeat("middle\n", 12) + "last\n"
			closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte(text))
			b1125Commit(t, f.top, "file0.txt", "seed local file")
			base := b1125Commit(t, f.top, "foreign.txt", "seed shared file")
			record, _ := state.ReadRun(f.home, "r-close-fixture")
			blocks := blockObject(record.Get("blocks"))
			block := blockObject(blocks.Get("B1"))
			block.Set("base_sha", base)
			block.Set("tree_at_open", ledger.Object{})
			blocks.Set("B1", block)
			record.Set("blocks", blocks)
			if err := state.SaveRun(f.home, record); err != nil {
				t.Fatal(err)
			}
			branch := b1125Git(t, f.top, "symbolic-ref", "--short", "HEAD")
			b1125Git(t, f.top, "checkout", "-qb", "origin-a", base)
			closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte(strings.Replace(text, "first", "closed first", 1)))
			b1125Commit(t, f.top, "foreign.txt", "B1: first origin")
			b1180CloseOrigin(t, f, "origin-a", base, true)
			b1125Git(t, f.top, "checkout", "-qb", "origin-b", base)
			closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte(strings.Replace(text, "last", "closed last", 1)))
			b1125Commit(t, f.top, "foreign.txt", "B1: second origin")
			b1180CloseOrigin(t, f, "origin-b", base, kind != "unclosed")
			b1125Git(t, f.top, "checkout", "-q", branch)
			b1125Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "merge", "--no-ff", "-qm", "import first", "origin-a")
			if kind == "resolution" {
				b1125Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "merge", "--no-ff", "--no-commit", "origin-b")
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("unowned merge resolution\n"))
				b1125Commit(t, f.top, "foreign.txt", "import second with extra edit")
			} else {
				b1125Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "merge", "--no-ff", "-qm", "import second", "origin-b")
			}
			if kind == "dirty" || kind == "later_edit" || kind == "owned_later_edit" {
				closeFixtureWrite(t, filepath.Join(f.top, "foreign.txt"), []byte("lane edit after merge\n"))
				if kind != "dirty" {
					b1125Commit(t, f.top, "foreign.txt", "B1: lane edit")
				}
			}
			if kind == "owned_later_edit" {
				record, _ = state.ReadRun(f.home, "r-close-fixture")
				blocks = blockObject(record.Get("blocks"))
				block = blockObject(blocks.Get("B1"))
				block.Set("owned_files", []any{"file0.txt", "foreign.txt"})
				blocks.Set("B1", block)
				record.Set("blocks", blocks)
				if err := state.SaveRun(f.home, record); err != nil {
					t.Fatal(err)
				}
				// Ownership alone is insufficient: the new bytes still need review.
			}
			closeFixtureWrite(t, filepath.Join(f.top, "file0.txt"), []byte("third run work\n"))
			b1125Commit(t, f.top, "file0.txt", "B1: third run")
			hash, err := gitx.ContentHash(f.top, "file0.txt")
			if err != nil {
				t.Fatal(err)
			}
			f.parts[0].ContentHash = hash
			b1125Approve(t, f)
			code, out, errs := f.close()
			if kind == "merged" {
				if code != 0 {
					t.Fatalf("combined closed origins refused: %d %s %s", code, out, errs)
				}
				r, err := state.ReadRun(f.home, "r-close-fixture")
				if err != nil {
					t.Fatal(err)
				}
				owned := blockObject(blockObject(r.Get("blocks")).Get("B1")).Get("owned_files")
				if strings.Contains(fmt.Sprint(owned), "foreign.txt") || strings.Contains(out, "block claim") {
					t.Fatalf("foreign file claimed: %v %s", owned, out)
				}
			} else if kind == "owned_later_edit" {
				if code == 0 || !strings.Contains(out, "review_pending foreign.txt") {
					t.Fatalf("owned later edit escaped review: %d %s %s", code, out, errs)
				}
			} else if code == 0 || !strings.Contains(out, "unowned_change") {
				t.Fatalf("%s escaped ownership: %d %s %s", kind, code, out, errs)
			}
		})
	}
}
