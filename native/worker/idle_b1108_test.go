package worker

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1108IdleMinutes(t *testing.T) {
	for _, tt := range []struct {
		m    map[string]any
		want float64
	}{
		{nil, 15}, {map[string]any{"idle_exit_minutes": float64(0), "idle_exit_hours": float64(24)}, 0},
		{map[string]any{"idle_exit_minutes": float64(3), "idle_exit_hours": float64(24)}, 3},
		{map[string]any{"idle_exit_hours": float64(0)}, 0}, {map[string]any{"idle_exit_hours": float64(.25)}, 15},
		{map[string]any{"idle_exit_hours": float64(2)}, 120},
		{map[string]any{"idle_exit_minutes": math.NaN()}, 15},
		{map[string]any{"idle_exit_minutes": math.Inf(1)}, 15},
		{map[string]any{"idle_exit_minutes": float64(-1)}, 15},
		{map[string]any{"idle_exit_minutes": "3", "idle_exit_hours": float64(24)}, 15},
	} {
		if got := IdleExitMinutes(map[string]any{"worker": tt.m}); got != tt.want {
			t.Fatalf("%v = %v, want %v", tt.m, got, tt.want)
		}
	}
}

func TestB1108LaneIdleClock(t *testing.T) {
	for _, scenario := range []string{"closed", "open", "unknown", "empty", "pending", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			clock := fixedNow
			fx := newB488Fix(t)
			blocks := `"B1":{"status":"closed"}`
			switch scenario {
			case "open":
				blocks = `"B1":{"status":"open"}`
			case "unknown":
				blocks = `"B1":{"status":"awaiting_human_check"}`
			case "empty":
				blocks = ""
			}
			fx.record(t, `{"run_id":"r1","project":"unit","workspace":"`+fx.root+`","status":"active","started_at":"`+clock.Format(time.RFC3339Nano)+`","blocks":{`+blocks+`}}`)
			w := fx.runner(&clock)
			w.Cfg = map[string]any{}
			if scenario == "disabled" {
				w.Cfg["worker"] = map[string]any{"idle_exit_minutes": float64(0)}
			}
			l := b489Loop(t, fx, w, 1)
			l.Now = func() time.Time { return clock }
			stopped := 0
			l.Worker.o.StartDaemon = func() (func(), error) { return func() { stopped++ }, nil }
			if err := l.Worker.StartDaemon(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { l.Stop(); l.release() })
			idle := NewLaneIdle(w)
			if idle == nil {
				t.Fatal("lane idle policy was not created")
			}
			// Avoid filesystem mtimes for the open-block case: readiness must stop
			// the activity walker before any Git or wall-clock work is attempted.
			idle.Activity.Git = func(string, ...string) (string, error) { t.Fatal("unexpected git check"); return "", nil }
			id := ""
			if scenario == "pending" {
				id = fx.ticket(t, "r1", "B1", "a.txt", sha("x"))
			}
			clock = clock.Add(14 * time.Minute)
			idle.Check(l)
			if l.Worker.Stopping() {
				t.Fatal("stopped before 15 minutes")
			}
			clock = clock.Add(time.Minute)
			idle.Check(l)
			if scenario == "closed" || scenario == "empty" {
				if !l.Worker.Stopping() || stopped != 1 {
					t.Fatalf("worker stopping=%v serve stops=%d", l.Worker.Stopping(), stopped)
				}
				data, err := os.ReadFile(filepath.Join(fx.home, ".code-forge", "ledger", "unit.jsonl"))
				if err != nil {
					t.Fatal(err)
				}
				rows, err := ledger.ReadAllRows(filepath.Dir(filepath.Join(fx.home, ".code-forge", "ledger", "unit.jsonl")), "unit")
				if err != nil {
					t.Fatal(err)
				}
				count := 0
				for _, v := range rows {
					if m, ok := v.(map[string]any); ok && m["event"] == "worker.idle_exit" {
						count++
						if !verified(ledger.ObjectFromMap(m), w.Key) {
							t.Fatal("unsigned idle row")
						}
					}
				}
				if count != 1 || !strings.Contains(string(data), `"idle_hours":0.25`) {
					t.Fatalf("idle rows: %s", data)
				}
			} else if l.Worker.Stopping() || stopped != 0 {
				t.Fatalf("stopped busy/unknown/disabled lane: %s", scenario)
			}
			if scenario == "pending" {
				if err := os.Rename(filepath.Join(QueueDir(fx.root), id+".json"), filepath.Join(fx.root, "moved.json")); err != nil {
					t.Fatal(err)
				}
				clock = clock.Add(15 * time.Minute)
				idle.Check(l)
				if !l.Worker.Stopping() || stopped != 1 {
					t.Fatal("pending ticket did not defer the idle clock")
				}
			}
		})
	}
}
