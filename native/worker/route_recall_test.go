package worker

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"testing"
)

func TestB1072RecallWatchAndStats(t *testing.T) {
	rw := newRouteWatch()
	bug := ledger.Object{{Key: "file", Value: "a.go"}, {Key: "line_start", Value: 4.0}, {Key: "category", Value: "logic"}, {Key: "severity", Value: "warning"}}
	extra := ledger.Object{{Key: "block", Value: "B1"}, {Key: "file", Value: "a.go"}, {Key: "content_hash", Value: "abc"}}
	for _, tc := range []struct {
		role, model string
		findings    []any
	}{{"reviewer", "miss", []any{}}, {"reviewer", "catch", []any{bug}}, {"judge", "judge", []any{bug}}} {
		spawn := rw.spawn(nil, func(review.SpawnOpts) (ledger.Object, error) {
			return ledger.Object{{Key: "status", Value: "ok"}, {Key: "model", Value: tc.model}, {Key: "provider", Value: "p"}, {Key: "review", Value: ledger.Object{{Key: "findings", Value: tc.findings}}}}, nil
		})
		if _, err := spawn(review.SpawnOpts{Role: tc.role, Level: "L2", RowExtra: extra}); err != nil {
			t.Fatal(err)
		}
	}
	var rows []any
	for _, o := range rw.recallRows("t1") {
		o.Set("ts", "2026-11-11T09:00:00.000Z")
		if o.Get("block") != "B1" {
			t.Fatal("block attribution missing")
		}
		rows = append(rows, o.Map())
	}
	stats, err := modelStats(rows, 14, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if recallMetrics(stats["miss"]) == nil || recallMetrics(stats["miss"])["recall"] != 0 || recallMetrics(stats["miss"])["missed"] != 1 {
		t.Fatalf("miss: %+v", stats["miss"])
	}
	if recallMetrics(stats["catch"]) == nil || recallMetrics(stats["catch"])["recall"] != 1 {
		t.Fatalf("catch: %+v", stats["catch"])
	}
	if stats["judge"] != nil {
		t.Fatal("judge charged as reviewer")
	}
}

func TestB1072RevertLatestAndDedup(t *testing.T) {
	obs := func(ticket, model string) any {
		return map[string]any{"event": "review.recall", "run": "r", "block": "B1", "file": "a.go", "ticket": ticket, "model": model, "found": 1.0, "missed": 0.0, "ts": "2026-11-11T09:00:00.000Z"}
	}
	reverted := map[string]any{"event": "outcome", "outcome": "reverted", "block": "B1", "file": "a.go", "commit": "sha", "ts": "2026-11-11T10:00:00.000Z"}
	rows := []any{obs("old", "old"), obs("new", "new"), obs("new", "new"), reverted, reverted}
	stats, err := modelStats(rows, 14, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if recallMetrics(stats["new"]) == nil || recallMetrics(stats["new"])["reverted"] != 1 || recallMetrics(stats["new"])["recall"] != 0.5 {
		t.Fatalf("latest: %+v", stats["new"])
	}
	if recallMetrics(stats["old"]) == nil || recallMetrics(stats["old"])["reverted"] != 0 {
		t.Fatalf("old: %+v", stats["old"])
	}
}

func TestB1072RecallDoesNotChangeDefaultB1027Routing(t *testing.T) {
	cs := []candidate{{model: "fast", provider: "anthropic"}, {model: "slow", provider: "anthropic"}}
	stats := map[string]*modelStat{"fast": stat(10, f(1), 1, 0), "slow": stat(10, f(2), 1, 0)}
	applyRecallStats([]any{map[string]any{"event": "review.recall", "model": "fast", "ticket": "t", "missed": 10.0}}, stats)
	if recallMetrics(stats["fast"])["missed"] != 10 {
		t.Fatal("missing recall signal")
	}
	got, _ := pickReviewer(cs, stats, adaptiveOpts{enabled: true, minSessions: 10}, "ticket")
	if got.model != "fast" {
		t.Fatal(got)
	}
	TestB1027AdaptiveClosedBookCandidates(t)
}
