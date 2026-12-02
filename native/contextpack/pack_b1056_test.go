package contextpack

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1056CoderContextUsesLiveLibraryDocs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	text := `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | stack | yes |
## Commands
- test: vendor/bin/pest
`
	if err := os.WriteFile(filepath.Join(root, "docs/architecture.md"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Assemble(root, "r1", "B1", ledger.Object{{Key: "level", Value: "L2"}, {Key: "owned_files", Value: []any{"a.go"}}, {Key: "test_files", Value: []any{}}}, map[string]any{}, "", "code-forge", "1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docs-MCP: laravel-boost", "use this live docs MCP for library APIs", "code-forge architect docs-check"} {
		if !strings.Contains(r.Text, want) {
			t.Fatalf("missing %s: %s", want, r.Text)
		}
	}
}
