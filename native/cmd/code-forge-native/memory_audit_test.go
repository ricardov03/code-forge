package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1060MemoryAudit(t *testing.T) {
	cfg := "version: 1\ncontext:\n  lessons: hand.md\nmemory:\n  enabled: true\n  budget_lines: 2\n  age_after_runs: 2\n"
	f := newContextFixture(t, map[string]any{"B1": map[string]any{"status": "open", "level": "L1", "owned_files": []any{"a.go"}}}, cfg)
	before, _ := os.Getwd()
	if err := os.Chdir(f.workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
	dir := filepath.Join(f.workspace, ".code-forge", "memory")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	hand := "Hand-written guidance\n"
	if err := os.WriteFile(filepath.Join(f.workspace, "hand.md"), []byte(hand), 0600); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for _, id := range []string{"used", "unused", "manual"} {
		l := map[string]any{"id": id, "text": "Guidance for " + id, "files": []string{id + ".go"}, "tags": []string{}, "source_event": "review", "created": "2026-12-02T00:00:00Z", "hits": 1, "generated": true}
		if id == "used" {
			l["files"] = []string{"a.go"}
		}
		if id == "manual" {
			l["handwritten"] = true
		}
		b, _ := json.Marshal(l)
		raw = append(raw, append(b, '\n')...)
	}
	store := filepath.Join(dir, "lessons.jsonl")
	if err := os.WriteFile(store, raw, 0600); err != nil {
		t.Fatal(err)
	}
	// The command must be available before the fixture exercises publication.
	code, out, errs := runCaptured(t, "memory", "audit", "--json")
	if code != 0 || errs != "" {
		t.Fatalf("audit unavailable: %d %s %s", code, out, errs)
	}
	for _, row := range []map[string]any{
		{"event": "gate.red", "block": "B1", "gate": "test"},
		{"event": "gate.done", "block": "B1", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true}}},
	} {
		if _, err := state.WriteSigned(f.home, "r-ctx", ledger.ObjectFromMap(row)); err != nil {
			t.Fatal(err)
		}
	}
	expectedPacks := []map[string]any{}
	for i, run := range []string{"r-ctx", "r-two", "r-three"} {
		record, err := state.ReadRun(f.home, "r-ctx")
		if err != nil {
			t.Fatal(err)
		}
		record.Set("run_id", run)
		owned := "a.go"
		if i == 1 {
			owned = "other.txt"
		}
		record.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "open"}, {Key: "level", Value: "L1"}, {Key: "owned_files", Value: []any{owned}}}}})
		if err := os.WriteFile(filepath.Join(f.home, ".code-forge", "runs", run+".key"), []byte(strings.Repeat("k", 32)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := state.SaveRun(f.home, record); err != nil {
			t.Fatal(err)
		}
		code, out, errs = runCaptured(t, "context", "pack", "--run", run, "--block", "B1", "--json")
		var pack map[string]any
		if code != 0 || errs != "" || json.Unmarshal([]byte(out), &pack) != nil {
			t.Fatalf("publish %s: %d %s %s", run, code, out, errs)
		}
		expectedPacks = append(expectedPacks, map[string]any{"run": run, "tokens": pack["tokens"]})
		if i == 0 {
			usage, _ := os.ReadFile(filepath.Join(dir, "packs.jsonl"))
			code, _, errs = runCaptured(t, "context", "pack", "--run", run, "--block", "B1", "--json")
			again, _ := os.ReadFile(filepath.Join(dir, "packs.jsonl"))
			if code != 0 || errs != "" || len(usage) == 0 || string(usage) != string(again) {
				t.Fatalf("pack replay changed usage: %d %s", code, errs)
			}
		}
	}
	// Publication automatically ages the generated unused lesson after two
	// distinct later runs. A used lesson and handwritten record survive.
	code, out, errs = runCaptured(t, "memory", "list", "--json")
	var lessons []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &lessons) != nil || len(lessons) != 2 || lessons[0]["id"] != "manual" || lessons[1]["id"] != "used" {
		t.Fatalf("aging: %d %s %s", code, out, errs)
	}
	sourceBefore, _ := os.ReadFile(store)
	code, out, errs = runCaptured(t, "memory", "audit", "--json")
	var report struct {
		Packs []struct {
			Run     string   `json:"run"`
			Tokens  int      `json:"tokens"`
			Lessons []string `json:"lessons"`
		} `json:"packs"`
		Lessons []struct {
			ID        string `json:"id"`
			Hits      int    `json:"hits"`
			Idle      int    `json:"idle_runs"`
			Protected bool   `json:"protected"`
		} `json:"lessons"`
	}
	if code != 0 || errs != "" || json.Unmarshal([]byte(out), &report) != nil || len(report.Packs) != 3 || len(report.Lessons) != 2 {
		t.Fatalf("audit report: %d %s %s", code, out, errs)
	}
	for i, p := range report.Packs {
		wantIDs := []string{"used"}
		if i == 1 {
			wantIDs = []string{}
		}
		if p.Run != expectedPacks[i]["run"] || p.Tokens != int(expectedPacks[i]["tokens"].(float64)) || !reflect.DeepEqual(p.Lessons, wantIDs) {
			t.Fatalf("pack %d: %+v want %+v lessons %v", i, p, expectedPacks[i], wantIDs)
		}
	}
	if report.Lessons[0].ID != "manual" || !report.Lessons[0].Protected || report.Lessons[1].ID != "used" || report.Lessons[1].Hits != 2 || report.Lessons[1].Idle != 0 {
		t.Fatalf("lesson usage: %+v", report.Lessons)
	}
	after, _ := os.ReadFile(store)
	if string(after) != string(sourceBefore) {
		t.Fatal("audit preview changed lessons")
	}
	code, _, errs = runCaptured(t, "memory", "audit", "--age", "--json")
	if code != 0 || errs != "" {
		t.Fatalf("age: %d %s", code, errs)
	}
	// Replaying the old run's confirmed gate must not resurrect its aged lesson.
	code, _, errs = runCaptured(t, "context", "pack", "--run", "r-ctx", "--block", "B1", "--json")
	if code != 0 || errs != "" {
		t.Fatalf("replay aged run: %d %s", code, errs)
	}
	code, out, errs = runCaptured(t, "memory", "list", "--json")
	if code != 0 || json.Unmarshal([]byte(out), &lessons) != nil || len(lessons) != 2 {
		t.Fatalf("aged lesson resurrected: %d %s %s", code, out, errs)
	}
	content, _ := os.ReadFile(filepath.Join(f.workspace, "hand.md"))
	if string(content) != hand {
		t.Fatal("aging changed handwritten context")
	}
}
