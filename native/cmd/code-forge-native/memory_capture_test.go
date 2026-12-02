package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1058CaptureLedger(t *testing.T) {
	for _, kind := range []string{"review", "gate", "waiver", "flaky", "papercut"} {
		t.Run(kind, func(t *testing.T) {
			f := newContextFixture(t, nil, "version: 1\nmemory:\n  enabled: true\n")
			before, _ := os.Getwd()
			if err := os.Chdir(f.workspace); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chdir(before) })
			appendRow := func(row map[string]any) {
				t.Helper()
				row["block"] = "B1"
				row["run"] = "r-ctx"
				if row["event"] == "review.result" {
					signed, err := state.SignRow(f.home, "r-ctx", ledger.ObjectFromMap(row))
					if err != nil {
						t.Fatal(err)
					}
					dir := filepath.Join(f.workspace, ".code-forge", "reviews", "r-ctx")
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					b, _ := json.Marshal(signed.Map())
					if err := os.WriteFile(filepath.Join(dir, row["ticket"].(string)+".json"), b, 0600); err != nil {
						t.Fatal(err)
					}
					delete(row, "findings")
				}
				if _, err := state.WriteSigned(f.home, "r-ctx", ledger.ObjectFromMap(row)); err != nil {
					t.Fatal(err)
				}
			}
			findings := []any{map[string]any{"id": "F1", "rule": "R1", "fix": "Use atomic writes", "evidence": "fixture proof"}}
			switch kind {
			case "review", "waiver":
				appendRow(map[string]any{"event": "review.result", "ticket": strings.Repeat("a", 22), "file": "a.go", "content_hash": "old-a", "findings": findings, "approved": false})
				if kind == "review" {
					appendRow(map[string]any{"event": "review.result", "ticket": strings.Repeat("b", 22), "file": "b.go", "content_hash": "old-b", "findings": findings, "approved": false})
				}
				if kind == "waiver" {
					appendRow(map[string]any{"event": "review.result", "ticket": strings.Repeat("b", 22), "file": "a.go", "content_hash": "old-b", "findings": findings, "approved": false})
				}
			case "gate":
				appendRow(map[string]any{"event": "gate.red", "gate": "test"})
			case "flaky":
				appendRow(map[string]any{"event": "test.flaky", "test": "TestA", "packages": []any{"native/a"}, "reruns": float64(3)})
			case "papercut":
				appendRow(map[string]any{"event": "autopilot.found", "fingerprint": "p", "labels": []any{"papercut"}, "seen": float64(2), "fix": "Document exact usage", "evidence": "fixture proof"})
			}
			capture := func(want int) {
				t.Helper()
				code, out, errs := runCaptured(t, "memory", "capture", "--run", "r-ctx", "--json")
				var result map[string]any
				if code != 0 || errs != "" || json.Unmarshal([]byte(out), &result) != nil || result["captured"] != float64(want) {
					t.Fatalf("capture: %d %s %s want captured=%d", code, out, errs, want)
				}
			}
			// An unsigned green row must not confirm any observation.
			_, err := ledger.AppendObject(filepath.Join(f.home, ".code-forge", "ledger"), "ctx", ledger.ObjectFromMap(map[string]any{"run": "r-ctx", "block": "B1", "event": "gate.done", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true}}}), ledger.DefaultRotateAtBytes)
			if err != nil {
				t.Fatal(err)
			}
			capture(0) // An observation without a confirmed fix or waiver is not a lesson.
			switch kind {
			case "review":
				appendRow(map[string]any{"event": "review.result", "ticket": strings.Repeat("c", 22), "file": "a.go", "content_hash": "new-a", "approved": true})
				appendRow(map[string]any{"event": "review.result", "ticket": strings.Repeat("d", 22), "file": "b.go", "content_hash": "new-b", "approved": true})
			case "waiver":
				appendRow(map[string]any{"event": "review.waived", "file": "a.go", "finding": "F1", "reason": "Fixture is intentionally static"})
			case "gate":
				appendRow(map[string]any{"event": "gate.done", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true}}})
			default:
				appendRow(map[string]any{"event": "block.close"})
			}
			want := 1
			if kind == "review" {
				want = 2
			}
			capture(want)
			if kind == "waiver" {
				// Re-reporting F1 on one file in multiple rounds is one rule
				// occurrence; later approval must not create a repeated-rule lesson.
				appendRow(map[string]any{"event": "review.result", "ticket": strings.Repeat("c", 22), "file": "a.go", "content_hash": "new-a", "approved": true})
				capture(0)
			}
			file := filepath.Join(f.workspace, ".code-forge", "memory", "lessons.jsonl")
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var lesson map[string]any
			if json.Unmarshal(raw, &lesson) != nil || lesson["source_event"] != kind || lesson["hits"] != float64(want) && kind != "papercut" {
				t.Fatalf("lesson: %s", raw)
			}
			wantText := map[string]string{"review": "Use atomic writes", "waiver": "Fixture is intentionally static", "gate": "After a failed test gate, rerun it and confirm a green result.", "flaky": "Verify the fix for flaky test TestA with repeated passing runs.", "papercut": "Document exact usage"}[kind]
			if lesson["text"] != wantText || !strings.HasPrefix(lesson["id"].(string), "L-") || len(lesson["occurrences"].(map[string]any)) != want {
				t.Fatalf("typed lesson: %s", raw)
			}
			if kind == "papercut" && lesson["hits"] != float64(2) {
				t.Fatalf("papercut occurrences: %s", raw)
			}
			capture(0)
			after, _ := os.ReadFile(file)
			if string(after) != string(raw) {
				t.Fatal("replay changed store")
			}
			if err := os.WriteFile(filepath.Join(f.workspace, ".code-forge.yml"), []byte("version: 1\nmemory:\n  enabled: false\n"), 0600); err != nil {
				t.Fatal(err)
			}
			capture(0)
			after, _ = os.ReadFile(file)
			if string(after) != string(raw) {
				t.Fatal("disabled capture changed store")
			}
		})
	}
}
