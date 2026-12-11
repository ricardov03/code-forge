package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1305DryRunRunsRepoHooks(t *testing.T) {
	for _, tc := range []struct {
		name, hooksPath, refuse string
		linked                  bool
	}{
		{name: "pre-commit-refuses", refuse: "pre-commit"},
		{name: "pre-push-refuses", refuse: "pre-push"},
		{name: "passing"},
		{name: "relative-hooks-path", hooksPath: ".custom-hooks"},
		{name: "absolute-hooks-path", hooksPath: "absolute"},
		{name: "linked-source", linked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, fixtureOpts{})
			branch := "main"
			if tc.linked {
				branch = "b1305-linked"
				linked := filepath.Join(f.dir, branch)
				f.git(f.repo, "worktree", "add", "-b", branch, linked, "HEAD")
				f.git(linked, "push", "origin", branch)
			}
			hooks := filepath.Join(f.repo, ".git", "hooks")
			if tc.hooksPath != "" {
				hooks = filepath.Join(f.repo, tc.hooksPath)
				configured := tc.hooksPath
				if configured == "absolute" {
					hooks = filepath.Join(f.dir, "b1305-hooks")
					configured = hooks
				}
				f.git(f.repo, "config", "core.hooksPath", configured)
			}
			log := filepath.Join(f.dir, "b1305-hooks.txt")
			for _, hook := range []string{"pre-commit", "pre-push"} {
				body := `#!/bin/sh
set -eu
# Code-forge defers in linked worktrees; require a foreground review here.
[ "$(git rev-parse --git-dir)" = "$(git rev-parse --git-common-dir)" ] || { echo 'unawaited deferred review' >&2; exit 1; }
`
				if hook == "pre-commit" {
					body += `git diff --cached --name-only | sort > "$B1305_HOOK_LOG.files"
git show :npm-shrinkwrap.json | grep -q '0.21.1'
git show :CHANGELOG.md | grep -q '## \[0.21.1\]'
echo pre-commit >> "$B1305_HOOK_LOG"
`
				} else {
					body += `test "$1" = origin
test "$2" = "$B1305_ORIGIN"
read local_ref local_sha remote_ref remote_sha
test "$local_ref" = "refs/heads/$B1305_BRANCH"
test "$local_sha" = "$(git rev-parse HEAD)"
test "$remote_ref" = "refs/heads/$B1305_BRANCH"
test "$remote_sha" = "$B1305_OLD_HEAD"
test "$(git log -1 --format=%s)" = 'Release v0.21.1'
git show HEAD:npm-shrinkwrap.json | grep -q '0.21.1'
echo pre-push >> "$B1305_HOOK_LOG"
`
				}
				if tc.refuse == hook {
					body += "echo 'B1305 " + hook + " lock-file refusal' >&2\nexit 1\n"
				}
				f.write(filepath.Join(hooks, hook), body)
				if err := os.Chmod(filepath.Join(hooks, hook), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			// Relative custom hooks are untracked; keep the preflight clean.
			if tc.hooksPath == ".custom-hooks" {
				f.write(filepath.Join(f.repo, ".git", "info", "exclude"), ".custom-hooks/\n")
			}
			if tc.linked {
				f.repo = filepath.Join(f.dir, branch)
			}
			head := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
			snapshot := func() string {
				state, _, _ := strings.Cut(f.state(), "--- fake log\n")
				return state + f.git(f.repo, "show-ref") + f.git(f.repo, "config", "--local", "--list") + f.git(f.repo, "worktree", "list", "--porcelain")
			}
			before := snapshot()
			args := []string{"release", "patch", "--dry-run", "--date", date}
			if tc.linked {
				args = append(args, "--allow-branch", branch)
			}
			r := f.runGo(parityCase{args: args, env: map[string]string{"B1305_HOOK_LOG": log, "B1305_ORIGIN": f.origin, "B1305_OLD_HEAD": head, "B1305_BRANCH": branch}})
			wantCode := 0
			if tc.refuse != "" {
				wantCode = 1
			}
			if r.code != wantCode || (tc.refuse != "" && !strings.Contains(r.stderr, "B1305 "+tc.refuse+" lock-file refusal")) {
				t.Fatalf("hook %s: exit=%d want=%d\nstdout=%s\nstderr=%s", tc.refuse, r.code, wantCode, r.stdout, r.stderr)
			}
			if tc.refuse == "" && !strings.Contains(r.stdout, "hooks: pre-commit passed, pre-push passed") {
				t.Fatalf("missing hook outcomes: %s", r.stdout)
			}
			got, err := os.ReadFile(log)
			want := "pre-commit\npre-push\n"
			if tc.refuse == "pre-commit" {
				want = "pre-commit\n"
			}
			if err != nil || string(got) != want {
				t.Fatalf("hook calls=%q err=%v want=%q", got, err, want)
			}
			files, err := os.ReadFile(log + ".files")
			wantFiles := ".claude-plugin/plugin.json\nCHANGELOG.md\nREADME.md\ndocs/step-by-step.md\nnpm-shrinkwrap.json\npackage.json\nskill/scripts/forge\n"
			if err != nil || string(files) != wantFiles {
				t.Fatalf("release index=%q err=%v want=%q", files, err, wantFiles)
			}
			after := snapshot()
			if after != before {
				t.Fatalf("dry run changed original repository:\n%s", firstDiff(before, after))
			}
			entries, err := os.ReadDir(f.env["TMPDIR"])
			if err != nil || len(entries) != 0 {
				t.Fatalf("throwaway worktree not cleaned: %v %v", entries, err)
			}
		})
	}
}
