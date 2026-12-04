package worker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1049CacheReuseAndGuards(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, mode := range []string{"hit", "reopen", "content", "hunks", "lens", "reviewer", "context", "acceptance", "disabled", "tampered", "unsigned"} {
		t.Run(mode, func(t *testing.T) {
			clock := fixedNow
			fx, w, stderr := b497Fixture(t, &clock)
			var rec map[string]any
			raw, err := os.ReadFile(filepath.Join(fx.home, ".code-forge", "runs", "r1.json"))
			if err != nil {
				t.Fatal(err)
			}
			if json.Unmarshal(raw, &rec) != nil {
				t.Fatal("record")
			}
			if err := os.WriteFile(filepath.Join(fx.root, "rules.md"), []byte("rule one\n"), 0600); err != nil {
				t.Fatal(err)
			}
			w.Cfg["context"] = map[string]any{"rules": []any{"rules.md"}}
			id := fx.ticket(t, "r1", "B1", "a.txt", sha("hello\nworld\n"))
			n, poison, err := w.RunTicket(id)
			if err != nil || poison || n != 1 {
				t.Fatalf("seed: %d %v %v", n, poison, err)
			}
			if stderr.Len() == 0 {
				t.Fatal("seed skipped model")
			}
			stderr.Reset()
			w.RunID = "r2"
			w.Key = bytes.Repeat([]byte{9}, 32)
			rec["run_id"] = "r2"
			text := "hello\nworld\n"
			switch mode {
			case "reopen":
				w.RunID = "r1"
				w.Key = fx.key
			case "content":
				text += "more\n"
				if err := os.WriteFile(filepath.Join(fx.root, "a.txt"), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			case "hunks":
				if err := os.WriteFile(filepath.Join(fx.root, "a.txt"), []byte("hello\nalternate\n"), 0600); err != nil {
					t.Fatal(err)
				}
				for _, args := range [][]string{{"add", "a.txt"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "alternate base"}} {
					cmd := testexec.Command(t, "git", append([]string{"-C", fx.root}, args...)...)
					if data, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("git: %v %s", err, data)
					}
				}
				rec["blocks"].(map[string]any)["B1"].(map[string]any)["base_sha"] = "HEAD"
				if err := os.WriteFile(filepath.Join(fx.root, "a.txt"), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
				diff, err := review.ReadFileDiff(fx.root, "a.txt", "HEAD")
				if err != nil || len(diff.Hunks) == 0 {
					t.Fatalf("hunk guard needs nonempty changed diff: %v", err)
				}
			case "reviewer":
				w.Cfg["review"] = map[string]any{"single_reviewer_max_risk": float64(0)}
			case "context":
				if err := os.WriteFile(filepath.Join(fx.root, "rules.md"), []byte("rule two\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "acceptance":
				rec["blocks"].(map[string]any)["B1"].(map[string]any)["acceptance"] = []any{map[string]any{"clause": "new acceptance", "tests": []any{"x"}}}
			case "disabled":
				w.Cfg["review"] = map[string]any{"cache": false}
			case "lens":
				old := filepath.Join("..", "review", "lenses")
				dst := t.TempDir()
				entries, err := os.ReadDir(old)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					data, err := os.ReadFile(filepath.Join(old, e.Name()))
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dst, e.Name()), append(data, []byte("\nAdditional rule.\n")...), 0600); err != nil {
						t.Fatal(err)
					}
				}
				// The existing lens loader seam changes the packet policy itself.
				b1049LensDir(t, dst)
			case "tampered", "unsigned":
				files, _ := filepath.Glob(filepath.Join(fx.root, ".code-forge", "review-cache", "*", "*.json"))
				if len(files) != 1 {
					t.Fatalf("seed cache missing: %v", files)
				}
				data, err := os.ReadFile(files[0])
				if err != nil {
					t.Fatal(err)
				}
				var entry map[string]any
				if err := json.Unmarshal(data, &entry); err != nil {
					t.Fatal(err)
				}
				// Keep the exact authentic identity and source row. Only the envelope MAC changes.
				if mode == "unsigned" {
					delete(entry, "mac")
				} else {
					entry["mac"] = strings.Repeat("0", 64)
				}
				data, err = json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(files[0], data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			rec["run_id"] = w.RunID
			data, _ := json.Marshal(rec)
			writeJSON(t, filepath.Join(fx.home, ".code-forge", "runs", w.RunID+".json"), string(data))
			extra := []ledger.Field{}
			if mode == "reopen" {
				extra = append(extra, ledger.Field{Key: "reopened_at", Value: "2026-11-12T00:00:00.000Z"})
			}
			id = fx.ticket(t, w.RunID, "B1", "a.txt", sha(text), extra...)
			n, poison, err = w.RunTicket(id)
			if err != nil || poison || n != 1 {
				t.Fatalf("reuse: %d %v %v", n, poison, err)
			}
			rows, err := w.readObjects()
			if err != nil {
				t.Fatal(err)
			}
			hit := false
			for _, r := range rows {
				if r.Get("event") == "review.approved" && r.Get("run") == w.RunID && r.Get("source") == "cache" {
					v, err := sign.VerifyRow(r.Map(), w.Key)
					if err != nil || !v.OK {
						t.Fatal("hit not signed by current run")
					}
					if r.Get("from") == nil {
						t.Fatal("missing provenance")
					}
					hit = true
				}
			}
			want := mode == "hit" || mode == "reopen"
			if hit != want {
				t.Fatalf("%s: cache hit=%v want %v; stderr=%s rows=%v", mode, hit, want, stderr.String(), rows)
			}
			if want && stderr.Len() != 0 {
				t.Fatalf("cache spawned a model: %s", stderr.String())
			}
			if !want && stderr.Len() == 0 {
				t.Fatalf("miss skipped model: %s", fmt.Sprint(rows))
			}
		})
	}
}

func b1049LensDir(t *testing.T, dir string) {
	old := review.LensDir
	review.LensDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { review.LensDir = old })
}
