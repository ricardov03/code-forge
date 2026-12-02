package blockopen

import (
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

	for _, tc := range []string{"files", "lines", "test", "level", "path", "retry"} {
		t.Run(tc, func(t *testing.T) {
			f := newFitFixture(t)
			o := f.options(t, "# Tiny\n")
			o.Kind = "trivial"
			o.Level = "L0"
			o.Lines = int64(10)
			o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
			switch tc {
			case "files":
				o.Owned = []string{"a", "b", "c"}
			case "lines":
				o.Lines = int64(41)
			case "test":
				o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"test/file"}}}}
			case "level":
				o.Level = "L2"
			case "path":
				o.Owned = []string{"db/migrations/a.go"}
			case "retry":
				o.Attempt = 2
			}
			_, err := Open(o)
			if err == nil {
				t.Fatalf("unsafe trivial %s opened", tc)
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
			if _, err := Open(o); err == nil {
				t.Fatalf("%s signal ignored", signal)
			}
		})
	}
}
