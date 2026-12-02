package main

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"strings"
	"testing"
)

func TestB1037FoundForms(t *testing.T) {
	for _, tc := range []struct {
		line, source string
		labels       int
		fix          string
	}{
		{"FOUND old title :: file.go:12", "coder", 0, ""},
		{"FOUND review [docs] old title :: file.go:12", "review", 1, ""},
		{"- `FOUND [review] [papercut] old title :: file.go:12 :: clarify help`", "review", 1, "clarify help"},
		{"FOUND [papercut] old title :: file.go:12 :: clarify help", "coder", 1, "clarify help"},
		{"FOUND speed [papercut,docs] old title :: file.go:12 :: clarify help", "speed", 2, "clarify help"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			f := b800Fixture(t, nil)
			code, out, errs := autopilotCall(t, "found", "--run", "r-test", "--report", b800Report(t, tc.line), "--json")
			if code != 0 || errs != "" {
				t.Fatalf("found: %d %s %s", code, out, errs)
			}
			got := b800Found(t, f)
			if len(got) != 1 {
				t.Fatalf("found = %v", got)
			}
			e := got[0]
			if e["title"] != "old title" || e["source"] != tc.source || e["evidence"] != "file.go:12" || len(e["labels"].([]any)) != tc.labels {
				t.Fatalf("entry = %v", e)
			}
			if tc.fix != "" && (e["fix"] != tc.fix || !strings.Contains(out, `"fix":"`+tc.fix+`"`)) {
				t.Fatalf("fix missing: %v, %s", e, out)
			}
		})
	}
}

func TestB1037FixDedupAndLessonProposal(t *testing.T) {
	f := b800Fixture(t, nil)
	lines := []string{"FOUND review old title :: file.go:12", "FOUND [review] [papercut] old title :: file.go:12 :: clarify help", "FOUND review [papercut] old title :: file.go:12 :: explain usage"}
	for _, line := range lines {
		code, out, errs := autopilotCall(t, "found", "--run", "r-test", "--report", b800Report(t, line))
		if code != 0 || errs != "" {
			t.Fatalf("found: %d %s %s", code, out, errs)
		}
	}
	got := b800Found(t, f)
	if len(got) != 1 || got[0]["seen"] != float64(3) || got[0]["fix"] != "clarify help" {
		t.Fatalf("dedup = %v", got)
	}
	labels := got[0]["labels"].([]any)
	if len(labels) != 1 || labels[0] != "papercut" {
		t.Fatalf("labels = %v", labels)
	}
	record, err := state.ReadRun(f.home, "r-test")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := apfBinnacle("r-test", record)
	if len(rows) != 1 || strings.Count(rows[0].(ledger.Object).Get("title").(string), "Proposed lesson for next docs block: clarify help") != 1 {
		t.Fatalf("proposal = %v", rows)
	}
	entry := record.Get("found").([]any)[0].(ledger.Object)
	entry.Set("seen", float64(1))
	rows, _ = apfBinnacle("r-test", record)
	if strings.Contains(rows[0].(ledger.Object).Get("title").(string), "Proposed lesson") {
		t.Fatalf("early proposal = %v", rows)
	}
	entry.Set("seen", float64(2))
	entry.Delete("fix")
	list := record.Get("found").([]any)
	list[0] = entry
	rows, _ = apfBinnacle("r-test", record)
	if !strings.Contains(rows[0].(ledger.Object).Get("title").(string), "Proposed lesson for next docs block: old title: file.go:12") {
		t.Fatalf("fallback proposal = %v", rows)
	}

	if len(b800Rows(t, f)) != 3 {
		t.Fatalf("dedup ledger = %v", b800Rows(t, f))
	}
}
