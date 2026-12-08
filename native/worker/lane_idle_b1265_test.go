package worker

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

func b1265Loop(t *testing.T, clock *time.Time, review bool) (*Loop, *b488Fix) {
	t.Helper()
	f := newB488Fix(t)
	f.record(t, fmt.Sprintf(`{"run_id":"r1","project":"unit","workspace":%q,"status":"active","started_at":%q,"blocks":{"B1":{"status":"open","review_only":%t}}}`, f.root, clock.Format(time.RFC3339Nano), review))
	w := f.runner(clock)
	w.Cfg = map[string]any{"worker": map[string]any{"max_idle_hours": float64(24)}}
	l := b489Loop(t, f, w, 1)
	l.Now = func() time.Time { return *clock }
	t.Cleanup(func() { l.Stop(); l.release() })
	return l, f
}

func TestB1265LiveOwnerOrPendingKeepsWorker(t *testing.T) {
	for _, scenario := range []string{"live", "pending", "running", "coder", "unknown", "reused-pid"} {
		t.Run(scenario, func(t *testing.T) {
			clock := fixedNow
			l, f := b1265Loop(t, &clock, scenario != "coder")
			c := NewLaneLifetime()
			if c == nil {
				t.Fatal("missing worker lifetime policy")
			}
			c.Grace = time.Second
			c.Owner = map[string]string{"CODE_FORGE_OWNER_PID": "2147483647"}
			if scenario == "live" || scenario == "reused-pid" {
				token, _ := testslot.ProcessStart(os.Getpid())
				if scenario == "reused-pid" {
					token += "-other-process"
				}
				c.Owner = map[string]string{"CODE_FORGE_OWNER_PID": strconv.Itoa(os.Getpid()), "CODE_FORGE_OWNER_TOKEN": token}
			}
			if scenario == "pending" {
				f.ticket(t, "r1", "B1", "a.txt", sha("x"))
			}
			if scenario == "running" {
				l.Pool.mu.Lock()
				l.Pool.init()
				l.Pool.active["in-flight"] = true
				l.Pool.mu.Unlock()
			}
			if scenario == "unknown" {
				f.record(t, `{"run_id":"r1","project":"unit","status":"active","blocks":{"B1":{"status":"awaiting_human_check","review_only":true}}}`)
			}
			c.Check(l)
			clock = clock.Add(2 * time.Second)
			c.Check(l)
			want := scenario == "reused-pid"
			if l.Worker.Stopping() != want {
				t.Fatalf("%s stopping=%v want=%v", scenario, l.Worker.Stopping(), want)
			}
		})
	}
}

func TestB1265MaxIdleHoursWithOpenBlocks(t *testing.T) {
	for _, hours := range []float64{0, 1, 24} {
		t.Run(fmt.Sprint(hours), func(t *testing.T) {
			clock := fixedNow
			l, _ := b1265Loop(t, &clock, false)
			l.Runner.Cfg["worker"] = map[string]any{"max_idle_hours": hours}
			c := NewLaneLifetime()
			if c == nil {
				t.Fatal("missing worker lifetime policy")
			}
			c.Owner = nil
			c.Check(l)
			clock = clock.Add(25 * time.Hour)
			c.Check(l)
			if l.Worker.Stopping() != (hours != 0) {
				t.Fatalf("hours=%v stopping=%v", hours, l.Worker.Stopping())
			}
			t.Logf("max_idle_hours=%v measured_ticket_idle_hours=25 stopping=%v", hours, l.Worker.Stopping())
		})
	}
	t.Run("fresh-worker-old-run", func(t *testing.T) {
		clock := fixedNow
		l, f := b1265Loop(t, &clock, false)
		f.record(t, fmt.Sprintf(`{"run_id":"r1","project":"unit","workspace":%q,"started_at":%q,"blocks":{"B1":{"status":"open"}}}`, f.root, clock.Add(-48*time.Hour).Format(time.RFC3339Nano)))
		c := NewLaneLifetime()
		if c == nil {
			t.Fatal("missing worker lifetime policy")
		}
		c.Owner = nil
		c.Check(l)
		if l.Worker.Stopping() {
			t.Fatal("fresh worker stopped on old run")
		}
	})
	if got := MaxIdleHours(nil); got != 24 {
		t.Fatalf("default=%v", got)
	}
}
