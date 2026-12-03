package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/memory"
	"github.com/ricardov03/code-forge/native/state"
)

func b1132Row(t *testing.T, f *contextFixture, row map[string]any) {
	t.Helper()
	row["run"], row["block"] = "r-ctx", "B1"
	if row["event"] == "review.result" && row["approved"] != true {
		signed, err := state.SignRow(f.home, "r-ctx", ledger.ObjectFromMap(row))
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(f.workspace, ".code-forge", "reviews", "r-ctx")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(signed.Map())
		if err := os.WriteFile(filepath.Join(dir, row["ticket"].(string)+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		delete(row, "findings")
	}
	if _, err := state.WriteSigned(f.home, "r-ctx", ledger.ObjectFromMap(row)); err != nil {
		t.Fatal(err)
	}
}
func b1132Chdir(t *testing.T, root string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}
func b1132Gate(t *testing.T, f *contextFixture) {
	t.Helper()
	b1132Row(t, f, map[string]any{"event": "gate.red", "gate": "test"})
	b1132Row(t, f, map[string]any{"event": "gate.done", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true}}})
}
func TestB1132LinkedWorktreeCapture(t *testing.T) {
	f := newContextFixture(t, nil, "version: 1\n")
	git := func(args ...string) {
		t.Helper()
		if out, err := gitx.Run(f.workspace, args...); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	git("add", ".code-forge.yml")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-qm", "fixture")
	linked := filepath.Join(t.TempDir(), "lane")
	git("worktree", "add", "--detach", linked, "HEAD")
	main := f.workspace
	f.workspace = linked
	record, err := state.ReadRun(f.home, "r-ctx")
	if err != nil {
		t.Fatal(err)
	}
	record.Set("workspace", linked)
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	b1132Gate(t, f)
	b1132Chdir(t, linked)
	code, out, errs := runCaptured(t, "memory", "capture", "--run", "r-ctx", "--json")
	if code != 0 || errs != "" || !strings.Contains(out, `"captured":1`) {
		t.Fatalf("capture: %d %s %s", code, out, errs)
	}
	if err := os.Chdir(main); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCaptured(t, "memory", "list", "--json")
	var lessons []memory.Lesson
	if code != 0 || errs != "" || json.Unmarshal([]byte(out), &lessons) != nil || len(lessons) != 1 || lessons[0].SourceEvent != "gate" {
		t.Fatalf("main list: %d %s %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(linked, ".code-forge", "memory")); !os.IsNotExist(err) {
		t.Fatalf("lane has a private store: %v", err)
	}
}
func TestB1132CaptureReasons(t *testing.T) {
	f := newContextFixture(t, nil, "version: 1\n")
	b1132Chdir(t, f.workspace)
	b1132Row(t, f, map[string]any{"event": "gate.red", "gate": "test"})
	b1132Row(t, f, map[string]any{"event": "review.result", "ticket": strings.Repeat("a", 22), "file": "a.go", "content_hash": "old", "findings": []any{map[string]any{"id": "F1", "rule": "R1", "evidence": "fixture", "fix": "Use atomic writes"}}})
	capture := func() memory.CaptureReport {
		t.Helper()
		code, out, errs := runCaptured(t, "memory", "capture", "--run", "r-ctx", "--json")
		var report memory.CaptureReport
		if code != 0 || errs != "" || json.Unmarshal([]byte(out), &report) != nil {
			t.Fatalf("capture: %d %s %s", code, out, errs)
		}
		return report
	}
	b1132Row(t, f, map[string]any{"event": "autopilot.found", "fingerprint": "missing", "labels": []any{"papercut"}, "seen": float64(2), "fix": "Document usage"})
	b1132Row(t, f, map[string]any{"event": "block.close"})
	report := capture()
	reasons := map[string]string{}
	for _, c := range report.Candidates {
		reasons[c.Kind] = c.Reason
		if c.Kind == "review" && c.ScopeCount != 1 {
			t.Fatalf("scope count: %+v", c)
		}
	}
	if report.Captured != 0 || reasons["review"] != "insufficient_scope_count" || reasons["gate"] != "no_confirmation" || reasons["papercut"] != "missing_evidence_or_identity" {
		t.Fatalf("skips: %+v", report)
	}
	b1132Row(t, f, map[string]any{"event": "gate.done", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true}}})
	if got := capture(); got.Captured != 1 {
		t.Fatalf("confirmed: %+v", got)
	}
	report = capture()
	found := false
	for _, c := range report.Candidates {
		if c.Kind == "gate" && c.Reason == "already_captured" {
			found = true
		}
	}
	if report.Captured != 0 || !found {
		t.Fatalf("replay: %+v", report)
	}
}
func TestB1132RunEndCapture(t *testing.T) {
	f := newContextFixture(t, map[string]any{}, "version: 1\n")
	record, err := state.ReadRun(f.home, "r-ctx")
	if err != nil {
		t.Fatal(err)
	}
	record.Set("status", "active")
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	b1132Gate(t, f)
	// Run end resolves the recorded workspace even from another directory.
	b1132Chdir(t, t.TempDir())
	code, out, errs := runCaptured(t, "run", "end", "--run", "r-ctx", "--json")
	if code != 0 || errs != "" || !strings.Contains(out, `"ended":true`) {
		t.Fatalf("end: %d %s %s", code, out, errs)
	}
	lessons, err := memory.Open(f.workspace).Lessons()
	if err != nil || len(lessons) != 1 || lessons[0].SourceEvent != "gate" {
		t.Fatalf("end lessons: %+v %v", lessons, err)
	}
	record.Set("workspace", nil)
	if err := memoryCaptureEndedRun(f.home, "r-ctx", record); err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("invalid workspace: %v", err)
	}

}
