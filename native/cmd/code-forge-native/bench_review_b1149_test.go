package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	reviewbench "github.com/ricardov03/code-forge/native/bench/review"
)

func TestB1149BenchListsCurrentAndLegacyDrafts(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	write := func(dir, id, run string) {
		t.Helper()
		p := filepath.Join(root, dir)
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(reviewbench.Draft{Version: 1, Status: "draft", Run: run, File: id + ".go", Template: reviewbench.Case{ID: id}})
		if err := os.WriteFile(filepath.Join(p, id+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("bench/review/drafts", "legacy", "A")
	write("bench/review/drafts", "runless", "")
	write(".code-forge/bench/review/drafts/A", "current", "A")
	write(".code-forge/bench/review/drafts/B", "other", "B")
	// Listing triage candidates must work without config or reviewer sessions.
	code, out, errText := b1074Call(t, "review", "--drafts", "--run", "A", "--json")
	if code != 0 {
		t.Fatalf("draft reader exit=%d out=%s err=%s", code, out, errText)
	}
	var result struct {
		Drafts []reviewbench.Draft `json:"drafts"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Drafts) != 2 {
		t.Fatalf("current + legacy drafts=%+v", result.Drafts)
	}
	found := map[string]bool{}
	for _, d := range result.Drafts {
		if d.Run != "A" {
			t.Fatalf("foreign draft: %+v", d)
		}
		found[d.Template.ID] = true
	}
	if !found["legacy"] || !found["current"] {
		t.Fatalf("missing drafts: %v", found)
	}
	code, out, errText = b1074Call(t, "review", "--drafts", "--json")
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || len(result.Drafts) != 4 {
		t.Fatalf("all drafts, including runless legacy: code=%d out=%s err=%s", code, out, errText)
	}

}

func TestB1149BenchDraftReaderRejectsRedirectedState(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err = os.Symlink(t.TempDir(), filepath.Join(root, ".code-forge")); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := b1074Call(t, "review", "--drafts", "--json")
	if code != 1 || !strings.Contains(stderr, "not a real directory") {
		t.Fatalf("redirected reader exit=%d err=%s", code, stderr)
	}
}
