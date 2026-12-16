package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

// The checkout already contains main plus the closed candidate's own commit.
func b1360ClosedFixture(t *testing.T, worktree bool) (*rebaseCmdFixture, string) {
	t.Helper()
	f := newRebaseCmdFixture(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n", "main.txt": "main\n"})
	// A merge of a branch forked before the run base must not make b.txt's
	// pre-base main change look like new upstream work.
	side := filepath.Join(f.home, "b1360-side")
	f.git(f.repo, "worktree", "add", "-qb", "b1360-side", side, f.base)
	f.write(side, "side.txt", "side\n")
	f.git(side, "add", "side.txt")
	f.git(side, "commit", "-qm", "side adds unowned file")
	f.write(f.repo, "b.txt", "b before run base\n")
	f.git(f.repo, "commit", "-qam", "main before run base")
	f.base = f.git(f.repo, "rev-parse", "HEAD")
	origin := filepath.Join(f.home, "b1360-origin.git")
	f.git(f.repo, "init", "--bare", "-q", origin)
	f.git(f.repo, "remote", "add", "origin", origin)
	f.write(f.repo, "a.txt", "a landed\n")
	f.write(f.repo, "main.txt", "main landed\n")
	f.git(f.repo, "commit", "-qam", "landed on main")
	f.git(f.repo, "merge", "-q", "--no-ff", "-m", "main merges side", "b1360-side")
	main := f.git(f.repo, "rev-parse", "HEAD")
	f.git(f.repo, "push", "-q", "origin", "main")
	f.git(f.tree, "merge", "-q", "--ff-only", main)
	f.write(f.tree, "b.txt", "b candidate\n")
	f.git(f.tree, "commit", "-qam", "candidate")
	f.save("a.txt", "b.txt")
	f.setBlock(func(b *ledger.Object) {
		b.Set("status", "closed")
		if worktree {
			b.Set("base_branch", "origin/main")
		}
		if !worktree {
			b.Delete("worktree")
		}
	})
	if !worktree {
		if err := state.UpdateRun(f.home, "r-rebase-unit", func(r *ledger.Object) error { r.Set("workspace", f.tree); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"a.txt", "b.txt"} {
		hash, err := gitx.ContentHash(f.tree, file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := state.WriteSigned(f.home, "r-rebase-unit", ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "block", Value: "A"}, {Key: "file", Value: file}, {Key: "content_hash", Value: hash}}); err != nil {
			t.Fatal(err)
		}
	}
	return f, main
}

func TestB1360ClosedBlockRebaseOntoLandedMain(t *testing.T) {
	for _, worktree := range []bool{false, true} {
		t.Run(map[bool]string{false: "export", true: "worktree"}[worktree], func(t *testing.T) {
			f, main := b1360ClosedFixture(t, worktree)
			code, out, stderr := f.rebase("--head", main)
			if code != 0 {
				t.Fatalf("closed landed rebase exit=%d stdout=%q stderr=%q; want success without owner verb", code, out, stderr)
			}
			b := f.block()
			if b.Get("base_sha") != main || b.Get("status") != "closed" {
				t.Fatalf("block=%v; want closed base %s", b, main)
			}
			if worktree && blockObject(b.Get("worktree")).Get("base_sha") != main {
				t.Fatalf("worktree base=%v", b.Get("worktree"))
			}
			rows := f.rows()
			var rebases []map[string]any
			for _, r := range rows {
				if r["event"] == "block.rebase" {
					rebases = append(rebases, r)
				}
			}
			if len(rebases) != 1 {
				t.Fatalf("rebase rows=%v; want exactly 1", rebases)
			}
			r := rebases[0]
			verified, err := sign.VerifyRow(r, bytes.Repeat([]byte{7}, 32))
			if err != nil || !verified.OK || r["old_base"] != f.base || r["new_base"] != main || r["by"] != "agent" || r["reason"] != "landed-on-main" || !reflect.DeepEqual(r["upstream_owned"], []any{"a.txt"}) {
				t.Fatalf("signed rebase=%v verify=%v err=%v", r, verified, err)
			}
		})
	}
}

func TestB1360RebaseMarksOverlapStaleOnly(t *testing.T) {
	for _, worktree := range []bool{false, true} {
		t.Run(map[bool]string{false: "export", true: "worktree"}[worktree], func(t *testing.T) {
			f, main := b1360ClosedFixture(t, worktree)
			code, out, stderr := f.rebase()
			if code != 0 {
				t.Fatalf("closed rebase exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if f.block().Get("base_sha") != main {
				t.Fatalf("base=%v want %s", f.block().Get("base_sha"), main)
			}
			queueRoot := f.tree
			if worktree {
				queueRoot = f.repo
			}
			idx := &queue.Index{Dir: filepath.Join(queueRoot, ".code-forge", "queue")}
			if err := idx.Refresh(); err != nil {
				t.Fatal(err)
			}
			queued := idx.Block("r-rebase-unit", "A", &f.tree, nil)
			if len(queued) != 1 || queued[0]["file"] != "a.txt" || queued[0]["reopened_at"] == nil {
				t.Fatalf("fresh reviews=%v; want exactly a.txt on a fresh attempt", queued)
			}
			// Simulate publication lost after the signed state was saved.
			// Retrying must recreate the original attempt, not silently lose it.
			ticketID := queued[0]["ticket"].(string)
			if err := os.Remove(filepath.Join(queueRoot, ".code-forge", "queue", ticketID+".json")); err != nil {
				t.Fatal(err)
			}
			code, out, stderr = f.rebase()
			if code != 0 {
				t.Fatalf("retry exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if err := idx.Refresh(); err != nil {
				t.Fatal(err)
			}
			queued = idx.Block("r-rebase-unit", "A", &f.tree, nil)
			if len(queued) != 1 || queued[0]["ticket"] != ticketID {
				t.Fatalf("retry reviews=%v; want original attempt %s restored", queued, ticketID)
			}
			rows := f.rows()
			files := []gatecheck.File{}
			for _, file := range []string{"a.txt", "b.txt"} {
				hash, err := gitx.ContentHash(f.tree, file)
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, gatecheck.File{File: file, Hash: hash})
			}
			diff := f.git(f.tree, "diff", "--name-only", main, "HEAD")
			changed := strings.Fields(diff)
			blocks := ledger.Object{{Key: "A", Value: f.block()}}
			unowned, _, _ := gatecheck.Scope(f.tree, "", "A", "r-rebase-unit", blocks, changed, rows, bytes.Repeat([]byte{7}, 32), true)
			result := gatecheck.Check("r-rebase-unit", "A", files, rows, bytes.Repeat([]byte{7}, 32), nil, unowned, false)
			if len(result.Blockers) != 1 || result.Blockers[0].File != "a.txt" || result.Blockers[0].Code != "not_approved" {
				t.Fatalf("close/land review blockers=%v; want only stale a.txt (b.txt stays approved, no main unowned changes)", result.Blockers)
			}
			hash, _ := gitx.ContentHash(f.tree, "a.txt")
			if _, err := state.WriteSigned(f.home, "r-rebase-unit", ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "block", Value: "A"}, {Key: "file", Value: "a.txt"}, {Key: "content_hash", Value: hash}}); err != nil {
				t.Fatal(err)
			}
			result = gatecheck.Check("r-rebase-unit", "A", files, f.rows(), bytes.Repeat([]byte{7}, 32), nil, unowned, false)
			if len(result.Blockers) != 0 {
				t.Fatalf("fresh approval must clear stale review: %v", result.Blockers)
			}
		})
	}
}

func TestB1360RebaseRefusesUnlandedRange(t *testing.T) {
	for _, kind := range []string{"foreign-owned", "foreign-unowned", "landed", "landed-marker", "stopped"} {
		t.Run(kind, func(t *testing.T) {
			f, _ := b1360ClosedFixture(t, false)
			head := "HEAD"
			if kind == "foreign-unowned" {
				// This range has no unlanded owned-file commit: only the
				// new base's reachability check can reject it.
				foreign := filepath.Join(f.home, "b1360-unowned")
				f.git(f.repo, "worktree", "add", "-qb", "b1360-unowned", foreign, "main")
				f.write(foreign, "main.txt", "foreign\n")
				f.git(foreign, "commit", "-qam", "unowned and not landed")
				head = f.git(foreign, "rev-parse", "HEAD")
			} else if kind == "foreign-owned" {
				f.write(f.tree, "a.txt", "foreign\n")
				f.git(f.tree, "commit", "-qam", "not landed")
			} else {
				f.setBlock(func(b *ledger.Object) {
					if kind == "landed-marker" {
						b.Set("landed", ledger.Object{{Key: "commit", Value: "already-landed"}})
					} else {
						b.Set("status", kind)
					}
				})
				head = "main"
			}
			before := len(f.rows())
			code, out, stderr := f.rebase("--head", head)
			if code != 1 || out != "" || !strings.HasPrefix(stderr, "block rebase:") {
				t.Fatalf("refusal exit=%d out=%q stderr=%q", code, out, stderr)
			}
			if strings.HasPrefix(kind, "foreign-") && !strings.Contains(stderr, "not on base branch main") {
				t.Fatalf("missing main reachability reason: %q", stderr)
			}
			if f.block().Get("base_sha") != f.base || len(f.rows()) != before {
				t.Fatalf("refusal changed base or wrote a row: block=%v rows=%v", f.block(), f.rows())
			}
		})
	}
}
