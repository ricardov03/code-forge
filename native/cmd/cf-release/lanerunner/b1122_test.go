package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1122LaneRunnerIsolation(t *testing.T) {
	// A real live pid in the source registry; fake codex simulates a new-run
	// refusal there without starting a real model, worker, queue or run.
	t.Setenv("CODE_FORGE_RUN_ID", "parent-run-must-not-leak")
	root := filepath.Join(t.TempDir(), "source with spaces")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	root = canonicalRoot
	git := func(dir string, args ...string) string {
		t.Helper()
		c := testexec.Command(t, "git", args...)
		c.Dir = dir
		c.Env = laneChildEnv()
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(root, "init", "-b", "fixture")
	git(root, "config", "user.name", "Fixture")
	git(root, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(root, "tracked"), []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	git(root, "add", "tracked")
	git(root, "commit", "-m", "base")
	base := git(root, "rev-parse", "HEAD")
	registry := filepath.Join(root, ".code-forge", "queue", "worker.json")
	if err := os.MkdirAll(filepath.Dir(registry), 0700); err != nil {
		t.Fatal(err)
	}
	live := fmt.Sprintf(`{"pid":%d,"run":"source-live"}`, os.Getpid())
	if err := os.WriteFile(registry, []byte(live), 0600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	fake := `#!/bin/sh
[ "${CODE_FORGE_RUN_ID+x}" != x ] || { echo 'parent run leaked' >&2; exit 73; }
wt=''; prompt=''
while [ "$#" -gt 0 ]; do
 case "$1" in -C) wt=$2; shift 2;; *) prompt=$1; shift;; esac
done
[ "$prompt" = '-' ] || { echo 'prompt must use stdin' >&2; exit 74; }
prompt=$(cat)
[ -d "$wt" ] || { echo 'missing worktree' >&2; exit 72; }
if [ -f "$wt/.code-forge/queue/worker.json" ]; then
 case "$prompt" in *continue-run:*) :;; *) echo 'source run still has a live worker' >&2; exit 71;; esac
fi
printf '%s\n' "$wt" > "$FAKE_CODEX_SEEN"
echo 'fake codex started'
`
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := filepath.Join(t.TempDir(), "started")
	t.Setenv("FAKE_CODEX_SEEN", seen)
	run := func(lane, prompt string) (int, string, string) {
		t.Helper()
		pf := filepath.Join(t.TempDir(), "prompt.txt")
		if err := os.WriteFile(pf, []byte(prompt), 0600); err != nil {
			t.Fatal(err)
		}
		wt := filepath.Join(root, ".claude", "worktrees", "cf", lane)
		var stderr bytes.Buffer
		code := runLane([]string{lane, wt, pf}, root, &stderr)
		log, _ := os.ReadFile(filepath.Join(root, "plans", "tools", "forge", "p4", "codex", "out", lane+".log"))
		return code, wt, string(log)
	}
	t.Run("new run isolates live source", func(t *testing.T) {
		code, wt, log := run("newlane", "base: "+base+"\nbranch: newlane-main\n")
		if code != 0 {
			t.Fatalf("exit=%d log=%s", code, log)
		}
		info, err := os.Lstat(wt)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("not an independent worktree: %v %v", info, err)
		}
		if got := git(wt, "rev-parse", "HEAD"); got != base {
			t.Fatalf("base=%s want=%s", got, base)
		}
		if got := git(wt, "branch", "--show-current"); got != "newlane-main" {
			t.Fatalf("branch=%s", got)
		}
		if got, _ := os.ReadFile(seen); strings.TrimSpace(string(got)) != wt {
			t.Fatalf("codex not started in new worktree: %s", got)
		}
		if got, _ := os.ReadFile(registry); string(got) != live {
			t.Fatalf("source registry changed: %s", got)
		}
		if !strings.Contains(git(root, "worktree", "list", "--porcelain"), wt) {
			t.Fatal("new worktree is not registered")
		}
	})
	t.Run("worktree override", func(t *testing.T) {
		target := filepath.Join(root, "custom lane")
		code, _, log := run("custom", "base: "+base+"\nbranch: custom-main\nworktree: "+target+"\n")
		if code != 0 {
			t.Fatalf("exit=%d log=%s", code, log)
		}
		if got, _ := os.ReadFile(seen); strings.TrimSpace(string(got)) != target {
			t.Fatalf("override ignored: %s", got)
		}
	})
	t.Run("body metadata is task text", func(t *testing.T) {
		code, wt, log := run("body-fields", "base: "+base+"\nbranch: body-main\n\n- Task instructions:\nbranch: this is an example\ncontinue-run: also an example\n")
		if code != 0 {
			t.Fatalf("exit=%d log=%s", code, log)
		}
		info, err := os.Lstat(wt)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("not a new worktree: %v %v", info, err)
		}
		if got := git(wt, "branch", "--show-current"); got != "body-main" {
			t.Fatalf("body changed branch: %s", got)
		}
		if got := git(wt, "rev-parse", "HEAD"); got != base {
			t.Fatalf("body changed base: %s", got)
		}
		if got, _ := os.ReadFile(seen); strings.TrimSpace(string(got)) != wt {
			t.Fatalf("wrong codex worktree: %s", got)
		}
	})
	t.Run("explicit same run continuation", func(t *testing.T) {
		code, wt, log := run("continued", "continue-run: "+root+"\n")
		if code != 0 {
			t.Fatalf("exit=%d log=%s", code, log)
		}
		if target, err := os.Readlink(wt); err != nil || target != root {
			t.Fatalf("symlink=%s err=%v", target, err)
		}
		// A second continuation reuses the same link without replacing it.
		if code, _, log := run("continued", "continue-run: "+root+"\n"); code != 0 {
			t.Fatalf("repeat: exit=%d log=%s", code, log)
		}
	})
	for _, tc := range []struct{ lane, prompt, want string }{
		{"missing", "continue-run: " + filepath.Join(root, "absent") + "\n", "no such file"},
		{"refused", "base: " + base + "\nbranch: fixture\n", "already exists"},
		{"ambiguous", "base: " + base + "\nbranch: bad\ncontinue-run: " + root + "\n", "cannot combine"},
		{"no-mode", "Do the work.\n", "base: and branch:"},
		{"bad-base", "base: no-such-base\nbranch: bad-base-main\n", "git rev-parse"},
	} {
		t.Run(tc.lane, func(t *testing.T) {
			if err := os.Remove(seen); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			code, _, log := run(tc.lane, tc.prompt)
			if code == 0 || !strings.Contains(log, tc.want) {
				t.Fatalf("exit=%d want=%q log=%s", code, tc.want, log)
			}
			if _, err := os.Stat(seen); !os.IsNotExist(err) {
				t.Fatal("codex started after setup failed")
			}
		})
	}
}
