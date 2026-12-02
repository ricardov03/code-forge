package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Complete on-disk plan fixtures exercise the real checker, including facts,
// ownership, lane decisions, caller map and the named test command.
const b1034Plan = `# Status amendment
## §0 Facts sheet
- brief: ` + "`brief.md`" + `
- brief_sha256: ` + "`%s`" + `
<!-- facts-json
[{"fact_id":"F1","claim":"--json","kind":"flag","command":"rg -- --json cmd/status.go","tag":"VERIFIED"}]
-->
## §0.x Acceptance clauses the facts sheet cannot back
none
## §2 Blocks
| id | level | owned_files | cases | lines | acceptance | test_command |
|---|---|---|---|---|---|---|
| B1 | L1 | ` + "`cmd/status.go`" + ` | 2 | 52 | %s | %s |
## §3 Caller map
B1 status → CLI user.
## §4 Dispatch order
1. B1
`

func TestB1034PlanRegressionFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, clause, command string
		want                  bool
	}{
		{"passing.plan.md", "regression: --json preserves the prior output (TestStatusLegacy, F1)", "go test ./cmd -run '^TestStatusLegacy$'", true},
		{"refused.plan.md", "--json adds a field (F1)", "go test ./cmd -run '^TestNewField$'", false},
		{"unrun.plan.md", "regression: --json preserves prior output (TestStatusLegacy, F1)", "go test ./cmd -run '^TestNewField$'", false},
		{"unnamed.plan.md", "regression: --json preserves prior output (F1)", "go test ./cmd", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "cmd"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "cmd/status.go"), []byte("package cmd\n"), 0644); err != nil {
				t.Fatal(err)
			}
			brief := []byte("Preserve status output while adding a field.\n")
			if err := os.WriteFile(filepath.Join(root, "brief.md"), brief, 0644); err != nil {
				t.Fatal(err)
			}
			text := fmt.Sprintf(b1034Plan, fmt.Sprintf("%x", sha256.Sum256(brief)), tc.clause, tc.command)
			path := filepath.Join(root, tc.name)
			if err := os.WriteFile(path, []byte(text), 0644); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got, err := checkPlan(planCheckInput{text: string(data), planPath: path, root: root, limits: planLimits{2, 80, 2000}, decisions: []ledger.Row{map[string]any{"event": "decision", "question": "lane", "block": "B1", "answer": "L1", "source": "rules"}}})
			if err != nil || got.ok != tc.want {
				t.Fatalf("plan check: ok=%v err=%v errors=%v; want %v", got.ok, err, got.errors, tc.want)
			}
			if !tc.want && !strings.Contains(strings.Join(got.errors, "\n"), "regression clause") {
				t.Fatalf("missing regression diagnostic: %v", got.errors)
			}
		})
	}
}
