package review

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"strings"
	"testing"
)

func TestB837ArchitectureFindingDecisionMustExist(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"docs/architecture.md": b837Decisions}})
	f := ledger.Object{{Key: "id", Value: "F1"}, {Key: "file", Value: "a.go"}, {Key: "line_start", Value: float64(1)}, {Key: "line_end", Value: float64(1)}, {Key: "severity", Value: "warning"}, {Key: "category", Value: "architecture"}, {Key: "decision", Value: "A2"}, {Key: "claim", Value: "Use design tokens"}, {Key: "evidence", Value: "Literal colour"}, {Key: "fix", Value: "Use the token"}}
	answer := ledger.Object{{Key: "passed", Value: false}, {Key: "summary", Value: "Architecture finding"}, {Key: "reviewed_hunks", Value: []any{}}, {Key: "findings", Value: []any{f}}}
	session := ledger.Object{{Key: "status", Value: "ok"}, {Key: "exit_code", Value: float64(0)}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: float64(1000)}}}}
	r := oneRun{in: Input{RepoRoot: repo, Cfg: map[string]any{}}, packet: &Packet{HunkHeaders: []string{}}}
	if v := r.validate(session); !v.OK {
		t.Fatalf("valid A2 refused: %+v", v)
	}
	f.Set("decision", "A99")
	if v := r.validate(session); v.OK || !strings.Contains(v.Detail, "A99") {
		t.Fatalf("unknown A99: %+v", v)
	}
	f.Set("decision", "A3")
	if v := r.validate(session); v.OK || !strings.Contains(v.Detail, "A3") {
		t.Fatalf("superseded A3: %+v", v)
	}
}
