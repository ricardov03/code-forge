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

func TestB1035SpendThresholdWarnings(t *testing.T) {
	for _, scope := range []string{"run", "coding", "review"} {
		t.Run(scope, func(t *testing.T) {
			o, stderr, _ := gateSetup(t, 100)
			rows := []ledger.Row{}
			warnings := []ledger.Row{}
			spent := 0.0
			deps := gateDeps(stderr, nil)
			deps.ReadRows = func() ([]ledger.Row, error) {
				return append([]ledger.Row{map[string]any{"event": "session", "run": "r1", "role": o.Role, "usd": spent}}, rows...), nil
			}
			write := func(row ledger.Object) error {
				data, _ := ledger.Stringify(row, false)
				var m map[string]any
				if err := json.Unmarshal(data, &m); err != nil {
					return err
				}
				rows = append(rows, m)
				if m["event"] == "budget.warn" {
					warnings = append(warnings, m)
				}
				return nil
			}
			p := &categoryPlan{category: scope, cap: 100, stopAt: 1, grantID: "g1", project: "unit"}
			if scope == "coding" {
				o.Role = "coder"
			} else {
				o.Role = "reviewer"
			}
			home := os.Getenv("HOME")
			if err := state.SaveRun(home, ledger.Object{{Key: "run_id", Value: "r1"}, {Key: "workspace", Value: t.TempDir()}, {Key: "autopilot", Value: ledger.Object{{Key: "grant_id", Value: "g1"}}}}); err != nil {
				t.Fatal(err)
			}
			g := gateEnv{o: o, deps: deps, home: home, writeRow: write}
			for i, value := range []float64{49, 50, 80, 100} {
				spent = value
				for attempt := 0; attempt < 2; attempt++ {
					ResetReservations() // emulate a fresh process, keeping the fake ledger
					var refused ledger.Object
					var err error
					if scope == "run" {
						refused, err = g.checkGate(100, 0, nil)
					} else {
						var release func()
						refused, release, err = g.categoryGate(p, "r1", "unit", time.UnixMilli(1800000000000), 0)
						if release != nil {
							release()
						}
					}
					if err != nil || (refused != nil) != (value == 100) {
						t.Fatalf("%v%% gate=%v err=%v", value, refused, err)
					}
				}
				if len(warnings) != i {
					t.Fatalf("%v%% warnings=%v; want %d", value, warnings, i)
				}
			}
			for i, threshold := range []float64{50, 80, 100} {
				row := warnings[i].(map[string]any)
				if row["threshold"] != threshold || row["scope"] != scope || row["run"] != "r1" {
					t.Fatalf("warning=%v", row)
				}
			}
			for _, threshold := range []string{"50%", "80%", "100%"} {
				if n := strings.Count(stderr.String(), "(≥ "+threshold+")"); n != 1 {
					t.Fatalf("%s repeated %d times: %s", threshold, n, stderr)
				}
			}
		})
	}
}
