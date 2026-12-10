package worker

import (
	"os"
	"testing"
	"time"
)

func TestB1277TicketFloor(t *testing.T) {
	b1277TicketFloor(t, false)
}

func TestB1277SpeedCheckTicketStart(t *testing.T) {
	if os.Getenv("CODE_FORGE_SPEED_CHECK") != "1" {
		t.Skip("ticket-start timing requires a quiet machine; set CODE_FORGE_SPEED_CHECK=1")
	}
	b1277TicketFloor(t, true)
}

func b1277TicketFloor(t *testing.T, speed bool) {
	t.Setenv("GOMAXPROCS", "")
	os.Unsetenv("GOMAXPROCS")
	cfg := map[string]any{"runtime": map[string]any{"max_procs": float64(1)}, "review": map[string]any{}}
	for _, c := range []struct {
		tickets any
		want    int
	}{{nil, 2}, {float64(2), 2}, {float64(1), 1}} {
		cfg["review"].(map[string]any)["parallel_tickets"] = c.tickets
		if got := ParallelTickets(cfg); got != c.want {
			t.Errorf("tickets %v at cap 1 = %d want %d", c.tickets, got, c.want)
		}
	}
	cfg["review"].(map[string]any)["parallel_tickets"] = float64(2)
	f := newFixture(t, "")
	runs := newFakeRuns()
	ids := []string{writeTicket(t, f.root, 1, "2026-12-08T00:00:01Z"), writeTicket(t, f.root, 2, "2026-12-08T00:00:02Z")}
	for _, id := range ids {
		runs.gate(id)
	}
	p := &Pool{Root: f.root, Run: "r1", PollMs: 5, RunOne: runs.run(f.root), Settings: func() (map[string]any, any) { return cfg, nil }, FileKey: func(id string) (FileKey, bool) { return FileKey{id, "B1277"}, true }}
	done := make(chan int, 1)
	start := time.Now()
	go func() {
		n, err := p.Drain()
		if err != nil {
			t.Error(err)
		}
		done <- n
	}()
	defer func() {
		for _, id := range ids {
			close(runs.gate(id))
		}
		select {
		case n := <-done:
			if n != 2 {
				t.Errorf("drained=%d want 2", n)
			}
		case <-time.After(30 * time.Second):
			t.Error("drain did not stop")
		}
	}()
	for runs.startedN() != 2 && time.Since(start) < 30*time.Second {
		time.Sleep(time.Millisecond)
	}
	elapsed := time.Since(start)
	t.Logf("two tickets at cap 1 started in %s", elapsed)
	if n := runs.startedN(); n != 2 {
		t.Fatalf("started=%d want 2 simultaneously", n)
	}
	if speed && elapsed >= 5*time.Second {
		t.Fatalf("start time=%s want under 5s", elapsed)
	}
}
