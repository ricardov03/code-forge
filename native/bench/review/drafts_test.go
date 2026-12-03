package reviewbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func b1076Events() []any {
	return []any{
		map[string]any{"event": "review.approved", "run": "r", "block": "B1", "file": "a.go", "content_hash": "hash1", "ts": "2026-11-11T09:00:00Z"},
		map[string]any{"event": "gate.red", "run": "other", "block": "B1", "gate": "test", "ts": "2026-11-11T10:00:00Z"},
		map[string]any{"event": "outcome", "outcome": "reverted", "outcome_source": "git", "block": "B1", "file": "a.go", "commit": "fake-commit", "committed_at": "2026-11-11T10:00:00Z", "ts": "2026-11-12T09:00:00Z"},
		map[string]any{"event": "gate.red", "run": "r", "block": "B1", "gate": "test", "ts": "2026-11-11T11:00:00Z"},
		map[string]any{"event": "review.approved", "run": "r", "block": "B1", "file": "a.go", "content_hash": "later", "ts": "2026-11-12T08:00:00Z"},
	}
}
func TestB1076DraftsDeduplicateAndStayUnscored(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "bench", "review")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	frozen, err := os.ReadFile("../../../bench/review/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "cases.json"), frozen, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	n, err := CaptureDrafts(root, b1076Events())
	if err != nil || n != 2 {
		t.Fatalf("drafts=%d error=%v", n, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".code-forge", "bench", "review", "drafts", "r"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("draft files=%d %v", len(entries), err)
	}
	for _, entry := range entries {
		raw, e := os.ReadFile(filepath.Join(root, ".code-forge", "bench", "review", "drafts", "r", entry.Name()))
		if e != nil {
			t.Fatal(e)
		}
		var d Draft
		if e = json.Unmarshal(raw, &d); e != nil {
			t.Fatal(e)
		}
		if d.Status != "draft" || d.ContentHash != "hash1" || len(d.Template.Expected) != 0 || d.File != "a.go" {
			t.Fatalf("draft=%+v", d)
		}
	}
	if n, err = CaptureDrafts(root, b1076Events()); err != nil || n != 0 {
		t.Fatalf("duplicate drafts %d %v", n, err)
	}
	after, err := Load(dir)
	if err != nil || len(after) != len(before) {
		t.Fatalf("drafts changed scored corpus: %d %v", len(after), err)
	}
	for i := range before {
		if before[i].ID != after[i].ID {
			t.Fatal("scored set changed")
		}
	}
}
func TestB1076DraftsRejectSymlinkDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, ".code-forge")); err != nil {
		t.Fatal(err)
	}
	if n, err := CaptureDrafts(root, b1076Events()); err == nil || n != 0 {
		t.Fatalf("redirected drafts: %d %v", n, err)
	}
}
