package main

import (
	"encoding/json"
	"testing"
)

func TestB837RulesListsChecksAndPromotionRules(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\n")
	writeHomeFile(t, repo, "docs/architecture.md", `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | stack | yes |
## Commands
- test: vendor/bin/pest
`)
	code, out, e := runCaptured(t, "architect", "rules", "--json")
	if code != 0 {
		t.Fatalf("rules %d %s %s", code, out, e)
	}
	var rules []struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Machine  bool   `json:"machine"`
		Check    string `json:"check_id"`
	}
	if err := json.Unmarshal([]byte(out), &rules); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"boost-mcp": true, "dto-architecture": true, "dates-review": false, "types-drift": true, "pint": true, "phpstan": true, "actions": false}
	if len(rules) != len(want) {
		t.Fatalf("rules %s", out)
	}
	for _, r := range rules {
		machine, ok := want[r.ID]
		if !ok || r.Machine != machine || r.Decision != "A1" {
			t.Fatalf("unexpected %+v", r)
		}
		if machine && r.Check != r.ID || !machine && r.Check != "" {
			t.Fatalf("check id %+v", r)
		}
		delete(want, r.ID)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}
