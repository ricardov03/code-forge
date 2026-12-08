package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

func TestB1108IdleConfigContract(t *testing.T) {
	cfg, _, err := config.ParseTextOrdered(b791Fixed, "example.yml")
	if err != nil {
		t.Fatal(err)
	}
	cfg["worker"] = map[string]any{"idle_exit_minutes": float64(15)}
	if err := config.ValidateSchema(cfg, ""); err != nil {
		t.Fatalf("minutes rejected: %v", err)
	}
	generated := initNewKeys(nil)
	w, _ := generated.Get("worker").(ledger.Object)
	if w.Get("idle_exit_minutes") != float64(15) {
		t.Fatalf("init default: %v", generated)
	}
	for _, value := range []float64{0, .25, 24} {
		old := ledger.Object{{Key: "worker", Value: ledger.Object{{Key: "idle_exit_hours", Value: value}}}}
		if w, _ := initNewKeys(old).Get("worker").(ledger.Object); w.Get("idle_exit_minutes") != nil {
			t.Fatalf("init masked hours=%v", value)
		}
	}
	path := filepath.Join(t.TempDir(), ".code-forge.yml")
	if err := os.WriteFile(path, []byte(strings.Replace(b791Fixed, "worker:\n  idle_exit_minutes: 15\n  max_idle_hours: 24\n", "", 1)+"\nworker:\n  idle_exit_hours: 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := config.LoadSnapshotFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if worker.IdleExitMinutes(snapshot.Map) != 0 {
		t.Fatal("loader masked explicit legacy opt-out")
	}
	text := "version: 1\nworker: {}\n"
	fixed := cfxRun(".code-forge.yml", text)
	if fixed.unsafe != "" || !strings.Contains(fixed.after, "idle_exit_minutes: 15") || !strings.Contains(fixed.after, "max_idle_hours: 24") {
		t.Fatalf("fix default: %+v", fixed)
	}
	for _, entry := range []string{"idle_exit_hours: 0", "idle_exit_hours: 2", "idle_exit_minutes: 0"} {
		original := "version: 1\nworker:\n  " + entry + " # keep\n  max_idle_hours: 24\nmvp:\n  report_hours: 4\n  at_risk_factor: 1.2\n"
		got := cfxRun(".code-forge.yml", original)
		if got.unsafe != "" || got.after != original {
			t.Fatalf("fix changed explicit policy: %+v", got)
		}
	}
	cfg["worker"] = map[string]any{"idle_exit_minutes": float64(-1)}
	if config.ValidateSchema(cfg, "") == nil {
		t.Fatal("negative minutes accepted")
	}
}

func TestB1108WorkerServeExitsCompletedLane(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newB489Fix(t)
	rec, err := state.ReadRun(f.home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	began := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	rec.Set("started_at", began.Format(time.RFC3339Nano))
	rec.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "closed"}}}})
	if err := state.SaveRun(f.home, rec); err != nil {
		t.Fatal(err)
	}
	daemonStops := 0
	oldDaemon := workerStartDaemon
	t.Cleanup(func() { workerStartDaemon = oldDaemon })
	workerStartDaemon = func(string, map[string]any) (func(), error) { return func() { daemonStops++ }, nil }
	oldServing := workerServing
	t.Cleanup(func() { workerServing = oldServing })
	var loop *worker.Loop
	clock := began.Add(14 * time.Minute)
	workerServing = func(l *worker.Loop) {
		loop = l
		l.Now = func() time.Time { return clock }
		l.Runner.Now = l.Now
		l.Idle.Activity.ReadRows = func() ([]any, error) { return []any{}, nil }
		l.Wait = func(time.Duration, <-chan struct{}) {
			clock = clock.Add(time.Minute)
			if clock.After(began.Add(15 * time.Minute)) {
				l.StopWith("test-timeout", "did not idle-exit at fifteen minutes")
			}
		}
	}
	code, _, stderr := b460Call(t, "worker", "--run", "r1")
	if loop == nil {
		t.Fatalf("worker never served: %d %s", code, stderr)
	}
	reason, _ := loop.ExitReason()
	if code != 0 || reason != "idle" || daemonStops != 1 || clock.Sub(began) != 15*time.Minute {
		t.Fatalf("worker=%d reason=%s serve stops=%d elapsed=%v stderr=%s", code, reason, daemonStops, clock.Sub(began), stderr)
	}
	data, err := os.ReadFile(filepath.Join(f.home, ".code-forge", "ledger", "unit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	idleRows := 0
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, `"event":"worker.idle_exit"`) {
			continue
		}
		idleRows++
		row, err := ledger.ParseObject([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		mac, _ := row.Get("mac").(string)
		if mac == "" {
			t.Fatal("idle exit row is unsigned")
		}
	}
	if idleRows != 1 {
		t.Fatalf("idle exit rows=%d: %s", idleRows, data)
	}

	if b489Exists(filepath.Join(worker.QueueDir(f.root), "worker.json")) {
		t.Fatal("worker announcement survived idle exit")
	}
}
