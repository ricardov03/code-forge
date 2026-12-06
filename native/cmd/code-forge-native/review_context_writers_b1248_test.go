package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/ticket"
	"github.com/ricardov03/code-forge/native/worker"
)

// B1248: the frozen (light) approval, the recheck approval and the
// review.answered row each carry the signed review context (B1235), so a
// plain commit of the same bytes makes no reviewer call. The worker runs
// through the real binary with the fake `claude`; the calls are counted from
// the fake's own log.

const b1248Run = "r-b1248-writers"

// b1248Reviewer logs every call. An answers packet resolves F1, a recheck
// packet resolves F1, a frozen packet checks every file_check, a packet with
// BUGGY gets finding F1 on src/a.txt, anything else is approved.
const b1248Reviewer = `#!/bin/sh
in=$(cat)
printf '===CALL===\n%%s\n' "$in" >> '%s'
heads=$(printf '%%s\n' "$in" | grep -E '^- @@ ' | sed -E 's/^- (@@ -[0-9,]+ \+[0-9,]+ @@).*/\1/' | awk '!s[$0]++' | sed 's/.*/"&"/' | paste -sd, -)
if [ -z "$heads" ]; then
heads=$(printf '%%s\n' "$in" | grep -E '^@@ -[0-9]+(,[0-9]+)? \+[0-9]+(,[0-9]+)? @@' | sed -E 's/^(@@ -[0-9,]+ \+[0-9,]+ @@).*/\1/' | awk '!s[$0]++' | sed 's/.*/"&"/' | paste -sd, -)
fi
checks=$(printf '%%s\n' "$in" | sed -nE 's/^file_check: \{"file":"([^"]*)","content_hash":"([^"]*)"\}$/{"id":"\1","resolved":true,"why":"checked this file","current_lines":"\2"}/p' | paste -sd, -)
case "$in" in
*"# Answered findings"*) printf '%%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"verdicts":[{"id":"F1","verdict":"resolved","reason":"b.txt handles it"}]},"usage":{"input_tokens":700,"output_tokens":90}}' ;;
*"## open findings"*) printf '%%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":true,"summary":"fake recheck","reviewed_hunks":['"$heads"'],"findings":[],"resolved":[{"id":"F1","resolved":true,"why":"the marker is gone"}]},"usage":{"input_tokens":900,"output_tokens":200}}' ;;
*BUGGY*) printf '%%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":false,"summary":"fake review","reviewed_hunks":['"$heads"'],"findings":[{"id":"F1","file":"src/a.txt","line_start":2,"line_end":2,"severity":"warning","category":"logic","claim":"the marker is wrong","evidence":"the line says BUGGY","fix":"drop the marker"}]},"usage":{"input_tokens":1000,"output_tokens":300}}' ;;
*)
if [ -n "$checks" ]; then
printf '%%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":true,"summary":"fake review","reviewed_hunks":['"$heads"'],"findings":[],"needs_file":[],"resolved":['"$checks"']},"usage":{"input_tokens":1000,"output_tokens":300}}'
else
printf '%%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":true,"summary":"fake review","reviewed_hunks":['"$heads"'],"findings":[]},"usage":{"input_tokens":1000,"output_tokens":300}}'
fi ;;
esac
`

type b1248Fix struct{ b1235Fix }

// b1248Setup is the B1235 repo with the B1248 fake reviewer and a run record
// whose block B1 owns src/a.txt and src/b.txt, based on HEAD; kind is the
// block kind ("" for none).
func b1248Setup(t *testing.T, kind string) b1248Fix {
	t.Helper()
	f := b1248Fix{b1235Setup(t)}
	f.reviewer(t, fmt.Sprintf(b1248Reviewer, f.calls))
	base := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	cfg := `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"native":{"daemon":false},"version":1}`
	h := b489Sha(cfg)
	ws, _ := json.Marshal(f.repo)
	entry := `"base_sha":"` + base + `","owned_files":["src/a.txt","src/b.txt"]`
	if kind != "" {
		entry += `,"kind":"` + kind + `"`
	}
	record := `{"run_id":"` + b1248Run + `","project":"rvb553","workspace":` + string(ws) + `,"status":"active","engine":"claude"` +
		`,"blocks":{"B1":{` + entry + `}}` +
		`,"config":{"hash":"` + h + `","snapshots":{"` + h + `":` + cfg + `}}}`
	runs := filepath.Join(f.home, ".code-forge", "runs")
	b460Write(t, filepath.Join(runs, b1248Run+".json"), record)
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(5*i + 2)
	}
	if err := os.WriteFile(filepath.Join(runs, b1248Run+".key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	return f
}

// review writes content to file, queues its review ticket and drains it.
func (f b1248Fix) review(t *testing.T, file, content string) {
	t.Helper()
	b460Write(t, filepath.Join(f.repo, file), content)
	p := ticket.Parts{Run: b1248Run, Block: "B1", File: file, ContentHash: b1235Sha(content)}
	id := ticket.ReviewID(p)
	b460Write(t, filepath.Join(worker.QueueDir(f.repo), id+".json"),
		`{"ticket":"`+id+`","run":"`+b1248Run+`","block":"B1","file":"`+file+`","content_hash":"`+p.ContentHash+`","enqueued_at":"2026-12-06T09:00:00.000Z"}`+"\n")
	f.drain(t)
}

// answers queues the answers ticket of F1 on src/a.txt at content, answered
// by src/b.txt at by, and drains it.
func (f b1248Fix) answers(t *testing.T, content, by string) {
	t.Helper()
	b460Write(t, filepath.Join(f.repo, "src", "b.txt"), by)
	p := ticket.Parts{Run: b1248Run, Block: "B1", File: "src/a.txt", ContentHash: b1235Sha(content)}
	byHash := b1235Sha(by)
	id := queue.AnswersID(p, "src/b.txt", byHash, []string{"F1"})
	b460Write(t, filepath.Join(worker.QueueDir(f.repo), id+".json"),
		`{"ticket":"`+id+`","run":"`+b1248Run+`","block":"B1","file":"src/a.txt","content_hash":"`+p.ContentHash+`","kind":"answers","by_file":"src/b.txt","by_hash":"`+byHash+`","answers":["F1"],"enqueued_at":"2026-12-06T09:00:00.000Z"}`+"\n")
	f.drain(t)
}

func (f b1248Fix) drain(t *testing.T) {
	t.Helper()
	code, text := f.call(t, f.repo, "worker", "--run", b1248Run, "--once")
	if code != 0 || !strings.Contains(text, "worker: drained 1 ticket(s)") {
		t.Fatalf("worker --once = %d\n%s", code, text)
	}
}

// rows is every ledger row of this run, in order.
func (f b1248Fix) rows(t *testing.T) []map[string]any {
	t.Helper()
	file, err := os.Open(f.ledgerPath("rvb553"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 1<<20), 1<<24)
	out := []map[string]any{}
	for scan.Scan() {
		var row map[string]any
		if json.Unmarshal(scan.Bytes(), &row) == nil && row["run"] == b1248Run {
			out = append(out, row)
		}
	}
	return out
}

// proving is the run's signed event rows for src/a.txt at content; it fails
// unless exactly want of them exist and each names the staged review context.
func (f b1248Fix) proving(t *testing.T, event, content string, want int) {
	t.Helper()
	found := 0
	events := []string{}
	for _, row := range f.rows(t) {
		events = append(events, fmt.Sprint(row["event"]))
		if row["event"] != event || row["file"] != "src/a.txt" || row["content_hash"] != b1235Sha(content) {
			continue
		}
		found++
		if mac, _ := row["mac"].(string); mac == "" {
			t.Fatalf("%s row %d is not signed: %v", event, found, row)
		}
		if ctx, _ := row["review_context"].(string); ctx == "" {
			t.Fatalf("%s row %d has no review_context: %v", event, found, row)
		}
	}
	if found != want {
		t.Fatalf("%s rows for src/a.txt = %d, want %d (run events %v)", event, found, want, events)
	}
}

// commit stages src/a.txt at content on top of HEAD with the hook installed
// and returns the reviewer calls of the commit.
func (f b1248Fix) commit(t *testing.T, content string) []string {
	t.Helper()
	if err := os.Remove(f.calls); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, "src", "a.txt"), content)
	f.cf(t, "hook", "install", "--force")
	f.mustGit(t, f.repo, "add", "--", "src/a.txt")
	if code, text := f.git(t, f.repo, "commit", "-qm", "land src/a.txt"); code != 0 {
		t.Fatalf("commit refused: %d\n%s", code, text)
	}
	return f.callPackets(t)
}

func TestB1248FrozenApprovalProves(t *testing.T) {
	content := "hello\nFROZEN-APPROVED\nthree\n"
	approve := func(t *testing.T) b1248Fix {
		f := b1248Setup(t, "light")
		f.review(t, "src/a.txt", content)
		frozen := 0
		for _, row := range f.rows(t) {
			if row["event"] == "review.frozen_result" {
				frozen++
			}
		}
		if frozen != 1 {
			t.Fatalf("review.frozen_result rows = %d, want 1 (the light block takes the frozen path)", frozen)
		}
		f.proving(t, "review.approved", content, 1)
		return f
	}
	t.Run("same bytes: no reviewer call", func(t *testing.T) {
		f := approve(t)
		if calls := f.commit(t, content); len(calls) != 0 {
			t.Fatalf("reviewer calls = %d, want 0 (the frozen approval proves the bytes):\n%s", len(calls), strings.Join(calls, "\n"))
		}
	})
	t.Run("one changed byte: one reviewer call", func(t *testing.T) {
		f := approve(t)
		calls := f.commit(t, strings.Replace(content, "FROZEN-APPROVED", "FROZEN-APPROVEX", 1))
		if len(calls) != 1 || !strings.Contains(calls[0], "FROZEN-APPROVEX") {
			t.Fatalf("reviewer calls = %d, want 1 for the changed src/a.txt:\n%s", len(calls), strings.Join(calls, "\n"))
		}
	})
}

func TestB1248RecheckApprovalProves(t *testing.T) {
	first := "hello\nBUGGY\nthree\n"
	fixed := "hello\nFIXED\nthree\n"
	f := b1248Setup(t, "")
	f.review(t, "src/a.txt", first)
	f.review(t, "src/a.txt", fixed)
	rechecks := 0
	for _, row := range f.rows(t) {
		if row["event"] == "review.round" && row["file"] == "src/a.txt" && row["kind"] == "recheck" && row["content_hash"] == b1235Sha(fixed) {
			rechecks++
		}
	}
	if rechecks != 1 {
		t.Fatalf("recheck rounds for src/a.txt = %d, want 1", rechecks)
	}
	f.proving(t, "review.approved", fixed, 1)
	if calls := f.commit(t, fixed); len(calls) != 0 {
		t.Fatalf("reviewer calls = %d, want 0 (the recheck approval proves the bytes):\n%s", len(calls), strings.Join(calls, "\n"))
	}
}

func TestB1248AnsweredRowProves(t *testing.T) {
	content := "hello\nBUGGY\nthree\n"
	f := b1248Setup(t, "")
	f.review(t, "src/a.txt", content)
	f.answers(t, content, "handles the marker\n")
	f.proving(t, "review.answered", content, 1)
	f.proving(t, "review.approved", content, 0)
	if calls := f.commit(t, content); len(calls) != 0 {
		t.Fatalf("reviewer calls = %d, want 0 (the answered row proves the bytes):\n%s", len(calls), strings.Join(calls, "\n"))
	}
}
