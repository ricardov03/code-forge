package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testexec"
)

var laneCLI struct {
	sync.Once
	dir    string
	output []byte
	err    error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if laneCLI.dir != "" {
		if err := os.RemoveAll(laneCLI.dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

func laneBuildCLI(t *testing.T) string {
	t.Helper()
	laneCLI.Do(func() {
		laneCLI.dir, laneCLI.err = os.MkdirTemp("", "b1368-lane-cli-")
		if laneCLI.err != nil {
			return
		}
		// The go test timeout bounds compilation; caller deadlines must not.
		build := exec.Command("go", "build", "-trimpath", "-o", filepath.Join(laneCLI.dir, "code-forge"), "../../code-forge-native")
		laneCLI.output, laneCLI.err = build.CombinedOutput()
	})
	if laneCLI.err != nil {
		t.Fatalf("build close CLI: %v: %s", laneCLI.err, laneCLI.output)
	}
	return filepath.Join(laneCLI.dir, "code-forge")
}

func TestB1160ContinueRunTranscriptClose(t *testing.T) {
	binary := laneBuildCLI(t)
	// All child CLI state is in this fixture; no worker or model is started.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODE_FORGE_RUN_ID", "parent-must-not-leak")
	t.Setenv("CODE_FORGE_NO_ERROR_LOG", "1")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := laneGit(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git(root, "init", "-qb", "fixture")
	git(root, "config", "user.name", "Fixture")
	git(root, "config", "user.email", "fixture@example.invalid")
	git(root, "config", "commit.gpgsign", "false")
	write(filepath.Join(root, ".gitignore"), ".code-forge/\nplans/\n")
	write(filepath.Join(root, "owned.txt"), "before\n")
	git(root, "add", ".")
	git(root, "commit", "-qm", "base")
	base := git(root, "rev-parse", "HEAD")
	bin := t.TempDir()
	write(filepath.Join(bin, "codex"), `#!/bin/sh
set -eu
[ "${CODE_FORGE_RUN_ID+x}" != x ] || exit 71
cat > "$FAKE_PROMPT"
printf '%s' "$CODE_FORGE_TRANSCRIPT" > "$FAKE_PATH"
printf '%s\n' "$FAKE_EVENT"
echo 'fixture diagnostic' >&2
if [ "$FAKE_CLOSE" = yes ]; then
  # Wait for the runner's stdout copier, not a timing assumption.
  n=0
  until grep -Fq "$FAKE_EVENT" "$CODE_FORGE_TRANSCRIPT"; do
    n=$((n+1)); [ "$n" -lt 1000 ] || exit 72
  done
  wt=''
  while [ "$#" -gt 0 ]; do
    case "$1" in -C) wt=$2; shift 2;; *) shift;; esac
  done
  cd "$wt"
  "$FAKE_CLI" block close B1 --run r-b1160 --transcript "$CODE_FORGE_TRANSCRIPT" --json > "$FAKE_RESULT" 2>&1 && exit 73
fi
exit 0
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for key, value := range map[string]string{
		"FAKE_PROMPT": filepath.Join(bin, "prompt"), "FAKE_PATH": filepath.Join(bin, "path"),
		"FAKE_CLI": binary, "FAKE_RESULT": filepath.Join(bin, "result"), "FAKE_CLOSE": "no",
	} {
		t.Setenv(key, value)
	}
	event := func(command string) string {
		data, err := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{
			"type": "command_execution", "command": command, "aggregated_output": "",
		}})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	// Strings are fake executed-command events; these commands are never run.
	earlier, continued := event("git push --force origin fixture"), event("git stash")
	run := func(lane, wt, prompt, emitted string) {
		t.Helper()
		pf := filepath.Join(bin, lane+".txt")
		write(pf, prompt)
		t.Setenv("FAKE_EVENT", emitted)
		var stderr bytes.Buffer
		if code := runLane([]string{lane, wt, pf}, root, &stderr); code != 0 {
			log, _ := os.ReadFile(filepath.Join(root, "plans/tools/forge/p4/codex/out", lane+".log"))
			t.Fatalf("runner exit=%d stderr=%s log=%s", code, stderr.String(), log)
		}
	}
	wt := filepath.Join(root, "lane with 'quote'")
	run("original", wt, "base: "+base+"\nbranch: original-lane\n", earlier)
	// Prepare the existing run in the first lane, with a signed approval. Close
	// should refuse only the transcript rules, proving it reached the scanner.
	write(filepath.Join(wt, "owned.txt"), "after\n")
	home := os.Getenv("HOME")
	started, err := testexec.Command(t, "ps", "-p", strconv.Itoa(os.Getpid()), "-o", "lstart=").Output()
	if err != nil {
		t.Fatal(err)
	}
	entry := ledger.Object{{Key: "status", Value: "open"}, {Key: "base_sha", Value: base},
		{Key: "base_branch", Value: "original-lane"}, {Key: "tree_at_open", Value: ledger.Object{}},
		{Key: "kind", Value: "code"}, {Key: "owned_files", Value: []any{"owned.txt"}}}
	record := ledger.Object{{Key: "run_id", Value: "r-b1160"}, {Key: "workspace", Value: wt},
		{Key: "status", Value: "active"}, {Key: "project", Value: "fixture"},
		{Key: "worker", Value: ledger.Object{{Key: "pid", Value: os.Getpid()}, {Key: "started_at", Value: strings.Join(strings.Fields(string(started)), " ")}}},
		{Key: "blocks", Value: ledger.Object{{Key: "B1", Value: entry}}}, {Key: "orphans", Value: []any{}}}
	if err := state.SaveRun(home, record); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(home, ".code-forge/runs/r-b1160.key"), strings.Repeat("k", 32))
	hash, err := gitx.ContentHash(wt, "owned.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []ledger.Object{
		{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}},
		{{Key: "event", Value: "review.approved"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "owned.txt"}, {Key: "content_hash", Value: hash}},
	} {
		if _, err := state.WriteSigned(home, "r-b1160", row); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_CLOSE", "yes")
	alias := filepath.Join(root, "continued")
	for attempt := 1; attempt <= 2; attempt++ {
		run("fix", alias, "continue-run: "+wt+"\n", continued)
		path, err := os.ReadFile(os.Getenv("FAKE_PATH"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(string(path))
		want := earlier + "\n" + strings.Repeat(continued+"\n", attempt)
		if err != nil || string(data) != want {
			t.Fatalf("continuation lost earlier commands: %v\ngot %s\nwant %s", err, data, want)
		}
		result, err := os.ReadFile(os.Getenv("FAKE_RESULT"))
		if err != nil || bytes.Contains(result, []byte("no coder transcript found")) ||
			!bytes.Contains(result, []byte("git-push-force")) || !bytes.Contains(result, []byte("git-stash")) {
			t.Fatalf("close did not scan both sessions: %v: %s", err, result)
		}
		prompt, err := os.ReadFile(os.Getenv("FAKE_PROMPT"))
		quoted := "'" + strings.ReplaceAll(string(path), "'", "'\"'\"'") + "'"
		if err != nil || !bytes.Contains(prompt, []byte("--transcript "+quoted)) {
			t.Fatalf("continuation close instructions: %v: %s", err, prompt)
		}
	}
}
