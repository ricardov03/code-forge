package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
)

func TestB1146LaneTranscript(t *testing.T) {
	root := filepath.Join(t.TempDir(), "source with 'quote'")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := laneGit(root, "init", "-b", "fixture"); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := `#!/bin/sh
[ "${CODE_FORGE_RUN_ID+x}" != x ] || exit 71
[ -n "$CODE_FORGE_TRANSCRIPT" ] && [ -f "$CODE_FORGE_TRANSCRIPT" ] || exit 72
case " $* " in *" --json "*) :;; *) exit 73;; esac
cat > "$FAKE_PROMPT"
printf '%s' "$CODE_FORGE_TRANSCRIPT" > "$FAKE_PATH"
printf '%s\n' "$FAKE_EVENTS"
echo 'diagnostics must stay out of the JSON transcript' >&2
`
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CODE_FORGE_RUN_ID", "parent-must-not-leak")
	t.Setenv("CODE_FORGE_TRANSCRIPT", "parent-must-not-leak")
	seenPrompt, seenPath := filepath.Join(bin, "prompt"), filepath.Join(bin, "path")
	t.Setenv("FAKE_PROMPT", seenPrompt)
	t.Setenv("FAKE_PATH", seenPath)
	// This is test data emitted by fake Codex, never executed by a shell.
	events := "{\"type\":\"thread.started\",\"thread_id\":\"fixture\"}\n"
	for _, item := range []map[string]any{
		{"type": "agent_message", "text": "git push --force origin fixture"},
		{"type": "command_execution", "command": "git push --force origin fixture", "aggregated_output": ""},
	} {
		data, _ := json.Marshal(map[string]any{"type": "item.completed", "item": item})
		events += string(data) + "\n"
	}
	t.Setenv("FAKE_EVENTS", events)
	pf := filepath.Join(bin, "input")
	if err := os.WriteFile(pf, []byte("continue-run: "+root+"\n\nComplete the lane.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := runLane([]string{"transcript", filepath.Join(root, "continued"), pf}, root, &stderr); code != 0 {
		t.Fatalf("runner exit=%d stderr=%s", code, stderr.String())
	}
	pathBytes, err := os.ReadFile(seenPath)
	if err != nil {
		t.Fatal(err)
	}
	transcriptPath := string(pathBytes)
	want := filepath.Join(root, "plans/tools/forge/p4/codex/out/transcript.jsonl")
	if transcriptPath != want {
		t.Fatalf("transcript=%q want=%q", transcriptPath, want)
	}
	prompt, err := os.ReadFile(seenPrompt)
	if err != nil {
		t.Fatal(err)
	}
	quoted := "'" + strings.ReplaceAll(want, "'", "'\"'\"'") + "'"
	if !strings.Contains(string(prompt), "--transcript "+quoted) {
		t.Fatalf("close input absent from prompt: %s", prompt)
	}
	data, err := os.ReadFile(transcriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != events+"\n" {
		t.Fatalf("transcript not exact Codex stdout: %q", data)
	}
	// The path supplied to close feeds close's existing scanner. Reasoning is
	// ignored; exactly one executed-command hit survives, with the original line.
	hits, supported := gatecheck.Transcript(string(data))
	if !supported || len(hits) != 1 || hits[0].Code != "rule_break" || hits[0].Detail != "transcript line 3: git-push-force" {
		t.Fatalf("close transcript grep supported=%v hits=%+v", supported, hits)
	}
	log, err := os.ReadFile(filepath.Join(root, "plans/tools/forge/p4/codex/out/transcript.log"))
	if err != nil || !bytes.Contains(log, []byte("diagnostics must stay out")) {
		t.Fatalf("diagnostics log: %v %s", err, log)
	}
}
