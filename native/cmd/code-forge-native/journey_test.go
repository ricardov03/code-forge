package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This journey deliberately uses the shipped command boundary throughout: no
// fabricated run records, ledger rows, approvals, git implementation or daemon.
func TestB1071Journey(t *testing.T) {
	started := time.Now()
	binary := b553Binary(t)
	install := filepath.Clean(filepath.Join(filepath.Dir(binary), "../../.."))
	if err := os.Symlink(filepath.Join(b458Repo(t), "schema"), filepath.Join(install, "schema")); err != nil {
		t.Fatal(err)
	}
	f := b553Fixture(t, "approve")
	t.Cleanup(func() { b553Reap(t, f) })
	env := append(b553Env(f), "CODE_FORGE_RUN_ID=", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "CODE_FORGE_NODE=/nonexistent")
	write := func(name, body string) { t.Helper(); b460Write(t, filepath.Join(f.repo, name), body) }
	run := func(dir string, extra []string, program string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Dir, cmd.Env = dir, append(append([]string{}, env...), extra...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", program, args, err, out)
		}
		return string(out)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		return strings.TrimSpace(run(dir, nil, "git", append([]string{"-c", "user.name=Journey", "-c", "user.email=journey@example.invalid", "-c", "commit.gpgsign=false"}, args...)...))
	}
	// Land creates commits in child worktrees; per-command -c identity above
	// does not reach those git children when global configuration is disabled.
	git(f.repo, "config", "--local", "user.name", "Journey")
	git(f.repo, "config", "--local", "user.email", "journey@example.invalid")
	cf := func(dir string, args ...string) string { t.Helper(); return run(dir, nil, binary, args...) }
	// Keep the task small: one document, one shell assertion, one local merge.
	write(".gitignore", ".code-forge/\n")
	write("brief.md", "Change README.md from hello to hello journey.\n")
	write("README.md", "hello\n")
	write("journey-check.sh", "#!/bin/sh\ntest \"$(cat README.md)\" = 'hello journey'\n")
	write(".code-forge.yml", b553Config+`engine: auto
proof:
  isolation: worktree
gates:
  test: [sh, journey-check.sh]
  lint: null
  types: null
  format: null
`)
	git(f.repo, "add", "-A")
	git(f.repo, "commit", "-qm", "journey base")
	// Reuse the existing fake reviewer protocol and hunk extraction. Facts and
	// author answers use the same structured-output envelope as the real CLI.
	cf(f.repo, "validate")
	fake := `#!/bin/sh
case "$JOURNEY_PHASE" in
facts|author) cat >/dev/null; printf '{"type":"result","is_error":false,"result":"done","structured_output":%s,"usage":{"input_tokens":100,"output_tokens":100}}' "$JOURNEY_ANSWER" ;;
*) exec "$(dirname "$0")/reviewer" "$@" ;;
esac
`
	b460Write(t, filepath.Join(f.bin, "reviewer"), b553Claude)
	b460Write(t, filepath.Join(f.bin, "claude"), fake)
	for _, name := range []string{"claude", "reviewer"} {
		if err := os.Chmod(filepath.Join(f.bin, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	facts := `{"facts":[{"fact_id":"F1","claim":"README.md","kind":"path","command":"cat README.md","output_excerpt":"hello","tag":"VERIFIED","why":null}]}`
	run(f.repo, []string{"JOURNEY_PHASE=facts", "JOURNEY_ANSWER=" + facts}, binary, "facts", "--brief", "brief.md", "--out", ".code-forge/facts.md")
	sheet, err := os.ReadFile(filepath.Join(f.repo, ".code-forge/facts.md"))
	if err != nil {
		t.Fatal(err)
	}
	draft := "# Journey plan\n## §0 Facts sheet\n" + string(sheet) + `
## §0.x Acceptance clauses the facts sheet cannot back
none
## §2 Blocks
| id | level | owned_files | cases | lines | acceptance | test_command |
|---|---|---|---|---|---|---|
| B1 | L0 | ` + "`README.md`" + ` | 1 | 2 | README.md says hello journey (F1, S1) | sh journey-check.sh |
## §3 Caller map
B1 README → reader.
## §4 Dispatch order
1. B1
`
	answer, err := json.Marshal(map[string]any{"draft": draft, "questions": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	run(f.repo, []string{"JOURNEY_PHASE=author", "JOURNEY_ANSWER=" + string(answer)}, binary, "author", "--job", "plan", "--brief", "brief.md", "--facts", ".code-forge/facts.md", "--out", ".code-forge/plan.md")
	write(".code-forge/lane.json", `{"filesChanged":1,"linesAdded":2,"keywordsFound":[],"touchesMigration":false,"touchesPolicyOrMiddleware":false,"pathFloorHit":false}`)
	cf(f.repo, "jev", "ask", "lane", "--block", "B1", "--plan", ".code-forge/plan.md", "--state", ".code-forge/lane.json", "--rules")
	if out := cf(f.repo, "plan", "check", ".code-forge/plan.md"); !strings.Contains(out, "plan check: ok (1 block") {
		t.Fatalf("plan: %s", out)
	}
	const id = "r-b1071-journey"
	cf(f.repo, "run", "start", "--cwd", ".", "--run", id, "--mode", "plan")
	write(".code-forge/acceptance.json", `[{"clause":"README.md says hello journey","tests":["journey-check"]}]`)
	opened := cf(f.repo, "block", "open", "B1", "--run", id, "--level", "L0", "--owned", "README.md", "--acceptance", ".code-forge/acceptance.json", "--tests", "journey-check.sh", "--json")
	var block struct {
		Worktree struct {
			Path string `json:"path"`
		} `json:"worktree"`
	}
	if err := json.Unmarshal([]byte(opened), &block); err != nil || block.Worktree.Path == "" {
		t.Fatalf("open: %v %s", err, opened)
	}
	tree := block.Worktree.Path
	laneFix := f
	laneFix.repo = tree
	t.Cleanup(func() { b553Reap(t, laneFix) })
	b460Write(t, filepath.Join(tree, "README.md"), "hello journey\n")
	cf(tree, "review-file", "README.md", "--block", "B1", "--run", id)
	if out := cf(tree, "review-file", "--wait-block", "B1", "--run", id, "--max", "30s"); !strings.Contains(out, "approved") {
		t.Fatalf("review: %s", out)
	}
	git(tree, "add", "README.md")
	git(tree, "commit", "-qm", "B1: greet the reader")
	// Close requires green gates newer than the last owned-file commit.
	cf(tree, "gates", "run", "--run", id, "--block", "B1", "--changed")
	cf(tree, "block", "close", "B1", "--run", id)
	write(".code-forge/report.txt", "TESTS sh journey-check.sh exit=0\n===BLOCK B1 COMPLETE===\n")
	write(".code-forge/transcript.txt", "")
	if out := cf(f.repo, "block", "land", "B1", "--run", id, "--report", filepath.Join(f.repo, ".code-forge/report.txt"), "--transcript", filepath.Join(f.repo, ".code-forge/transcript.txt"), "--merge"); !strings.Contains(out, "landed") {
		t.Fatalf("land: %s", out)
	}
	if got := git(f.repo, "show", "main:README.md"); got != "hello journey" {
		t.Fatalf("landed README = %q", got)
	}
	status := cf(f.repo, "run", "status", "--run", id)
	var rec struct {
		Blocks map[string]struct {
			Status string `json:"status"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(status), &rec); err != nil || rec.Blocks["B1"].Status != "closed" {
		t.Fatalf("closed block: %v %s", err, status)
	}
	cf(f.repo, "run", "end", "--run", id)
	if h := b460Handovers(t, f.home); len(h) != 0 {
		t.Fatalf("handovers: %v", h)
	}
	t.Logf("B1071 journey wall time including binary build: %s", time.Since(started).Round(time.Millisecond))
}
