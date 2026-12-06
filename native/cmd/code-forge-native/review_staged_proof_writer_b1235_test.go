package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ticket"
	"github.com/ricardov03/code-forge/native/worker"
)

// B1235 (folds B1245): a real block review, run by the worker with the fake
// reviewer, writes the signed review context on its approval; the same bytes
// then land as a normal commit with no reviewer call. A rules change after
// the approval makes the commit's context differ: one call.

// b1235WorkerReviewer logs every call and approves, naming every hunk the
// packet shows (full-review packets list them as "- @@", staged ones as "@@").
const b1235WorkerReviewer = `#!/bin/sh
in=$(cat)
printf '===CALL===\n%%s\n' "$in" >> '%s'
heads=$(printf '%%s\n' "$in" | grep -E '^- @@ ' | sed -E 's/^- (@@ -[0-9,]+ \+[0-9,]+ @@).*/\1/' | awk '!s[$0]++' | sed 's/.*/"&"/' | paste -sd, -)
if [ -z "$heads" ]; then
heads=$(printf '%%s\n' "$in" | grep -E '^@@ -[0-9]+(,[0-9]+)? \+[0-9]+(,[0-9]+)? @@' | sed -E 's/^(@@ -[0-9,]+ \+[0-9,]+ @@).*/\1/' | awk '!s[$0]++' | sed 's/.*/"&"/' | paste -sd, -)
fi
printf '%%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":true,"summary":"fake review","reviewed_hunks":['"$heads"'],"findings":[]},"usage":{"input_tokens":1000,"output_tokens":300}}'
`

const b1235WorkerRun = "r-b1235-worker"

// blockApproval runs the worker once on a block B1 ticket for src/a.txt at
// content (the working-tree bytes), based on HEAD, and returns the approval
// row the review wrote.
func (f b1235Fix) blockApproval(t *testing.T, content string) map[string]any {
	t.Helper()
	f.reviewer(t, fmt.Sprintf(b1235WorkerReviewer, f.calls))
	b460Write(t, filepath.Join(f.repo, "src", "a.txt"), content)
	base := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	cfg := `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"native":{"daemon":false},"version":1}`
	h := b489Sha(cfg)
	ws, _ := json.Marshal(f.repo)
	record := `{"run_id":"` + b1235WorkerRun + `","project":"rvb553","workspace":` + string(ws) + `,"status":"active","engine":"claude"` +
		`,"blocks":{"B1":{"base_sha":"` + base + `","owned_files":["src/a.txt"]}}` +
		`,"config":{"hash":"` + h + `","snapshots":{"` + h + `":` + cfg + `}}}`
	runs := filepath.Join(f.home, ".code-forge", "runs")
	b460Write(t, filepath.Join(runs, b1235WorkerRun+".json"), record)
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(3*i + 1)
	}
	if err := os.WriteFile(filepath.Join(runs, b1235WorkerRun+".key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	p := ticket.Parts{Run: b1235WorkerRun, Block: "B1", File: "src/a.txt", ContentHash: b1235Sha(content)}
	id := ticket.ReviewID(p)
	b460Write(t, filepath.Join(worker.QueueDir(f.repo), id+".json"),
		`{"ticket":"`+id+`","run":"`+b1235WorkerRun+`","block":"B1","file":"src/a.txt","content_hash":"`+p.ContentHash+`","enqueued_at":"2026-12-06T09:00:00.000Z"}`+"\n")
	code, text := f.call(t, f.repo, "worker", "--run", b1235WorkerRun, "--once")
	if code != 0 || !strings.Contains(text, "worker: drained 1 ticket(s)") {
		t.Fatalf("worker --once = %d\n%s", code, text)
	}
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "src/a.txt") {
		t.Fatalf("block review calls = %d, want 1 for src/a.txt", len(calls))
	}
	if err := os.Remove(f.calls); err != nil {
		t.Fatal(err)
	}
	var approval map[string]any
	file, err := os.Open(f.ledgerPath("rvb553"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 1<<20), 1<<24)
	events := []string{}
	for scan.Scan() {
		var row map[string]any
		if json.Unmarshal(scan.Bytes(), &row) == nil {
			events = append(events, fmt.Sprint(row["event"]))
		}
		if json.Unmarshal(scan.Bytes(), &row) == nil && row["event"] == "review.approved" && row["file"] == "src/a.txt" && row["run"] == b1235WorkerRun {
			approval = row
		}
	}
	if approval == nil || approval["content_hash"] != b1235Sha(content) {
		t.Fatalf("no block approval for src/a.txt at the reviewed bytes: %v (ledger events %v)\n%s", approval, events, text)
	}
	return approval
}

func TestB1235BlockApprovalSkipsNormalCommit(t *testing.T) {
	content := "hello\nBLOCK-REVIEWED\nthree\n"
	t.Run("same bytes, same context: no reviewer call", func(t *testing.T) {
		f := b1235Setup(t)
		approval := f.blockApproval(t, content)
		f.cf(t, "hook", "install", "--force")
		parent := f.mustGit(t, f.repo, "rev-parse", "HEAD")
		f.mustGit(t, f.repo, "add", "--", "src/a.txt")
		if code, text := f.git(t, f.repo, "commit", "-qm", "land the approved bytes"); code != 0 {
			t.Fatalf("commit of approved bytes refused: %d\n%s", code, text)
		}
		if calls := f.callPackets(t); len(calls) != 0 {
			t.Fatalf("reviewer calls = %d, want 0 (the block approval proves the bytes):\n%s", len(calls), strings.Join(calls, "\n"))
		}
		got := f.receipt(t, parent, f.mustGit(t, f.repo, "rev-parse", "HEAD^{tree}"))
		if want := "reviewed\n" + b1235ProvenLine(approval) + "\n"; got != want {
			t.Fatalf("receipt =\n%q\nwant\n%q", got, want)
		}
	})
	t.Run("rules changed after the approval: one call", func(t *testing.T) {
		f := b1235Setup(t)
		cfgText, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
		if err != nil {
			t.Fatal(err)
		}
		b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfgText)+"context:\n  rules:\n    - rules.md\n")
		b460Write(t, filepath.Join(f.repo, "rules.md"), "RULE-ONE-B1235\n")
		f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore", "rules.md")
		f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "rules one")
		f.blockApproval(t, content)
		b460Write(t, filepath.Join(f.repo, "rules.md"), "RULE-TWO-B1235\n")
		f.mustGit(t, f.repo, "add", "rules.md")
		f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "rules two")
		f.cf(t, "hook", "install", "--force")
		f.mustGit(t, f.repo, "add", "--", "src/a.txt")
		if code, text := f.git(t, f.repo, "commit", "-qm", "land under new rules"); code != 0 {
			t.Fatalf("commit refused: %d\n%s", code, text)
		}
		calls := f.callPackets(t)
		if len(calls) != 1 || !strings.Contains(calls[0], "src/a.txt") || !strings.Contains(calls[0], "RULE-TWO-B1235") {
			t.Fatalf("reviewer calls = %d, want 1 for src/a.txt under RULE-TWO:\n%s", len(calls), strings.Join(calls, "\n"))
		}
	})
}
