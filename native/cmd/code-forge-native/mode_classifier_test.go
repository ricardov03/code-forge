package main

import (
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1051ModeRiskAndResumability(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		value     any
		want      string
	}{
		{"contained fix", "", nil, "brief"},
		{"risk", "risk", float64(2), "plan"},
		{"reversible behavior", "risk", float64(1), "brief"},
		{"migration in brief", "task", "Migrate the ledger with a database migration", "plan"},
		{"security in brief", "task", "Fix authentication checks", "plan"},
		{"unknown risk", "risk", nil, "plan"},
		{"invalid risk", "risk", "low", "plan"},
		{"cannot resume from diff", "resumable_from_diff", false, "plan"},
		{"not understood", "understood", false, "plan"},
		{"not contained", "contained", false, "plan"},
		{"migration", "touchesMigration", true, "plan"},
		{"security path", "pathFloorHit", true, "plan"},
		{"human escalation", "previous_mode", "plan", "plan"},
		{"S1 escalation", "s1_mode", "plan", "plan"},
		{"failed S1", "classification_failed", true, "plan"},
		{"many files still contained", "filesChanged", float64(20), "brief"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := ledger.Object{{Key: "risk", Value: float64(0)}, {Key: "understood", Value: true}, {Key: "contained", Value: true}, {Key: "resumable_from_diff", Value: true}, {Key: "filesChanged", Value: float64(1)}, {Key: "linesAdded", Value: float64(10)}, {Key: "touchesMigration", Value: false}, {Key: "touchesPolicyOrMiddleware", Value: false}, {Key: "pathFloorHit", Value: false}, {Key: "keywordsFound", Value: []any{}}}
			if tc.key != "" {
				facts.Set(tc.key, tc.value)
			}
			call, why := b550JevRules(&b550JevCall{id: "mode"}, facts)
			got, _ := call.rules.(ledger.Object)
			if why != 0 || got.Get("mode") != tc.want || got.Get("reason") == nil {
				t.Fatalf("classification = %#v, %v; want %s with reason", call, why, tc.want)
			}
		})
	}
}

func TestB1051ModeS1AndFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"safe", `{"answers":{"risk":{"type":"score","score":0,"probabilities":{"0":1}},"understood":{"type":"noul","noul":1},"contained":{"type":"noul","noul":1},"resumable_from_diff":{"type":"noul","noul":1}}}`, "brief", 200},
		{"floor beats S1", `{"answers":{"risk":{"type":"score","score":0,"probabilities":{"0":1}},"understood":{"type":"noul","noul":1},"contained":{"type":"noul","noul":1},"resumable_from_diff":{"type":"noul","noul":1}}}`, "plan", 200},
		{"failure", `{}`, "plan", 401},
		{"missing answer", `{"answers":{}}`, "plan", 200},
		{"malformed risk type", `{"answers":{"risk":{"type":"noul","noul":1},"understood":{"type":"noul","noul":1},"contained":{"type":"noul","noul":1},"resumable_from_diff":{"type":"noul","noul":1}}}`, "plan", 200},
		{"uncertain", `{"answers":{"risk":{"type":"score","score":0,"probabilities":{"0":0.5,"2":0.5}},"understood":{"type":"noul","noul":1},"contained":{"type":"noul","noul":1},"resumable_from_diff":{"type":"noul","noul":1}}}`, "plan", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, fake := newB550Jev(t, "version: 1\n", tc.status, tc.body, false)
			state := `{"task":"Fix cart total: sum prices; TestCartTotal checks empty and populated carts."}`
			if tc.name == "floor beats S1" {
				state = `{"task":"Fix cart total", "previous_mode":"plan"}`
			}
			b460Write(t, "task.json", state)
			code, out, errs := b460Call(t, "jev", "ask", "mode", "--state", "task.json")
			if code != 0 || errs != "" || !strings.Contains(out, `"mode": "`+tc.want+`"`) {
				t.Fatalf("mode = %d %s %s", code, out, errs)
			}
			if len(fake.calls) != 1 || !strings.Contains(fake.calls[0], `resumable_from_diff`) || !strings.Contains(fake.calls[0], `risk`) {
				t.Fatalf("S1 request = %#v", fake.calls)
			}
		})
	}
}
