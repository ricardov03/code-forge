package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1092CLIEmptySelection(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newSelectFixture(t, map[string]string{"src/lonely.mjs": "export {};\n"}, map[string]string{"src/lonely.mjs": "export const x = 1;\n"}, []string{"src/lonely.mjs"})
	code, out := f.gates(t, "--changed", "--json")
	if code != 0 || f.calls(t) != nil {
		t.Fatalf("empty selection: exit=%d calls=%v out=%s", code, f.calls(t), out)
	}
	var result struct {
		Results []struct {
			Gate, Message string
			Skipped, OK   bool
		}
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Results) == 0 || result.Results[0].Gate != "test" || !result.Results[0].Skipped || !result.Results[0].OK || result.Results[0].Message != "no tests selected for test: skipped" {
		t.Fatalf("missing skipped pass: %s", out)
	}
	// Gate summaries, not only command output, must retain the explanation.
	code, out = f.gates(t, "--changed")
	if code != 0 || !strings.Contains(out, "no tests selected for test: skipped") || f.calls(t) != nil {
		t.Fatalf("skip line: exit=%d out=%s", code, out)
	}
	rows, err := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge", "ledger"), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, value := range rows {
		row := value.(map[string]any)
		if row["event"] != "gate.done" {
			continue
		}
		seen++
		summaries := row["results"].([]any)
		test := summaries[0].(map[string]any)
		if test["gate"] != "test" || test["message"] != "no tests selected for test: skipped" || test["skipped"] != true || test["ok"] != true {
			t.Fatalf("gate.done lost skip evidence: %v", row)
		}
	}
	if seen != 2 {
		t.Fatalf("gate.done count=%d, want two skipped runs", seen)
	}
}

func TestB1092NamedEmptySelection(t *testing.T) {
	p := gates.Plan{Commands: map[string]*gates.Command{"test": {Argv: []string{"/does-not-exist", "test", "./..."}}}}
	results, ok, err := gatesNamesRun(context.Background(), p, &gatesNamedSelection{}, t.TempDir(), "", 1000, gates.Scope{Kind: "changed"})
	if err != nil || !ok {
		t.Fatalf("empty names: ok=%v err=%v results=%v", ok, err, results)
	}
	seen := 0
	for _, value := range results {
		r := value.(ledger.Object)
		if r.Get("gate") == "test" {
			seen++
			if r.Get("skipped") != true || r.Get("ok") != true || r.Get("message") != "no tests selected for test: skipped" {
				t.Fatalf("named skip evidence: %v", r)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("test row count=%d", seen)
	}
}
