package review

import (
	"errors"
	"testing"

	"github.com/ricardov03/code-forge/native/jev"
	"github.com/ricardov03/code-forge/native/ledger"
)

func b1333Loop(t *testing.T, severity any, p float64, resolved bool) (ledger.Object, LoopDeps, *[]ledger.Object, *[]string) {
	t.Helper()
	state, deps, rows, packets := b1325Loop(t, [][]any{{b1325Answer("f1", resolved, "func F10() int { return 100 }")}})
	finding := asObject(state.Get("open").([]any)[0])
	finding.Set("severity", severity)
	deps.Jev = func(_, _ any) (jev.Result, error) {
		return jev.Result{OK: true, Answers: map[string]any{"resolved": map[string]any{"noul": p}}}, nil
	}
	return state, deps, rows, packets
}

func b1333CheckRow(t *testing.T, rows []ledger.Object, severity any, p, threshold float64, outcome string) {
	t.Helper()
	s1 := b1325Rows(rows, "review.s1_resolved")
	if len(s1) != 1 {
		t.Fatalf("review.s1_resolved rows = %d, want exactly 1; rows=%s", len(s1), mustJSON(t, rows))
	}
	want := ledger.Object{{Key: "file", Value: "a.go"}, {Key: "finding", Value: "f1"}, {Key: "severity", Value: severity},
		{Key: "p", Value: p}, {Key: "threshold", Value: threshold}, {Key: "round", Value: 2.0}, {Key: "outcome", Value: outcome}}
	for _, f := range want {
		present := false
		for _, field := range s1[0] {
			present = present || field.Key == f.Key
		}
		if !present {
			t.Errorf("review.s1_resolved is missing %s", f.Key)
		}
		if got := s1[0].Get(f.Key); got != f.Value {
			t.Errorf("review.s1_resolved.%s = %v, want %v", f.Key, got, f.Value)
		}
	}
	sawS1 := false
	for _, row := range rows {
		switch row.Get("event") {
		case "review.s1_resolved":
			sawS1 = true
		case "review.round", "review.approved":
			if !sawS1 {
				t.Fatalf("%v precedes review.s1_resolved", row.Get("event"))
			}
		}
	}
}

func TestB1333NitClosedBySystem1LeavesRow(t *testing.T) {
	for _, threshold := range []float64{0.9, 0.95} {
		t.Run(mustJSON(t, threshold), func(t *testing.T) {
			state, deps, rows, packets := b1333Loop(t, "nit", threshold, false)
			deps.Cfg["thresholds"] = map[string]any{"findings": map[string]any{"resolved": threshold}}
			ask, calls := deps.Jev, 0
			deps.Jev = func(state, questions any) (jev.Result, error) {
				calls++
				return ask(state, questions)
			}
			content, err := checkLoopBase(state, "recheck", deps)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := planRecheck(state, "recheck", deps, true, content)
			if err != nil {
				t.Fatal(err)
			}
			if calls != 0 || len(*rows) != 0 || len(*packets) != 0 || len(plan.pending) != 1 || plan.whole == nil {
				t.Fatalf("dry plan: S1 calls=%d rows=%d sessions=%d pending=%d packet=%v", calls, len(*rows), len(*packets), len(plan.pending), plan.whole != nil)
			}
			state = b1325Run(t, state, deps)
			if calls != 1 {
				t.Fatalf("S1 resolved calls = %d, want 1", calls)
			}
			b1333CheckRow(t, *rows, "nit", threshold, threshold, "closed")
			rounds := b1325Rows(*rows, "review.round")
			if len(*packets) != 0 || state.Get("status") != "complete" || len(state.Get("open").([]any)) != 0 || len(b1325Rows(*rows, "review.approved")) != 1 {
				t.Fatalf("nit: sessions=%d state=%s rows=%s", len(*packets), mustJSON(t, state), mustJSON(t, *rows))
			}
			if len(rounds) != 1 || rounds[0].Get("closed") != 1.0 || rounds[0].Get("tokens_in") != nil || rounds[0].Get("tokens_out") != nil {
				t.Fatalf("nit round = %s", mustJSON(t, rounds))
			}
		})
	}
	t.Run("below threshold", func(t *testing.T) {
		state, deps, rows, packets := b1333Loop(t, "nit", 0.899, false)
		state = b1325Run(t, state, deps)
		if len(b1325Rows(*rows, "review.s1_resolved")) != 0 || len(*packets) != 1 || len(state.Get("open").([]any)) != 1 || len(b1325Rows(*rows, "review.approved")) != 0 {
			t.Fatalf("below threshold: sessions=%d state=%s rows=%s", len(*packets), mustJSON(t, state), mustJSON(t, *rows))
		}
	})
}

func TestB1333CriticalNeedsReviewerAnswer(t *testing.T) {
	for _, severity := range []any{"critical", "warning", "unknown", nil} {
		t.Run(mustJSON(t, severity), func(t *testing.T) {
			state, deps, rows, packets := b1333Loop(t, severity, 0.99, false)
			state = b1325Run(t, state, deps)
			if len(*packets) != 1 {
				t.Fatalf("%v: recheck sessions = %d, want 1", severity, len(*packets))
			}
			b1333CheckRow(t, *rows, severity, 0.99, 0.9, "to_reviewer")
			open := state.Get("open").([]any)
			if state.Get("status") == "complete" || len(open) != 1 || asObject(open[0]).Get("id") != "f1" || len(b1325Rows(*rows, "review.approved")) != 0 {
				t.Fatalf("reviewer kept finding: state=%s rows=%s", mustJSON(t, state), mustJSON(t, *rows))
			}
			rounds := b1325Rows(*rows, "review.round")
			if len(rounds) != 1 || rounds[0].Get("closed") != 0.0 {
				t.Fatalf("open finding counted as closed: %s", mustJSON(t, rounds))
			}
		})
	}
}

func TestB1333CriticalClosedByReviewerApproves(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(mustJSON(t, mixed), func(t *testing.T) {
			state, deps, rows, packets := b1333Loop(t, "critical", 0.99, true)
			wantClosed := 1.0
			if mixed {
				nit := asObject(state.Get("open").([]any)[0]).Clone()
				nit.Set("id", "nit2")
				nit.Set("severity", "nit")
				state.Set("open", append(state.Get("open").([]any), nit))
				wantClosed++
			}
			state = b1325Run(t, state, deps)
			if len(*packets) != 1 {
				t.Fatalf("critical: recheck sessions = %d, want 1", len(*packets))
			}
			if !mixed {
				b1333CheckRow(t, *rows, "critical", 0.99, 0.9, "to_reviewer")
			} else if s1 := b1325Rows(*rows, "review.s1_resolved"); len(s1) != 2 || s1[0].Get("finding") != "f1" || s1[0].Get("outcome") != "to_reviewer" || s1[1].Get("finding") != "nit2" || s1[1].Get("outcome") != "closed" {
				t.Fatalf("mixed S1 rows = %s", mustJSON(t, s1))
			}
			rounds := b1325Rows(*rows, "review.round")
			if state.Get("status") != "complete" || len(state.Get("open").([]any)) != 0 || len(b1325Rows(*rows, "review.approved")) != 1 || len(rounds) != 1 || rounds[0].Get("closed") != wantClosed || rounds[0].Get("tokens_out") != 500.0 {
				t.Fatalf("reviewer closed critical: state=%s rows=%s", mustJSON(t, state), mustJSON(t, *rows))
			}
		})
	}
}

func TestB1333RowWriteFailureDoesNotApprove(t *testing.T) {
	t.Run("session error after S1 row", func(t *testing.T) {
		state, deps, rows, packets := b1333Loop(t, "critical", 0.99, true)
		spawn, calls := deps.Session.Spawn, 0
		deps.Session.Spawn = func(opts SpawnOpts) (ledger.Object, error) {
			calls++
			if calls == 1 {
				return nil, errors.New("session failed")
			}
			return spawn(opts)
		}
		var err error
		state, err = RunRound(state, deps, "recheck")
		if err != nil || asObject(state.Get("next")).Get("action") != "retry" || num(state, "round") != 1 || len(state.Get("open").([]any)) != 1 || len(b1325Rows(*rows, "review.approved")) != 0 {
			t.Fatalf("session error did not retry: err=%v state=%s", err, mustJSON(t, state))
		}
		state = b1325Run(t, state, deps)
		b1333CheckRow(t, *rows, "critical", 0.99, 0.9, "to_reviewer")
		if calls != 2 || len(*packets) != 1 || state.Get("status") != "complete" || state.Get("s1_resolved_written") != nil {
			t.Fatalf("session retry: calls=%d state=%s", calls, mustJSON(t, state))
		}
	})
	for _, failEvent := range []string{"review.s1_resolved", "review.round"} {
		t.Run("retry after "+failEvent, func(t *testing.T) {
			state, deps, rows, packets := b1333Loop(t, "nit", 0.99, true)
			nit := asObject(state.Get("open").([]any)[0]).Clone()
			nit.Set("id", "nit2")
			state.Set("open", append(state.Get("open").([]any), nit))
			write, failed := deps.WriteRow, false
			deps.WriteRow = func(row ledger.Object) error {
				if !failed && row.Get("event") == failEvent && (failEvent != "review.s1_resolved" || row.Get("finding") == "nit2") {
					failed = true
					return errors.New("transient write failure")
				}
				return write(row)
			}
			state = b1325Run(t, state, deps)
			if !failed || asObject(state.Get("next")).Get("reason") != "ledger_write_failed" || num(state, "round") != 1 || len(state.Get("open").([]any)) != 2 || len(b1325Rows(*rows, "review.approved")) != 0 {
				t.Fatalf("partial write approved: state=%s rows=%s", mustJSON(t, state), mustJSON(t, *rows))
			}
			var err error
			state, err = ledger.DecodeObject([]byte(mustJSON(t, state)))
			if err != nil {
				t.Fatal(err)
			}
			state = b1325Run(t, state, deps)
			s1 := b1325Rows(*rows, "review.s1_resolved")
			if len(s1) != 2 || s1[0].Get("finding") != "f1" || s1[1].Get("finding") != "nit2" || s1[0].Get("round") != 2.0 || s1[1].Get("round") != 2.0 {
				t.Fatalf("retried S1 rows = %s, want exactly one per finding", mustJSON(t, s1))
			}
			if state.Get("status") != "complete" || num(state, "round") != 2 || len(state.Get("open").([]any)) != 0 || len(*packets) != 0 || len(b1325Rows(*rows, "review.approved")) != 1 {
				t.Fatalf("retry did not complete: state=%s rows=%s", mustJSON(t, state), mustJSON(t, *rows))
			}
		})
	}
	for _, severity := range []string{"nit", "critical"} {
		t.Run(severity, func(t *testing.T) {
			state, deps, rows, packets := b1333Loop(t, severity, 0.99, true)
			write := deps.WriteRow
			attempts := 0
			deps.WriteRow = func(row ledger.Object) error {
				if row.Get("event") == "review.s1_resolved" {
					attempts++
					return errors.New("ledger unavailable")
				}
				return write(row)
			}
			state = b1325Run(t, state, deps)
			next := asObject(state.Get("next"))
			if attempts != 1 || state.Get("status") == "complete" || next.Get("action") != "retry" || next.Get("reason") != "ledger_write_failed" || num(state, "round") != 1 || len(state.Get("open").([]any)) != 1 {
				t.Fatalf("failed S1 row: attempts=%d state=%s", attempts, mustJSON(t, state))
			}
			if len(*packets) != 0 || len(b1325Rows(*rows, "review.approved")) != 0 || len(b1325Rows(*rows, "review.round")) != 0 {
				t.Fatalf("failed S1 row advanced round: sessions=%d rows=%s", len(*packets), mustJSON(t, *rows))
			}
		})
	}
}
