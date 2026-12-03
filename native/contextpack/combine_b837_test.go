package contextpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB837ArchitectureReviewIdentity(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	text := "## UI\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A1 | design tokens | tokens.css | 2026-12-02 | accepted | consistent | no |\n## Commands\n- test: go test\n"
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "docs/architecture.md"), []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(text)
	first, err := ReviewDigest(root, map[string]any{}, nil)
	if err != nil || !strings.Contains(first, "A1") {
		t.Fatalf("missing architecture identity %q %v", first, err)
	}
	again, err := ReviewDigest(root, map[string]any{}, nil)
	if err != nil || again != first {
		t.Fatal("unstable digest")
	}
	write(strings.Replace(text, "tokens.css", "new-tokens.css", 1))
	changed, err := ReviewDigest(root, map[string]any{}, nil)
	if err != nil || changed == first {
		t.Fatal("decision change reused identity")
	}
	write(strings.Replace(text, "consistent", "new reason", 1))
	changed, err = ReviewDigest(root, map[string]any{}, nil)
	if err != nil || changed == first {
		t.Fatal("decision metadata reused identity")
	}
}
