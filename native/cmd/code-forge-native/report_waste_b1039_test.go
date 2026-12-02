package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func b1039Waste(t *testing.T, rows string) []map[string]any {
	t.Helper()
	b456ReportHome(t, map[string]string{"t.jsonl": rows})
	code, out, errs := b456Report(t, "--slug", "t", "--json")
	var raw map[string]json.RawMessage
	if code != 0 || errs != "" || json.Unmarshal([]byte(out), &raw) != nil {
		t.Fatalf("report: %d %s %s", code, out, errs)
	}
	var waste []map[string]any
	if err := json.Unmarshal(raw["waste"], &waste); err != nil {
		t.Fatalf("missing waste section: %v", err)
	}
	return waste
}

func TestB1039WasteReviewRounds(t *testing.T) {
	rows := `{"event":"review.round","run":"r","block":"B1","file":"a.go","round":1}
{"event":"review.result","run":"r","block":"B1","file":"a.go","ticket":"one","duration_ms":60000}
{"event":"review.round","run":"r","block":"B1","file":"a.go","round":2}
{"event":"review.round","run":"r","block":"B1","file":"a.go","round":3}
{"event":"review.done","run":"r","block":"B1","file":"a.go","round":3}
{"event":"review.result","run":"r","block":"B1","file":"a.go","ticket":"three","duration_ms":120000}
{"event":"review.result","run":"r","block":"B1","file":"a.go","ticket":"three","duration_ms":120000}
{"event":"review.round","run":"r","block":"B2","file":"a.go","round":2}
{"event":"review.round","run":"else","block":"B1","file":"a.go","round":2}
{"event":"review.round","run":"r","block":"B1","file":"shadow.go","source":"shadow","round":4}
`
	got := b1039Waste(t, rows)
	if len(got) != 1 || got[0]["kind"] != "review_rounds" || got[0]["block"] != "B1" || got[0]["file"] != "a.go" || got[0]["rounds"] != float64(3) || got[0]["minutesLost"] != float64(2) || got[0]["usdLost"] != nil {
		t.Fatalf("waste = %#v", got)
	}
	_, text, _ := b456Report(t, "--slug", "t")
	if !strings.Contains(text, "== waste ==\n") || !strings.Contains(text, `"minutesLost": 2`) {
		t.Fatalf("text = %s", text)
	}
}

func TestB1039WasteUnknownUSD(t *testing.T) {
	got := b1039Waste(t, `{"event":"session","run":"r","block":"B2","role":"coder","model":"m","provider":"p","usd_unknown":true,"duration_ms":180000}
{"event":"session","run":"r","block":"B2","role":"coder","model":"m","provider":"p","usd_unknown":true,"duration_ms":60000}
{"event":"session","run":"r","block":"B3","usd_unknown":true}
{"event":"session","run":"r","block":"B4","usd_unknown":false,"usd":1}
`)
	if len(got) != 2 || got[0]["kind"] != "usd_unknown" || got[0]["count"] != float64(2) || got[0]["minutesLost"] != float64(4) || got[0]["usdLost"] != nil || got[1]["minutesLost"] != nil {
		t.Fatalf("unknown = %#v", got)
	}
	// Missing fix-message telemetry must not be inferred from many coder sessions.
	got = b1039Waste(t, `{"event":"session","run":"r","block":"B1","role":"coder","usd":1}
{"event":"session","run":"r","block":"B1","role":"coder","usd":1}
{"event":"session","run":"r","block":"B1","role":"coder","usd":1}
`)
	if len(got) != 0 {
		t.Fatalf("invented waste: %#v", got)
	}
}

func TestB1039WasteTimeoutRetry(t *testing.T) {
	got := b1039Waste(t, `{"event":"session","run":"r","block":"B1","file":"a.go","role":"reviewer","level":"L2","provider":"p","model":"m","status":"timeout","duration_ms":120000,"usd":0.5}
{"event":"session","run":"else","block":"B1","file":"a.go","role":"reviewer","level":"L2","provider":"p","model":"m","status":"ok"}
{"event":"session","run":"r","block":"B1","file":"a.go","role":"reviewer","level":"L2","provider":"p","model":"m","status":"ok"}
{"event":"session","run":"r","block":"B2","role":"coder","provider":"p","model":"m","status":"timeout","duration_ms":60000,"usd":0.2}
{"event":"session","run":"r","block":"B2","role":"coder","provider":"p","model":"fallback","status":"ok"}
{"event":"session","run":"r","block":"B3","role":"coder","provider":"p","model":"m","status":"timeout"}
{"event":"session","run":"r","block":"B3","role":"coder","provider":"other","model":"m","status":"ok"}
`)
	if len(got) != 1 || got[0]["kind"] != "same_model_timeout_retry" || got[0]["block"] != "B1" || got[0]["minutesLost"] != float64(2) || got[0]["usdLost"] != 0.5 {
		t.Fatalf("retry = %#v", got)
	}
}
