package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestC30BaselineReviewTelemetry(t *testing.T) {
	rows := []ledger.Object{
		{{Key: "event", Value: "dispatch"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}},
		{{Key: "event", Value: "review.plan"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.go"}, {Key: "risk", Value: 0.0}},
		{{Key: "event", Value: "review.round"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.go"}, {Key: "round", Value: 1.0}},
		{{Key: "event", Value: "review.repeat"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.go"}},
		{{Key: "event", Value: "review.round"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.go"}, {Key: "round", Value: 2.0}},
		{{Key: "event", Value: "block.close"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}},
		{{Key: "event", Value: "review.repeat"}, {Key: "run", Value: "r2"}, {Key: "block", Value: "B1"}},
		{{Key: "event", Value: "review.repeat"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "source", Value: "shadow"}},
	}
	built := rpBuild(rows)
	costs := built.sections.Get("cost_per_block").([]any)
	if len(costs) != 1 || costs[0].(ledger.Object).Get("reReviewCount") != 1.0 {
		t.Fatalf("per-task repeat count missing or leaks another run: %v", costs)
	}
	rounds, ok := built.sections.Get("roundsByRisk").(ledger.Object)
	if !ok {
		t.Fatalf("baseline roundsByRisk interface missing: %v", built.sections)
	}
	zero, _ := rounds.Get("0").(ledger.Object)
	if zero.Get("r1/B1/a.go") != 2.0 {
		t.Fatalf("risk-0 rounds must retain the low-risk capped round: %v", rounds)
	}
	raw, err := ledger.Stringify(built.sections, false)
	if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	byRisk, gaps := b1031ReportGaps([]b1031Measurement{{Task: "T01", Risk: 0, FixRounds: report["fix_rounds"], ReReviewCount: 1.0, Report: raw}})
	if len(gaps) != 0 || !reflect.DeepEqual(byRisk, map[string]any{"0": map[string]any{"T01": map[string]any{"r1/B1/a.go": 2.0}}}) {
		t.Fatalf("baseline lost report-provided rounds: %v %v", byRisk, gaps)
	}
	// Missing risk remains a documented gap, even when rounds were measured.
	unknown, _ := ledger.Stringify(ledger.Object{{Key: "fix_rounds", Value: report["fix_rounds"]}}, false)
	byRisk, gaps = b1031ReportGaps([]b1031Measurement{{Task: "T01", Risk: 0, FixRounds: report["fix_rounds"], ReReviewCount: 1.0, Report: unknown}})
	if byRisk["0"] != nil || len(gaps) == 0 {
		t.Fatalf("risk was inferred from task metadata: %v %v", byRisk, gaps)
	}
	// The original measurement keeps its honest nulls and gaps unchanged.
	savedRaw, err := os.ReadFile("testdata/b1031/solid-base-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var saved b1031Baseline
	if err := json.Unmarshal(savedRaw, &saved); err != nil {
		t.Fatal(err)
	}
	byRisk, gaps = b1031ReportGaps(saved.Tasks)
	if !reflect.DeepEqual(byRisk, saved.RoundsByRisk) || !reflect.DeepEqual(gaps, saved.Gaps) {
		t.Fatalf("original measurement gaps changed: %v %v", byRisk, gaps)
	}
	// A new dispatch without risk evidence cannot inherit the old risk.
	rows = append(rows,
		ledger.Object{{Key: "event", Value: "dispatch"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}},
		ledger.Object{{Key: "event", Value: "review.round"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.go"}, {Key: "round", Value: 3.0}},
	)
	rounds, _ = rpBuild(rows).sections.Get("roundsByRisk").(ledger.Object)
	zero, _ = rounds.Get("0").(ledger.Object)
	if zero.Get("r1/B1/a.go") != 2.0 {
		t.Fatalf("new dispatch inherited stale risk: %v", zero)
	}
}
