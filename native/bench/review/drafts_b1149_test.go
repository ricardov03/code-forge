package reviewbench

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestB1149DraftStorageAndLegacyReader(t *testing.T) {
	root := t.TempDir()
	n, err := CaptureDrafts(root, b1076Events())
	if err != nil || n != 2 {
		t.Fatalf("capture=%d %v", n, err)
	}
	dir := filepath.Join(root, ".code-forge", "bench", "review", "drafts", "r")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatalf("run-scoped drafts=%v err=%v", files, err)
	}
	if _, err = os.Stat(filepath.Join(root, "bench")); !os.IsNotExist(err) {
		t.Fatalf("wrote tracked bench directory: %v", err)
	}
	if n, err = CaptureDrafts(root, b1076Events()); err != nil || n != 0 {
		t.Fatalf("dedup=%d %v", n, err)
	}

	// The CLI reader contract is exercised by TestB1149BenchListsCurrentAndLegacyDrafts.
	// Here prove that neither legacy candidates nor newly captured drafts enter scoring.
	legacy := filepath.Join(root, "bench", "review", "drafts")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var d Draft
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if d.Status != "draft" || len(d.Template.Expected) != 0 {
		t.Fatalf("promoted unconfirmed draft: %+v", d)
	}
	legacyFile := filepath.Join(legacy, "legacy.json")
	if err = os.WriteFile(legacyFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	frozen, err := os.ReadFile("../../../bench/review/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	corpus := filepath.Dir(legacy)
	if err = os.WriteFile(filepath.Join(corpus, "cases.json"), frozen, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := Load("../../../bench/review")
	if err != nil {
		t.Fatal(err)
	}
	after, err := Load(corpus)
	if err != nil || len(after) != len(before) {
		t.Fatalf("draft changed scored corpus: %d / %d %v", len(after), len(before), err)
	}
	got, err := os.ReadFile(legacyFile)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("legacy draft changed: %s %v", got, err)
	}
}

func TestB1149DraftRunCannotEscapeState(t *testing.T) {
	root := t.TempDir()
	rows := b1076Events()
	for _, raw := range rows {
		if row, ok := raw.(map[string]any); ok && row["run"] == "r" {
			row["run"] = "../escape"
		}
	}
	if n, err := CaptureDrafts(root, rows); err == nil || n != 0 {
		t.Fatalf("unsafe run capture=%d err=%v", n, err)
	}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			t.Errorf("unsafe run wrote %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
