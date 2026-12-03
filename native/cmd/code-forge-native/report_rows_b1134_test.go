package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1134ReportObservedShapes(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	paths, err := filepath.Glob("testdata/b1134/test/observed-shapes-*.jsonl")
	if err != nil || len(paths) == 0 {
		t.Fatalf("fixture paths: %v %v", paths, err)
	}
	var body []byte
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body = append(body, data...)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 494 {
		t.Fatalf("inventory rows=%d", len(lines))
	}
	files := map[string]string{"t.2.jsonl": strings.Join(lines[:160], "\n") + "\n", "t.1.jsonl": strings.Join(lines[160:320], "\n") + "\n", "t.jsonl": strings.Join(lines[320:], "\n") + "\n"}
	files["t.jsonl"] += `{"event":"autopilot.found","run":"guard","fingerprint":"fixture-found","seen":2,"source":"coder","labels":["papercut"],"state":"queued","block":"B993"}
{"event":"session","run":"guard","block":"B993","usd_unknown":true,"duration_ms":120000}
{"event":"future.event","run":"guard","usd":900000}
`
	home := b456ReportHome(t, files)
	for _, args := range [][]string{{"--slug", "t", "--json"}, {"--slug", "t"}, {"--slug", "t", "--export", filepath.Join(home, "export")}} {
		code, out, errs := b456Report(t, args...)
		if code != 0 || errs != "WARN report: skipped 1 ledger row(s) (future.event=1)\n" {
			t.Fatalf("%v: %d %s %s", args, code, out, errs)
		}
		if len(args) == 3 {
			var report map[string]json.RawMessage
			if err := json.Unmarshal([]byte(out), &report); err != nil {
				t.Fatal(err)
			}
			b1134CheckReportSections(t, report["found"], report["waste"])
			var lanes []any
			_ = json.Unmarshal(report["lane_distribution"], &lanes)
			want := 0
			for _, line := range lines {
				var r map[string]any
				_ = json.Unmarshal([]byte(line), &r)
				if r["event"] == "dispatch" {
					want++
				}
			}
			if len(lanes) != want {
				t.Fatalf("rotated dispatches=%d want %d", len(lanes), want)
			}
		} else if len(args) == 2 {
			data := map[string]json.RawMessage{}
			for _, section := range []string{"found", "waste"} {
				_, text, ok := strings.Cut(out, "== "+section+" ==\n")
				if !ok {
					t.Fatalf("missing text section %s", section)
				}
				var raw json.RawMessage
				if err := json.NewDecoder(strings.NewReader(text)).Decode(&raw); err != nil {
					t.Fatalf("text %s: %v", section, err)
				}
				data[section] = raw
			}
			b1134CheckReportSections(t, data["found"], data["waste"])
		}

	}
	exported := map[string]json.RawMessage{}
	for _, section := range []string{"found", "waste"} {
		data, err := os.ReadFile(filepath.Join(home, "export", section+".json"))
		if err != nil {
			t.Fatal(err)
		}
		exported[section] = data
	}
	b1134CheckReportSections(t, exported["found"], exported["waste"])

}

func TestB1134ReportUnknownShapes(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	b456ReportHome(t, map[string]string{"t.1.jsonl": "{\"event\":\"z.future\"}\nnull\n", "t.jsonl": "{\"event\":\"a.future\"}\n{\"event\":\"z.future\"}\n[]\n{bad\n{\"event\":\"run.start\",\"run\":\"kept\"}\n"})
	code, out, errs := b456Report(t, "--slug", "t", "--json")
	want := "WARN report: skipped 6 ledger row(s) (a.future=1, array=1, malformed=1, null=1, z.future=2)\n"
	if code != 0 || errs != want || !json.Valid([]byte(out)) || !strings.Contains(out, "kept") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
}

func TestB1134ReportLegacyValueShapes(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	b456ReportHome(t, map[string]string{"t.jsonl": `{"event":"dispatch","run":"q","block":5,"ts":"2026-11-01T24:00:00Z"}
{"event":"session","run":"q","role":"constructor","usd":1}
{"event":"review.done","findings_by_severity":{"__proto__":1,"bad":"invalid"}}
{"event":"review.state","run":"q","state_body":"\ud800"}
{"event":"block.awaiting_human_check","run":"q"}
`})
	code, out, errs := b456Report(t, "--slug", "t", "--json")
	if code != 0 || errs != "" || !json.Valid([]byte(out)) || !strings.Contains(out, `"__proto__":1`) {
		t.Fatalf("legacy rows: %d %s %s", code, out, errs)
	}
}

func b1134CheckReportSections(t *testing.T, foundData, wasteData []byte) {
	t.Helper()
	var found, waste []map[string]any
	if err := json.Unmarshal(foundData, &found); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wasteData, &waste); err != nil {
		t.Fatal(err)
	}
	foundOK, wasteOK := false, false
	for _, r := range found {
		if r["fingerprint"] == "fixture-found" {
			foundOK = r["seen"] == float64(2) && r["state"] == "queued"
		}
	}
	for _, r := range waste {
		if r["run"] == "guard" && r["block"] == "B993" {
			wasteOK = r["kind"] == "usd_unknown" && r["minutesLost"] == float64(2)
		}
	}
	if !foundOK || !wasteOK {
		t.Fatalf("lost found/waste: %s %s", foundData, wasteData)
	}
}
