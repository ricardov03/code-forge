package review

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"testing"
)

func TestB1045LowRiskCap(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "old\n", "payments/a.go": "old\n"}, After: map[string]string{"a.go": "new\n", "payments/a.go": "new\n"}})
	for _, tc := range []struct {
		name, file, kind string
		cap              int
		cfg              map[string]any
	}{
		{"light", "a.go", "light", 2, nil},
		{"trivial", "a.go", "trivial", 2, nil},
		{"minimum", "a.go", "light", 1, map[string]any{"review": map[string]any{"max_rounds_low_risk": 1.0}}},
		{"security", "payments/a.go", "light", 4, nil},
		{"ordinary", "a.go", "code", 4, nil},
		{"high-tier", "a.go", "light", 4, map[string]any{"proof": map[string]any{"tiers": map[string]any{"high": map[string]any{"paths": []any{"a.go"}}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := NewFileState(tc.file, "L0", false)
			deps := LoopDeps{RepoRoot: repo, Cfg: tc.cfg, Input: Input{RepoRoot: repo, File: tc.file, Kind: tc.kind, Cfg: tc.cfg}, Review: func() (ledger.Object, error) {
				return ledger.Object{{Key: "status", Value: "reviewed"}, {Key: "findings", Value: []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "severity", Value: "warning"}, {Key: "claim", Value: "bug"}, {Key: "evidence", Value: "line 1"}}}}}, nil
			}}
			if tc.cap > 2 {
				probe := NewFileState(tc.file, "L0", false)
				for n := 1; n <= 2; n++ {
					var err error
					probe, err = RunRound(probe, deps, "full")
					if err != nil {
						t.Fatal(err)
					}
					if asObject(probe.Get("next")).Get("action") == "patch" {
						t.Fatalf("protected path used low cap at round %d: %s", n, js(t, probe))
					}
				}
			}
			// Seed immediately before the cap so this exercises both the cap and
			// the low-risk bypass of warning/stall escalation at the first round.
			if tc.cap > 2 {
				state.Set("round", float64(tc.cap-1))
			}
			for n := num(state, "round") + 1; n <= tc.cap; n++ {
				var err error
				state, err = RunRound(state, deps, "full")
				if err != nil {
					t.Fatal(err)
				}
				next := asObject(state.Get("next"))
				if n == tc.cap {
					if next.Get("action") != "patch" || next.Get("level") != "L3" {
						t.Fatalf("at cap %d: %s", n, js(t, state))
					}
				} else if next.Get("action") != "fix" || state.Get("level") != "L0" {
					t.Fatalf("low-risk climbed before cap: %s", js(t, state))
				}
			}
			state.Set("l3_rung_used", true)
			state, err := RunRound(state, deps, "full")
			if err != nil {
				t.Fatal(err)
			}
			if asObject(state.Get("next")).Get("action") != "stop" {
				t.Fatalf("second patch allowed: %s", js(t, state))
			}
		})
	}
}

func TestB1045ProtectedPaths(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "old\n", "auth/access.go": "old\n"}, After: map[string]string{"a.go": "new\n"}})
	for _, tc := range []struct {
		name  string
		peers []string
		patch bool
	}{
		{"safe-owned-set", []string{"a.go"}, true},
		{"protected-owned-peer", []string{"a.go", "auth/access.go"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := NewFileState("a.go", "L0", false)
			state.Set("round", 1.0)
			out, err := RunRound(state, LoopDeps{RepoRoot: repo, Input: Input{RepoRoot: repo, File: "a.go", Kind: "light", OwnedFiles: tc.peers}, Review: func() (ledger.Object, error) {
				return ledger.Object{{Key: "status", Value: "reviewed"}, {Key: "findings", Value: []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "severity", Value: "warning"}, {Key: "claim", Value: "bug"}}}}}, nil
			}}, "full")
			if err != nil {
				t.Fatal(err)
			}
			if got := asObject(out.Get("next")).Get("action"); (got == "patch") != tc.patch {
				t.Fatalf("next=%v patch=%v", got, tc.patch)
			}
		})
	}
}
