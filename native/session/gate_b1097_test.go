package session

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// B1097: a spend threshold is reached only when spent > 0 and spent is at
// least the exact threshold amount. A tiny budget whose threshold amounts
// round to $0.0000 must not warn at zero spend.
func TestB1097TinyBudgetZeroSpendNoWarning(t *testing.T) {
	// Spend is kept to four decimals, so the non-zero cases use a cap whose
	// 80% amount (0.00024) rounds down to 0.0002: the old rounded compare
	// warned at 80% with 0.0002 spent.
	for _, tc := range []struct {
		name  string
		cap   float64
		spent float64
		want  []float64
	}{
		{"zero", 0.000001, 0, nil},
		{"zero-small", 0.0003, 0, nil},
		{"half", 0.0003, 0.0002, []float64{50}},
		{"full", 0.0003, 0.0003, []float64{50, 80, 100}},
	} {
		tiny := tc.cap
		for _, scope := range []string{"run", "coding"} {
			t.Run(tc.name+"/"+scope, func(t *testing.T) {
				o, stderr, _ := gateSetup(t, tiny)
				rows := []ledger.Row{}
				var warnings []float64
				deps := gateDeps(stderr, nil)
				deps.ReadRows = func() ([]ledger.Row, error) {
					return append([]ledger.Row{map[string]any{"event": "session", "run": "r1", "role": "coder", "usd": tc.spent}}, rows...), nil
				}
				write := func(row ledger.Object) error {
					data, _ := ledger.Stringify(row, false)
					var m map[string]any
					if err := json.Unmarshal(data, &m); err != nil {
						return err
					}
					rows = append(rows, m)
					if m["event"] == "budget.warn" {
						warnings = append(warnings, m["threshold"].(float64))
					}
					return nil
				}
				o.Role = "coder"
				home := os.Getenv("HOME")
				if err := state.SaveRun(home, ledger.Object{{Key: "run_id", Value: "r1"}, {Key: "workspace", Value: t.TempDir()}, {Key: "autopilot", Value: ledger.Object{{Key: "grant_id", Value: "g1"}}}}); err != nil {
					t.Fatal(err)
				}
				g := gateEnv{o: o, deps: deps, home: home, writeRow: write}
				if scope == "run" {
					if _, err := g.checkGate(tiny, 0, nil); err != nil {
						t.Fatal(err)
					}
				} else {
					p := &categoryPlan{category: scope, cap: tiny, stopAt: 1, grantID: "g1", project: "unit"}
					_, release, err := g.categoryGate(p, "r1", "unit", time.UnixMilli(1800000000000), 0)
					if release != nil {
						release()
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				if len(warnings) != len(tc.want) {
					t.Fatalf("spent %v: budget.warn thresholds=%v; want %v", tc.spent, warnings, tc.want)
				}
				for i := range tc.want {
					if warnings[i] != tc.want[i] {
						t.Fatalf("spent %v: budget.warn thresholds=%v; want %v", tc.spent, warnings, tc.want)
					}
				}
				if got := strings.Count(stderr.String(), "(≥ "); got != len(tc.want) {
					t.Fatalf("spent %v: %d warning lines; want %d: %s", tc.spent, got, len(tc.want), stderr)
				}
			})
		}
	}
}
