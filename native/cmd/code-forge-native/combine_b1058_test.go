package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1058FoundFixBlockMemory(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newContextFixture(t, nil, "version: 1\nmemory:\n  enabled: true\n")
	before, _ := os.Getwd()
	if err := os.Chdir(f.workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
	if err := state.UpdateRun(f.home, "r-ctx", func(r *ledger.Object) error { r.Set("status", "active"); return nil }); err != nil {
		t.Fatal(err)
	}
	input := apfInput{source: "coder", title: "repeat help gap", evidence: "help.go:12", fix: "Document exact usage", labels: []string{"papercut"}, severity: apfSevBreaking, from: "B99"}
	var block string
	for i := 0; i < 2; i++ {
		results, err := apfRecord(f.home, "r-ctx", []apfInput{input}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		block, _ = results[0].entry.Get("block").(string)
	}
	if block == "" {
		t.Fatal("no fix block")
	}
	capture := func(want string) {
		t.Helper()
		code, out, e := runCaptured(t, "memory", "capture", "--run", "r-ctx", "--json")
		if code != 0 || !strings.Contains(out, `"captured":`+want) {
			t.Fatalf("%d %s %s", code, out, e)
		}
	}
	capture("0")
	// Closing the reporting block does not confirm the fix.
	if _, err := state.WriteSigned(f.home, "r-ctx", ledger.Object{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B99"}}); err != nil {
		t.Fatal(err)
	}
	capture("0")
	if _, err := state.WriteSigned(f.home, "r-ctx", ledger.Object{{Key: "event", Value: "block.close"}, {Key: "block", Value: block}}); err != nil {
		t.Fatal(err)
	}
	capture("1")
	raw, err := os.ReadFile(filepath.Join(f.workspace, ".code-forge/memory/lessons.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var lesson map[string]any
	if json.Unmarshal(raw, &lesson) != nil || lesson["hits"] != float64(2) || lesson["text"] != "Document exact usage" {
		t.Fatalf("lesson %s", raw)
	}
	provenance, _ := lesson["provenance"].([]any)
	if len(provenance) != 1 {
		t.Fatalf("missing provenance %s", raw)
	}
	p := provenance[0].(map[string]any)
	if p["run"] != "r-ctx" || p["block"] != block || p["fingerprint"] == "" {
		t.Fatalf("provenance %s", raw)
	}
	capture("0")
	after, _ := os.ReadFile(filepath.Join(f.workspace, ".code-forge/memory/lessons.jsonl"))
	if string(after) != string(raw) {
		t.Fatal("replay changed memory")
	}
}
