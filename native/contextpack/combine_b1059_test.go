package contextpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1059WarmMemoryIdentityAndJournal(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".code-forge", "memory")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "lessons.jsonl")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lesson := `{"id":"L1","text":"Check atomic writes","files":["a.go"],"source_event":"review","created":"2026-12-02T00:00:00Z","generated":true}` + "\n"
	write(lesson)
	cfg := map[string]any{"memory": map[string]any{"enabled": true, "budget_lines": float64(40), "age_after_runs": float64(20)}}
	assemble := func() Result {
		t.Helper()
		r, err := Assemble(root, "r-warm", "B1", ledger.Object{{Key: "owned_files", Value: []any{"a.go"}}}, cfg, "", "forge", "1")
		if err != nil {
			t.Fatal(err)
		}
		r.Path = filepath.Join(root, "pack.md")
		return r
	}
	first := assemble()
	if !strings.Contains(first.Text, "Check atomic writes") {
		t.Fatal(first.Text)
	}
	// A memory config change invalidates the pack even when selection is identical.
	cfg["memory"].(map[string]any)["age_after_runs"] = float64(21)
	if assemble().SHA256 == first.SHA256 {
		t.Fatal("memory config reused warm identity")
	}
	cfg["memory"].(map[string]any)["age_after_runs"] = float64(20)
	write(lesson + `{"id":"L2","text":"Unrelated CSS lesson","files":["web.css"],"source_event":"review","created":"2026-12-02T00:00:00Z"}` + "\n")
	if assemble().SHA256 == first.SHA256 {
		t.Fatal("new lesson reused warm identity")
	}
	write(strings.ReplaceAll(lesson, "Check atomic writes", "Verify atomic writes"))
	if assemble().SHA256 == first.SHA256 {
		t.Fatal("edited lesson reused warm identity")
	}
	write("")
	if assemble().SHA256 == first.SHA256 {
		t.Fatal("aged lesson reused warm identity")
	}
	write(lesson)
	r := assemble()
	if err := os.WriteFile(r.Path, []byte(r.Text), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1000, 0)
	if err := os.Chtimes(r.Path, old, old); err != nil {
		t.Fatal(err)
	}
	if msg, err := Publish(t.TempDir(), "r-warm", "B1", r, map[string]any{"sha256": r.SHA256, "path": r.Path}); err != nil || msg != "" {
		t.Fatalf("publish: %s %v", msg, err)
	}
	st, _ := os.Stat(r.Path)
	if !st.ModTime().Equal(old) {
		t.Fatal("warm pack rewritten")
	}
	journal, err := os.ReadFile(filepath.Join(dir, "packs.jsonl"))
	if err != nil || !strings.Contains(string(journal), `"lessons":["L1"]`) {
		t.Fatalf("warm usage missing: %s %v", journal, err)
	}
}
