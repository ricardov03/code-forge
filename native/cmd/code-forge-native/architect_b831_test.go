package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB831ArchitectInterview(t *testing.T) {
	_, repo := smallProject(t, "")
	writeHomeFile(t, repo, "composer.json", `{"require":{"laravel/framework":"^12.0"}}`)
	answers := "product: web app\nfrontend: Inertia + Vue\nui:\n  library: PrimeVue\n  mode: styled\n  tokens: resources/css/tokens.css\ndomain:\n  money: true\n  multi_tenant: true\n  auth: true\n"
	writeHomeFile(t, repo, "answers.yml", answers)
	code, out, e := runCaptured(t, "architect", "--answers", "answers.yml", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%s err=%s", code, out, e)
	}
	path := filepath.Join(repo, "docs/architecture.md")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code, out, e = runCaptured(t, "architect", "check", "--json")
	var rows []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &rows) != nil {
		t.Fatalf("check %d %s %s", code, out, e)
	}
	found := map[string]map[string]any{}
	for _, r := range rows {
		found[r["decision"].(string)] = r
	}
	for key, want := range map[string]string{"backend": "Laravel ^12.0", "money": "brick/money", "test DB": "production engine", "static analysis": "PHPStan level 6; no baseline"} {
		r := found[key]
		if r == nil || !strings.Contains(r["choice"].(string), want) {
			t.Fatalf("%s: %v", key, r)
		}
	}
	for _, key := range []string{"money", "tenant", "auth", "migrations"} {
		if found[key] == nil || found[key]["do_not_revisit"] != true {
			t.Fatalf("not pinned: %s %v", key, found[key])
		}
	}
	code, _, _ = runCaptured(t, "architect", "--answers", "answers.yml")
	after, _ := os.ReadFile(path)
	if code != 1 || string(before) != string(after) {
		t.Fatal("existing architecture was overwritten")
	}
	writeHomeFile(t, repo, "update.yml", "ui:\n  library: OtherUI\n")
	code, out, e = runCaptured(t, "architect", "--answers", "update.yml", "--update", "--json")
	if code != 0 {
		t.Fatalf("update %d %s %s", code, out, e)
	}
	code, out, e = runCaptured(t, "architect", "check", "--json")
	var updated []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &updated) != nil || len(updated) != len(rows)+1 {
		t.Fatalf("rows %d -> %d: %s %s", len(rows), len(updated), out, e)
	}
	old := found["UI library"]["id"]
	superseded := false
	accepted := false
	for _, r := range updated {
		if r["id"] == old {
			superseded = r["status"] == "superseded" && r["superseded_by"] == updated[len(updated)-1]["id"]
		}
		if r["choice"] == "OtherUI" {
			accepted = r["status"] == "accepted"
		}
	}
	if !superseded || !accepted {
		t.Fatalf("update did not preserve history: %s", out)
	}
}

func TestB831ArchitectRequiresAnswers(t *testing.T) {
	_, repo := smallProject(t, "")
	code, _, e := runCaptured(t, "architect")
	if code != 2 || !strings.Contains(e, "usage: code-forge architect") {
		t.Fatalf("%d %s", code, e)
	}
	if _, err := os.Stat(filepath.Join(repo, "docs/architecture.md")); !os.IsNotExist(err) {
		t.Fatal("wrote without answers")
	}
	writeHomeFile(t, repo, "bad.yml", "domain:\n  money: perhaps\n")
	code, _, _ = runCaptured(t, "architect", "--answers", "bad.yml")
	if code != 2 {
		t.Fatalf("invalid answers: %d", code)
	}
	writeHomeFile(t, repo, "valid.yml", "{}\n")
	code, out, e := runCaptured(t, "architect", "--answers", "valid.yml")
	if code != 0 {
		t.Fatalf("valid non-TTY answers: %d %s %s", code, out, e)
	}
}
