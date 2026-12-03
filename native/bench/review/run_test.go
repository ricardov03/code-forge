package reviewbench

import (
	"errors"
	"strings"
	"testing"
)

func TestB1074PrecisionRecallAndCost(t *testing.T) {
	cases := []Case{{ID: "bug", Expected: []Finding{{File: "a.go", LineStart: 2, LineEnd: 3}}}, {ID: "clean", Expected: []Finding{}}}
	routes := []Route{{Model: "finds"}, {Model: "quiet"}, {Model: "offline"}}
	got := Run(cases, routes, func(r Route, c Case) (Response, error) {
		usd := 0.25
		res := Response{Available: true, USD: &usd, Seconds: 2}
		if c.ID == "clean" {
			res.Seconds = 4
		}
		switch r.Model {
		case "finds":
			res.Findings = []Reported{{File: "a.go", LineStart: 2, LineEnd: 2}}
		case "offline":
			return Response{Reason: "schema"}, errors.New("bad schema")
		}
		return res, nil
	})
	if len(got) != 3 {
		t.Fatalf("routes=%d", len(got))
	}
	m := got[0]
	if m.Precision == nil || *m.Precision != 0.5 || m.Recall == nil || *m.Recall != 1 || m.F1 == nil || *m.F1 != 2.0/3 || m.USD == nil || *m.USD != 0.5 || m.MedianS == nil || *m.MedianS != 3 {
		t.Fatalf("metrics=%+v", m)
	}
	if got[1].Precision != nil || got[1].Recall == nil || *got[1].Recall != 0 || got[1].F1 == nil || *got[1].F1 != 0 {
		t.Fatalf("quiet=%+v", got[1])
	}
	if got[2].Unavailable != 2 || got[2].FN != 1 || got[2].USD != nil || got[2].MedianS != nil {
		t.Fatalf("offline=%+v", got[2])
	}
}
func TestB1074DuplicatePredictionsAndHiddenAnswers(t *testing.T) {
	c := Case{ID: "bug", Context: "contract", After: "source", Diff: "patch", Expected: []Finding{{ID: "hidden-answer", File: "a.go", LineStart: 2, LineEnd: 2, Description: "secret ground truth"}}}
	packet := Packet(c)
	if packet == "" || !strings.Contains(packet, "source") || strings.Contains(packet, "secret ground truth") || strings.Contains(packet, "hidden-answer") {
		t.Fatal("invalid or leaking packet")
	}
	got := Run([]Case{c}, []Route{{Model: "duplicate"}}, func(Route, Case) (Response, error) {
		return Response{Available: true, Findings: []Reported{{File: "a.go", LineStart: 2, LineEnd: 2}, {File: "a.go", LineStart: 2, LineEnd: 2}}}, nil
	})
	if len(got) != 1 || got[0].TP != 1 || got[0].FP != 1 || got[0].FN != 0 {
		t.Fatalf("duplicate scoring: %+v", got)
	}
}
func TestB1074ConfiguredRoutes(t *testing.T) {
	cfg := map[string]any{"provider": "anthropic", "levels": map[string]any{"L2": map[string]any{"model": "a", "fallback": []any{map[string]any{"provider": "xai", "model": "b"}}}}, "review": map[string]any{"routes": []any{map[string]any{"model": "c", "second": map[string]any{"provider": "xai", "model": "d"}}}, "on_unavailable": []any{map[string]any{"provider": "anthropic", "model": "e"}}}}
	routes := Routes(cfg)
	if len(routes) != 5 {
		t.Fatalf("routes=%+v", routes)
	}
	filtered, err := Models(routes, "b,c")
	if err != nil || len(filtered) != 2 {
		t.Fatalf("filtered %v %v", filtered, err)
	}
	if _, err = Models(routes, "missing"); err == nil {
		t.Fatal("unknown model filter accepted")
	}
}

func TestB1074OverlappingFindingsOrderIndependent(t *testing.T) {
	c := Case{Expected: []Finding{{File: "a.go", LineStart: 10, LineEnd: 12}, {File: "a.go", LineStart: 13, LineEnd: 20}}}
	for _, pred := range [][]Reported{{{File: "a.go", LineStart: 10, LineEnd: 20}, {File: "a.go", LineStart: 11, LineEnd: 11}}, {{File: "a.go", LineStart: 11, LineEnd: 11}, {File: "a.go", LineStart: 10, LineEnd: 20}}} {
		got := Run([]Case{c}, []Route{{Model: "ranges"}}, func(Route, Case) (Response, error) { return Response{Available: true, Findings: pred}, nil })
		if len(got) != 1 || got[0].TP != 2 || got[0].FP != 0 || got[0].FN != 0 {
			t.Fatalf("order-sensitive scoring: %+v", got)
		}
	}
}
