package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestB830ArchitectCheck(t *testing.T) {
	_, repo := smallProject(t, "")
	text := "# Architecture\n## Stack\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n"
	for i := 1; i <= 5; i++ {
		text += fmt.Sprintf("| A%d | decision %d | choice %d | 2026-12-02 | accepted | needed | no |\n", i, i, i)
	}
	text += "## Commands\n- test: go test\n"
	writeHomeFile(t, repo, "docs/architecture.md", text)
	code, out, errText := runCaptured(t, "architect", "check", "--json")
	var rows []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 5 {
		t.Fatalf("code=%d out=%s err=%s", code, out, errText)
	}
	for i, row := range rows {
		if row["id"] != fmt.Sprintf("A%d", i+1) || row["choice"] != fmt.Sprintf("choice %d", i+1) || row["status"] != "accepted" || row["do_not_revisit"] != true {
			t.Fatalf("row=%v", row)
		}
	}
	for _, tc := range []struct{ name, text, want string }{
		{"duplicate", strings.Replace(text, "A2", "A1", 1), "line 6"},
		{"status", strings.Replace(text, "accepted", "pending", 1), "line 5"},
		{"superseded", strings.Replace(text, "accepted", "superseded", 1), "line 5"},
		{"unknown target", strings.Replace(text, "accepted", "superseded by A99", 1), "line 5"},
		{"limit", strings.Repeat("\n", 81), "80-line limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeHomeFile(t, repo, "bad.md", tc.text)
			code, _, e := runCaptured(t, "architect", "check", "--file", "bad.md")
			if code != 1 || !strings.Contains(e, tc.want) {
				t.Fatalf("code=%d err=%s", code, e)
			}
		})
	}
	code, _, errText = runCaptured(t, "architect", "check", "--file", "missing.md")
	if code != 1 || !strings.Contains(errText, "code-forge architect") {
		t.Fatalf("code=%d err=%s", code, errText)
	}
}

func TestB830ArchitectHelp(t *testing.T) {
	smallProject(t, "")
	code, out, e := runCaptured(t, "help", "--json")
	var rows []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &rows) != nil {
		t.Fatalf("%d %s %s", code, out, e)
	}
	for _, r := range rows {
		if r["name"] == "architect" && r["owner"] == false {
			return
		}
	}
	t.Fatal("architect missing or owner-only")
}
