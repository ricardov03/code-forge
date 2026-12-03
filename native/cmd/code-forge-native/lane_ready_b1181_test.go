package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1181ReadyMergedForeignBlocks(t *testing.T) {
	for _, kind := range []string{"closed", "closed-at-merge", "own-open", "own-denied", "unsigned", "foreign-open", "later-unowned", "later-shared-edit"} {
		t.Run(kind, func(t *testing.T) {
			f, base, own := b1010bLane(t)
			branch := b1010Git(t, f.repo, "branch", "--show-current")
			if kind == "closed-at-merge" {
				b1010bWrite(t, filepath.Join(f.repo, "shared.txt"), []byte("lane shared\n"))
				own = b1125Commit(t, f.repo, "shared.txt", "B1: add shared file")
				base = own
			}
			b1010Git(t, f.repo, "switch", "-c", "foreign", base)
			b1010bWrite(t, filepath.Join(f.repo, "shared.txt"), []byte("foreign shared\n"))
			b1010bWrite(t, filepath.Join(f.repo, "foreign.txt"), []byte("foreign only\n"))
			b827Commit(t, f.repo, "B90: foreign closed block")
			foreign := b1010Git(t, f.repo, "rev-parse", "HEAD")
			const other = "foreign-closed"
			status := "closed"
			if kind == "foreign-open" {
				status = "open"
			}
			record := ledger.Object{{Key: "run_id", Value: other}, {Key: "workspace", Value: f.repo}, {Key: "project", Value: "unit"}, {Key: "blocks", Value: ledger.Object{{Key: "B90", Value: ledger.Object{{Key: "status", Value: status}}}}}}
			if err := state.SaveRun(f.home, record); err != nil {
				t.Fatal(err)
			}
			key := filepath.Join(f.home, ".code-forge/runs", other+".key")
			if err := os.WriteFile(key, bytes.Repeat([]byte{9}, 32), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := state.WriteSigned(f.home, other, ledger.Object{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B90"}, {Key: "commit", Value: foreign}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: []any{"shared.txt", "foreign.txt"}}}); err != nil {
				t.Fatal(err)
			}
			if kind == "unsigned" {
				if err := os.WriteFile(key, bytes.Repeat([]byte{8}, 32), 0600); err != nil {
					t.Fatal(err)
				}
			}
			b1010Git(t, f.repo, "switch", branch)
			if got := b1010Git(t, f.repo, "rev-parse", "HEAD"); got != own {
				t.Fatalf("own branch moved: %s", got)
			}
			b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "merge", "--no-ff", "foreign", "-m", "Merge foreign work")
			body := "reviewed lane update\n"
			if kind == "closed-at-merge" {
				body = "foreign shared\n"
				commit := b1010Git(t, f.repo, "rev-parse", "HEAD")
				if _, err := state.WriteSigned(f.home, "r-lane", ledger.Object{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B1"}, {Key: "commit", Value: commit}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: []any{"shared.txt"}}}); err != nil {
					t.Fatal(err)
				}
			} else {
				b1010bWrite(t, filepath.Join(f.repo, "shared.txt"), []byte(body))
				b1125Commit(t, f.repo, "shared.txt", "B1: update shared file")
			}
			b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) {
				block := r["blocks"].(map[string]any)["B1"].(map[string]any)
				block["owned_files"] = []string{"feature_test.go", "shared.txt"}
				if kind == "own-open" {
					block["status"] = "open"
				}
			})
			b1010bApprove(t, f, "shared.txt", body, kind != "own-denied")
			if kind == "later-unowned" || kind == "later-shared-edit" {
				file := "foreign.txt"
				if kind == "later-shared-edit" {
					file = "shared.txt"
				}
				b1010bWrite(t, filepath.Join(f.repo, file), []byte("unsigned lane update\n"))
				b1125Commit(t, f.repo, file, "B90: unowned edit")
			}
			head := b1010Git(t, f.repo, "rev-parse", "HEAD")
			code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-lane", "--json")
			if kind == "closed" || kind == "closed-at-merge" {
				if code != 0 || !strings.Contains(out, `"ready":true`) || !strings.Contains(out, head) {
					t.Fatalf("merged closed foreign block refused: %d %s %s", code, out, errs)
				}
			} else {
				if code != 1 || !strings.Contains(out, `"ready":false`) {
					t.Fatalf("unsafe %s accepted: %d %s %s", kind, code, out, errs)
				}
				if kind == "own-open" && !strings.Contains(out, "block B1 must be closed") {
					t.Fatalf("own open block lost its check: %s %s", out, errs)
				}
			}
			if got := b1010Git(t, f.repo, "rev-parse", "HEAD"); got != head {
				t.Fatalf("readiness moved HEAD: %s != %s", got, head)
			}
		})
	}
}
