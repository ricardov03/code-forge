package contextpack

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"strings"
	"testing"
)

func TestB835BeforeCommitArchitectureChecks(t *testing.T) {
	cfg := map[string]any{"gates": map[string]any{"custom": []any{map[string]any{"name": "money-check", "argv": []any{"true"}, "category": "money", "hard": false}, map[string]any{"name": "soft", "argv": []any{"false"}}}}}
	entry := ledger.Object{{Key: "level", Value: "L2"}, {Key: "owned_files", Value: []any{"a.go"}}, {Key: "test_files", Value: []any{}}}
	r, err := Assemble(t.TempDir(), "r1", "B1", entry, cfg, "", "/tools/code-forge", "1.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## before commit (architecture checks)", "/tools/code-forge gates precommit", "money-check (hard gate"} {
		if !strings.Contains(r.Text, want) {
			t.Fatalf("missing %s: %s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, "soft (hard gate") {
		t.Fatal(r.Text)
	}
}
