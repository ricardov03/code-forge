package main

import (
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

func TestB1265OwnerDeadStopsDuringSweep(t *testing.T) {
	f := newB489Fix(t)
	f.ticket(t, "B1", "a.txt", "hello\nworld\n")
	if err := state.UpdateRun(f.home, "r1", func(rec *ledger.Object) error {
		blocks := blockObject(rec.Get("blocks"))
		for _, field := range blocks {
			b := blockObject(field.Value)
			b.Set("status", "open")
			b.Set("review_only", true)
			blocks.Set(field.Key, b)
		}
		rec.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODE_FORGE_OWNER_PID", "2147483647")
	t.Setenv("CODE_FORGE_OWNER_GRACE", "1s")
	clock := time.Now()
	oldServing := workerServing
	t.Cleanup(func() { workerServing = oldServing })
	var loop *worker.Loop
	workerServing = func(l *worker.Loop) {
		loop = l
		l.Now = func() time.Time { return clock }
	}
	sweeps := 0
	workerOrphans = func(_ string, stopping func() bool) func() {
		return func() {
			sweeps++
			clock = clock.Add(time.Second)
			if stopping() {
				t.Error("stopped before owner grace")
			}
			clock = clock.Add(time.Second)
			if !stopping() {
				t.Error("owner-dead exit waited for the whole orphan sweep")
				loop.Stop() // fallback on the base, so an assertion cannot hang
			}
		}
	}
	code, _, text := b460Call(t, "worker", "--run", "r1")
	if code != 0 || sweeps != 1 {
		t.Fatalf("code=%d sweeps=%d: %s", code, sweeps, text)
	}
	if reason, _ := loop.ExitReason(); reason != "owner-dead" {
		t.Fatalf("exit reason=%q want owner-dead", reason)
	}
}
