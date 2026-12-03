package worker

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB837FrozenLiveArchitectureAndCache(t *testing.T) {
	fx, w, calls, packets := b1046Fixture(t, b545Cfg, false)
	doc := "## UI\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A1 | design tokens | tokens.css | 2026-12-02 | accepted | consistent | no |\n## Commands\n- test: go test\n"
	if err := os.MkdirAll(filepath.Join(fx.root, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(fx.root, "docs/architecture.md")
	if err := os.WriteFile(path, []byte(doc), 0644); err != nil {
		t.Fatal(err)
	}
	w.Cfg["gates"] = map[string]any{"custom": []any{map[string]any{"name": "live-architecture", "category": "auth", "hard": true, "argv": []any{"sh", "-c", "test -f docs/architecture.md"}}}}
	first := c30FrozenTicket(t, fx, w, "a.txt")
	if first.Get("approved") != true || len(*packets) == 0 || !strings.Contains((*packets)[0], "tokens.css") {
		t.Fatalf("live context absent: %v %v", first, *packets)
	}
	if !strings.Contains((*packets)[0], "hard checks passed: live-architecture") {
		t.Fatal("hard checks not carried into frozen packet")
	}
	// Same source diff and acceptance, new run: the only changed context is A1.
	rec, _, err := w.readRecord()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(doc, "tokens.css", "new-tokens.css", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	w.RunID = "architecture-cache-run"
	w.Key = bytes.Repeat([]byte{9}, 32)
	rec.Set("run_id", w.RunID)
	writeJSON(t, filepath.Join(fx.home, ".code-forge/runs", w.RunID+".json"), mustJSON(t, rec))
	before := *calls
	second := c30FrozenTicket(t, fx, w, "a.txt")
	if second.Get("approved") != true || *calls <= before {
		t.Fatalf("decision change reused approval: %v calls=%d", second, *calls)
	}
}
