package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1036WorkerReviewFound(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	if err := os.Unsetenv("CODE_FORGE_RUN_ID"); err != nil {
		t.Fatal(err)
	}
	f := newB489Fix(t)
	// Play the real provider/worker path with one valid entry and one bad one.
	fake := fmt.Sprintf(b489FakeClaude, filepath.Join(f.tmpRoot, "r1", "pids"), f.pidsSeen)
	fake = strings.Replace(fake, `"findings":[]`, `"findings":[],"found":[{"title":"unclear help","evidence":"help.go:12 omits the default","label":"papercut"},{"title":"incomplete"}]`, 1)
	if err := os.WriteFile(b533Which(t), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := state.UpdateRun(f.home, "r1", func(record *ledger.Object) error {
		grant, err := ledger.DecodeObject([]byte(`{"grant_id":"ap-1","status":"active","until_done":true,"planned_blocks":["B1","B2"],"scopes":[],"deny":[]}`))
		if err != nil {
			return err
		}
		record.Set("autopilot", grant)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ block, file, text string }{{"B1", "a.txt", "hello\nworld\n"}, {"B2", "b.txt", "one\ntwo\n"}} {
		f.ticket(t, tc.block, tc.file, tc.text)
		b564Drain(t, f)
	}
	record, err := state.ReadRun(f.home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	found, _ := record.Get("found").([]any)
	if len(found) != 1 {
		t.Fatalf("worker found = %v", found)
	}
	e := found[0].(ledger.Object)
	if e.Get("source") != "review" || e.Get("seen") != float64(2) || e.Get("state") != "backlog" || e.Get("title") != "unclear help" || e.Get("from_block") != "B1" {
		t.Fatalf("entry = %v", e)
	}
	data, err := os.ReadFile(filepath.Join(f.root, ".code-forge", "next-release.md"))
	if err != nil || strings.Count(string(data), "<!-- cf-found ") != 1 {
		t.Fatalf("backlog = %s %v", data, err)
	}
	rows := strings.Split(strings.TrimSpace(string(b564Read(t, filepath.Join(f.home, ".code-forge", "ledger", "unit.jsonl")))), "\n")
	approved, count := 0, 0
	for _, line := range rows {
		var row map[string]any
		if json.Unmarshal([]byte(line), &row) != nil {
			continue
		}
		if row["event"] == "autopilot.found" {
			count++
		}
		if row["event"] == "review.result" && row["approved"] == true {
			approved++
		}
	}
	if approved != 2 || count != 2 {
		t.Fatalf("approved=%d found rows=%d", approved, count)
	}
	// No active grant: intake stays read-only while the review still succeeds.
	if err := state.UpdateRun(f.home, "r1", func(record *ledger.Object) error { record.Set("autopilot", nil); return nil }); err != nil {
		t.Fatal(err)
	}
	text := "hello\nworld\nagain\n"
	b460Write(t, filepath.Join(f.root, "a.txt"), text)
	f.ticket(t, "B1", "a.txt", text)
	b564Drain(t, f)
	record, err = state.ReadRun(f.home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	found = record.Get("found").([]any)
	if len(found) != 1 || found[0].(ledger.Object).Get("seen") != float64(2) {
		t.Fatalf("no-grant intake changed found: %v", found)
	}
}
