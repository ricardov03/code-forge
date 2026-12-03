package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

func TestB1137NeverStartedWorkerHeartbeat(t *testing.T) {
	for _, scenario := range []string{"absent", "stale", "live"} {
		t.Run(scenario, func(t *testing.T) {
			f := newB489Fix(t)
			began := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
			clock := began.Add(14 * time.Minute)
			rec, err := state.ReadRun(f.home, "r1")
			if err != nil {
				t.Fatal(err)
			}
			rec.Set("started_at", began.Format(time.RFC3339Nano))
			rec.Set("blocks", ledger.Object{})
			if err := state.SaveRun(f.home, rec); err != nil {
				t.Fatal(err)
			}
			heartbeat := filepath.Join(f.tmpRoot, "r1", "coder.heartbeat")
			if scenario != "absent" {
				b460Write(t, heartbeat, "")
				stamp := began
				if scenario == "live" {
					stamp = began.Add(14 * time.Minute)
				}
				if err := os.Chtimes(heartbeat, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			want := began.Add(15 * time.Minute)
			if scenario == "live" {
				want = began.Add(29 * time.Minute)
			}
			oldServing := workerServing
			t.Cleanup(func() { workerServing = oldServing })
			var loop *worker.Loop
			workerServing = func(l *worker.Loop) {
				loop = l
				l.Now = func() time.Time { return clock }
				l.Runner.Now = l.Now
				l.Idle.Activity.ReadRows = func() ([]any, error) { return []any{}, nil }
				l.Wait = func(time.Duration, <-chan struct{}) {
					clock = clock.Add(time.Minute)
					if clock.After(want) {
						l.StopWith("test-timeout", "missed idle deadline")
					}
				}
			}
			code, _, stderr := b460Call(t, "worker", "--run", "r1")
			if loop == nil {
				t.Fatalf("worker never served: %d %s", code, stderr)
			}
			reason, _ := loop.ExitReason()
			if code != 0 || reason != "idle" || !clock.Equal(want) {
				t.Fatalf("scenario=%s worker=%d reason=%s at=%s want=%s stderr=%s", scenario, code, reason, clock, want, stderr)
			}
			rows, err := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge", "ledger"), "unit")
			if err != nil {
				t.Fatal(err)
			}
			idle, exits := 0, 0
			for _, raw := range rows {
				row, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if row["event"] != "worker.idle_exit" && row["event"] != "worker.exit" {
					continue
				}
				verified, err := sign.VerifyRow(row, f.key)
				if err != nil || !verified.OK {
					t.Fatalf("invalid signed row: %v %v", verified, err)
				}
				if row["event"] == "worker.idle_exit" {
					idle++
				} else {
					exits++
					if row["reason"] != "idle" {
						t.Fatalf("exit reason: %v", row)
					}
				}
			}
			if idle != 1 || exits != 1 {
				t.Fatalf("idle rows=%d exit rows=%d", idle, exits)
			}
			entries, _ := filepath.Glob(filepath.Join(f.root, ".code-forge", "workers", "*.json"))
			if len(entries) != 0 || b489Exists(filepath.Join(worker.QueueDir(f.root), "worker.json")) {
				t.Fatalf("worker announcement survived: %v", entries)
			}
			if strings.Contains(stderr, "test-timeout") {
				t.Fatal(stderr)
			}
		})
	}
}
