package contextpack

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB837ContextAcceptedSoftRulesAndDesignSource(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	text := `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | stack | yes |
## UI
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A2 | design tokens | design/tokens.css | 2026-12-02 | accepted | tokens | yes |
| A3 | UI library | SupersededUI | 2026-12-02 | superseded by A4 | old | yes |
| A4 | UI library | PrimeVue | 2026-12-02 | accepted | current | yes |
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
	for _, want := range []string{"## architecture decisions", "| A1 | backend | Laravel 12 |", "dates-review (decision A1; machine: false)", "actions (decision A1; machine: false)", "design-source: A2 design/tokens.css"} {
		if !strings.Contains(r.Text, want) {
			t.Fatalf("missing %s: %s", want, r.Text)
		}
	}
	for _, bad := range []string{"SupersededUI", "boost-mcp (decision", "phpstan (decision"} {
		if strings.Contains(r.Text, bad) {
			t.Fatalf("unexpected %s: %s", bad, r.Text)
		}
	}
}
