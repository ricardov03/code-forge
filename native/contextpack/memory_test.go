package contextpack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1059MemoryPickPack(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".code-forge", "memory")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "hand.md"), []byte("Hand-written guidance first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lessons := []map[string]any{
		{"id": "z", "text": "Atomic store writes", "files": []string{"native/**/pack.go"}, "tags": []string{"atomic"}, "source_event": "review", "created": "2026-12-02T00:00:00Z", "hits": 2},
		{"id": "b", "text": "Atomic store writes", "files": []string{"native/**/pack.go"}, "tags": []string{"atomic"}, "source_event": "review", "created": "2026-12-02T00:00:00Z", "hits": 1},
		{"id": "a", "text": "Use CSS colors", "files": []string{"web/*.css"}, "tags": []string{"css"}, "source_event": "review", "created": "2026-12-02T00:00:00Z", "hits": 100},
	}
	var raw []byte
	for _, l := range lessons {
		b, _ := json.Marshal(l)
		raw = append(raw, append(b, '\n')...)
	}
	if err := os.WriteFile(filepath.Join(dir, "lessons.jsonl"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	entry := ledger.Object{{Key: "owned_files", Value: []any{"native/contextpack/pack.go"}}, {Key: "test_files", Value: []any{"native/contextpack/memory_test.go"}}}
	cfg := map[string]any{"context": map[string]any{"lessons": "hand.md", "max_lines": float64(300)}, "memory": map[string]any{"enabled": true, "budget_lines": float64(3)}}
	assemble := func() Result {
		t.Helper()
		r, err := Assemble(root, "r-pick", "B1", entry, cfg, "", "forge", "1")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	picked := assemble()
	want := "## lessons: hand.md\nHand-written guidance first\n## lessons: memory\n- [b] Atomic store writes\n- [z] Atomic store writes\n"
	if !strings.Contains(picked.Text, want) || strings.Contains(picked.Text, "Use CSS colors") {
		t.Fatalf("ranked lessons: %s", picked.Text)
	}
	again := assemble()
	if picked.Text != again.Text || picked.SHA256 != again.SHA256 {
		t.Fatal("ranking is not deterministic")
	}
	entry.Set("owned_files", []any{"atomic.go"})
	entry.Set("test_files", []any{})
	lexical := assemble()
	if !strings.Contains(lexical.Text, "- [b] Atomic store writes\n- [z] Atomic store writes") {
		t.Fatalf("BM25 without a glob match: %s", lexical.Text)
	}
	entry.Set("owned_files", []any{"native/pack.go"})
	zeroDirectories := assemble()
	if !strings.Contains(zeroDirectories.Text, "- [b] Atomic store writes") {
		t.Fatalf("** zero-directory match: %s", zeroDirectories.Text)
	}
	entry.Set("owned_files", []any{"native/contextpack/pack.go"})
	entry.Set("test_files", []any{"native/contextpack/memory_test.go"})
	cfg["memory"].(map[string]any)["enabled"] = false
	disabled := assemble()
	if err := os.Remove(filepath.Join(dir, "lessons.jsonl")); err != nil {
		t.Fatal(err)
	}
	delete(cfg, "memory")
	legacy := assemble()
	if disabled.Text != legacy.Text || disabled.Lines != legacy.Lines || disabled.Tokens != legacy.Tokens {
		t.Fatal("memory off changed pack bytes")
	}
	if err := os.WriteFile(filepath.Join(dir, "lessons.jsonl"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg["memory"] = map[string]any{"enabled": true, "budget_lines": float64(40)}
	cfg["context"].(map[string]any)["max_lines"] = float64(legacy.Lines + 2)
	capped := assemble()
	if capped.Lines > legacy.Lines+2 || strings.Contains(capped.Text, "- [z]") || !strings.Contains(capped.Text, "- [b]") {
		t.Fatalf("cap=%d pack=%d: %s", legacy.Lines+2, capped.Lines, capped.Text)
	}
}
