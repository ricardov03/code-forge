package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestB1038ReportFound(t *testing.T) {
	const rows = `{"event":"autopilot.found","run":"r2","fingerprint":"z","source":"review","labels":["papercut","flaky"],"seen":1,"state":"queued","block":"B2","title":"slow review"}
{"event":"autopilot.found","run":"r1","fingerprint":"a","source":"coder","labels":[],"seen":1,"state":"backlog","block":null}
{"event":"autopilot.found","run":"r2","fingerprint":"z","source":"review","labels":["papercut","flaky"],"seen":2,"state":"queued","block":"B2","duplicate":true}
{"event":"block.close","run":"other","block":"B2"}
{"event":"block.close","run":"r2","block":"B2"}
{"event":"autopilot.found","run":"r2","fingerprint":"a","source":"gate","labels":[],"seen":1,"state":"queued","block":"B3"}
{"event":"block.close","run":"r2","block":"B3"}
{"event":"dispatch","run":"r2","block":"B3"}
{"event":"autopilot.found","run":"r3","fingerprint":"a","source":"review","labels":[],"seen":1,"state":"waits_for_owner"}
{"event":"autopilot.found","run":"shadow","fingerprint":"s","source":"shadow","seen":1}
`
	home := b456ReportHome(t, map[string]string{"t.jsonl": rows})
	code, out, errs := b456Report(t, "--slug", "t", "--json")
	// Decode only this section: the other report sections have different shapes.
	var raw map[string]json.RawMessage
	if code != 0 || errs != "" || json.Unmarshal([]byte(out), &raw) != nil {
		t.Fatalf("report: %d %s %s", code, out, errs)
	}
	var found []map[string]any
	if err := json.Unmarshal(raw["found"], &found); err != nil {
		t.Fatalf("found section missing: %v", err)
	}
	if len(found) != 4 {
		t.Fatalf("found = %#v", found)
	}
	for i, want := range []struct {
		run, fp, state string
		seen           float64
	}{{"r1", "a", "open", 1}, {"r2", "a", "queued", 1}, {"r2", "z", "fixed", 2}, {"r3", "a", "open", 1}} {
		r := found[i]
		if r["run"] != want.run || r["fingerprint"] != want.fp || r["state"] != want.state || r["seen"] != want.seen {
			t.Fatalf("row %d: %#v", i, r)
		}
	}
	if found[2]["source"] != "review" || !reflect.DeepEqual(found[2]["labels"], []any{"flaky", "papercut"}) {
		t.Fatalf("source/labels lost: %#v", found[2])
	}
	_, text, _ := b456Report(t, "--slug", "t")
	if !strings.Contains(text, "== found ==\n") || !strings.Contains(text, `"state": "fixed"`) {
		t.Fatalf("text missing found: %s", text)
	}
	dir := filepath.Join(home, "export")
	if code, _, errs := b456Report(t, "--slug", "t", "--export", dir); code != 0 {
		t.Fatalf("export: %s", errs)
	}
	data, err := os.ReadFile(filepath.Join(dir, "found.json"))
	if err != nil || !json.Valid(data) {
		t.Fatalf("found export: %s %v", data, err)
	}
}
