package review

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"strings"
	"testing"
)

func TestB837FrozenDecisionFindings(t *testing.T) {
	useRepoLenses(t)
	doc := "## UI\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A1 | design tokens | tokens.css | 2026-12-02 | accepted | consistent | no |\n## Commands\n- test: go test\n"
	repo := buildRepo(t, fixture{Commit: map[string]string{"docs/architecture.md": doc, "a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// change\n"}})
	cfg := map[string]any{"levels": map[string]any{"L2": map[string]any{"provider": "anthropic", "model": "fake"}}}
	for _, decision := range []any{"A1", nil, "absent", "A99"} {
		b, fits, err := PrepareFrozen(LightInput{RepoRoot: repo, Files: []string{"a.go"}, Cfg: cfg, WorkDir: t.TempDir()}, strings.Repeat("a", 40), "s")
		if err != nil || !fits {
			t.Fatalf("prepare: %v %v", fits, err)
		}
		result, err := b.Run(Deps{Spawn: func(o SpawnOpts) (ledger.Object, error) {
			f := ledger.Object{{Key: "id", Value: "F1"}, {Key: "file", Value: "a.go"}, {Key: "line_start", Value: 1.0}, {Key: "line_end", Value: 1.0}, {Key: "severity", Value: "warning"}, {Key: "category", Value: "architecture"}, {Key: "claim", Value: "Use tokens"}, {Key: "evidence", Value: "literal"}, {Key: "fix", Value: "use token"}}
			if decision != "absent" {
				f.Set("decision", decision)
			}
			heads := []any{}
			for _, h := range b.packet.HunkHeaders {
				heads = append(heads, h)
			}
			answer := ledger.Object{{Key: "passed", Value: false}, {Key: "summary", Value: "checked"}, {Key: "reviewed_hunks", Value: heads}, {Key: "findings", Value: []any{f}}, {Key: "resolved", Value: []any{ledger.Object{{Key: "id", Value: "a.go"}, {Key: "resolved", Value: false}, {Key: "why", Value: "architecture finding"}, {Key: "current_lines", Value: b.hashes["a.go"]}}}}}
			return ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_in", Value: 1000.0}, {Key: "tokens_out", Value: 500.0}}}}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		if decision == "A99" {
			if result.Get("status") != "unavailable" {
				t.Fatalf("unknown decision accepted: %v", result)
			}
		} else if result.Get("status") != "reviewed" {
			t.Fatalf("decision %v refused: %v", decision, result)
		}
	}
}
