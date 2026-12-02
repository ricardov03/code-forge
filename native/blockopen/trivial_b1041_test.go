package blockopen

import (
	"errors"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"testing"
)

func TestB1041TrivialOpen(t *testing.T) {
	f := newFitFixture(t)
	o := f.options(t, "# Tiny change\n")
	o.Kind = "trivial"
	o.Level = "L0"
	o.Owned = []string{"app/Screen.kt", "app/ScreenTest.kt"}
	o.Lines = int64(40)
	o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny behaviour"}, {Key: "tests", Value: []any{"TestTiny"}}}}
	got, err := Open(o)
	if err != nil {
		t.Fatalf("eligible trivial open: %v", err)
	}
	if got.Block.Get("kind") != "trivial" || got.Block.Get("level") != "L0" {
		t.Fatalf("dispatch: %v", got.Block)
	}

	for _, tc := range []string{"files", "lines", "test", "level", "path", "retry", "empty"} {
		t.Run(tc, func(t *testing.T) {
			f := newFitFixture(t)
			o := f.options(t, "# Tiny\n")
			o.Kind = "trivial"
			o.Level = "L0"
			o.Lines = int64(10)
			o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
			why := ""
			code := "trivial-limits"
			switch tc {
			case "files":
				why = "trivial owns at most two exact files"
				o.Owned = []string{"a", "b", "c"}
			case "lines":
				why = "trivial requires a forecast of 1..40 changed lines"
				o.Lines = int64(41)
			case "test":
				why = "trivial requires a named test"
				o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"test/file"}}}}
			case "level":
				why = "trivial requires a fresh L0 attempt"
				o.Level = "L2"
			case "path":
				why = "trivial requires risk zero and no path floor"
				o.Owned = []string{"db/migrations/a.go"}
			case "retry":
				why = "trivial requires a fresh L0 attempt"
				o.Attempt = 2
			case "empty":
				o.Owned = []string{""}
				code, why = "bad-owned", "owned files: invalid path \"\": must be a non-empty string"
			}
			_, err := Open(o)
			if code == "trivial-limits" {
				why += "; use --kind code at the next attempt after a trivial dispatch"
			}
			var refused *state.Error
			if !errors.As(err, &refused) || refused.Code != code || refused.Message != why {
				t.Fatalf("unsafe trivial %s: %v; want %s: %s", tc, err, code, why)
			}
		})
	}
}

func TestB1041TrivialGuards(t *testing.T) {
	f := newFitFixture(t)
	o := f.options(t, "# Tiny\n")
	o.Kind = "trivial"
	o.Level = "L0"
	o.Lines = int64(10)
	o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
	if _, err := Open(o); err != nil {
		t.Fatalf("eligible open: %v", err)
	}
	for _, signal := range []string{"high", "risk"} {
		t.Run(signal, func(t *testing.T) {
			f := newFitFixture(t)
			o := f.options(t, "# Tiny\n")
			o.Kind = "trivial"
			o.Level = "L0"
			o.Lines = int64(10)
			o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
			if signal == "high" {
				r, err := state.ReadRun(f.home, f.run)
				if err != nil {
					t.Fatal(err)
				}
				cfg, err := ledger.DecodeObject([]byte(`{"hash":"h","snapshots":{"h":{"proof":{"tiers":{"high":{"paths":["app/**"]}}}}}}`))
				if err != nil {
					t.Fatal(err)
				}
				r.Set("config", cfg)
				if err := state.SaveRun(f.home, r); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := state.WriteSigned(f.home, f.run, ledger.Object{{Key: "event", Value: "decision"}, {Key: "block", Value: "B1"}, {Key: "question", Value: "risk"}, {Key: "answer", Value: 1.0}}); err != nil {
					t.Fatal(err)
				}
			}
			why := "trivial requires risk zero and no path floor"
			if signal == "risk" {
				why = "S1 risk is not zero"
			}
			why += "; use --kind code at the next attempt after a trivial dispatch"
			_, err := Open(o)
			var refused *state.Error
			if !errors.As(err, &refused) || refused.Code != "trivial-limits" || refused.Message != why {
				t.Fatalf("%s signal: %v; want trivial-limits: %s", signal, err, why)
			}
		})
	}
}

func TestB1041TrivialEscalation(t *testing.T) {
	f := newFitFixture(t)
	o := f.options(t, "# Tiny\n")
	o.Kind, o.Level, o.Lines = "trivial", "L0", int64(10)
	o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
	if _, err := Open(o); err != nil {
		t.Fatalf("trivial open: %v", err)
	}
	record, err := state.ReadRun(f.home, f.run)
	if err != nil {
		t.Fatal(err)
	}
	entry := object(object(record.Get("blocks")).Get(o.ID))
	entry.Set("status", "stopped")
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind, level string
		attempt     int64
	}{{"code", "L0", 2}, {"code", "L1", 1}, {"code", "L1", 3}, {"light", "L1", 2}} {
		o.Kind, o.Level, o.Attempt = tc.kind, tc.level, tc.attempt
		_, err := Open(o)
		var refused *state.Error
		if !errors.As(err, &refused) || refused.Code != "trivial-escalation" || refused.Message != "a trivial attempt can only reopen as code at attempt n+1 with level L1 or higher" {
			t.Fatalf("reopen %+v: %v", tc, err)
		}
	}
	o.Kind, o.Level, o.Attempt = "code", "L1", 2
	got, err := Open(o)
	if err != nil {
		t.Fatalf("escalated reopen: %v", err)
	}
	if got.Block.Get("kind") != "code" || got.Block.Get("level") != "L1" || got.Block.Get("attempt") != int64(2) {
		t.Fatalf("escalated block: %v", got.Block)
	}
}
