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

func TestB1155ReadyForeignClosedChanges(t *testing.T) {
	for _, kind := range []string{"signed", "unsigned", "unowned", "later-edit"} {
		t.Run(kind, func(t *testing.T) {
			f, _, _ := b1010bLane(t)
			base := b1010Git(t, f.repo, "rev-parse", "HEAD")
			b1010bWrite(t, filepath.Join(f.repo, "foreign.txt"), []byte("closed foreign work\n"))
			commit := b1125Commit(t, f.repo, "foreign.txt", "B90: foreign block")
			const other = "foreign-closed"
			record := ledger.Object{{Key: "run_id", Value: other}, {Key: "workspace", Value: f.repo}, {Key: "project", Value: "unit"}, {Key: "blocks", Value: ledger.Object{{Key: "B90", Value: ledger.Object{{Key: "status", Value: "closed"}}}}}}
			if err := state.SaveRun(f.home, record); err != nil {
				t.Fatal(err)
			}
			key := filepath.Join(f.home, ".code-forge/runs", other+".key")
			if err := os.WriteFile(key, bytes.Repeat([]byte{9}, 32), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := state.WriteSigned(f.home, other, ledger.Object{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B90"}, {Key: "commit", Value: commit}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: []any{"foreign.txt"}}}); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "unsigned":
				if err := os.WriteFile(key, bytes.Repeat([]byte{8}, 32), 0600); err != nil {
					t.Fatal(err)
				}
			case "unowned":
				b1010bWrite(t, filepath.Join(f.repo, "scratch.txt"), []byte("unowned\n"))
				b1125Commit(t, f.repo, "scratch.txt", "B90: unowned addition")
			case "later-edit":
				b1010bWrite(t, filepath.Join(f.repo, "foreign.txt"), []byte("unowned edit\n"))
				b1125Commit(t, f.repo, "foreign.txt", "B90: unowned edit")
			}
			head := b1010Git(t, f.repo, "rev-parse", "HEAD")
			code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-lane", "--json")
			if kind == "signed" {
				if code != 0 || !strings.Contains(out, `"ready":true`) {
					t.Fatalf("signed closed foreign commit refused: %d %s %s", code, out, errs)
				}
			} else if code != 1 || !strings.Contains(out, `"ready":false`) {
				t.Fatalf("unaccounted %s accepted: %d %s %s", kind, code, out, errs)
			}
			if got := b1010Git(t, f.repo, "rev-parse", "HEAD"); got != head {
				t.Fatalf("ready moved HEAD: %s != %s", got, head)
			}
		})
	}
}
