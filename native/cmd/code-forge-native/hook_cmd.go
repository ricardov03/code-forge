package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/refguard"
)

const hookUsage = "usage: code-forge hook install [--force] [--max <seconds> | --changelog-only]\n       code-forge hook install --pre-push [--force] [--max <seconds>]\n       code-forge hook check-changelog\n       code-forge hook skips on\n"
const hookTag = "# code-forge staged review (B1077)"
const hookDefaultMaxSeconds = "300"

func init() {
	routes["hook"] = runHookVerb
	helpCommands = append(helpCommands,
		helpEntry{name: "hook check-changelog", summary: "Check staged changelog block entries"},
		helpEntry{name: "hook", summary: "Manage local commit review hooks", namespace: true},
		helpEntry{name: "hook skips on", summary: "Turn proof skips back on after an audit escape", owner: true},
		helpEntry{name: "hook install", summary: "Install staged review before human commits", options: []helpOption{{"--force", "Replace a foreign pre-commit hook (with --pre-push: a foreign pre-push hook)"}, {"--max <seconds>", "Review wait in seconds (default " + hookDefaultMaxSeconds + ")"}, {"--changelog-only", "Install only the changelog check, no staged review"}, {"--pre-push", "Install the push gate (pre-push) instead of the pre-commit hook"}}},
	)
	helpRefs["hook"] = helpRef{when: "Set up optional review for commits made outside block worktrees.", related: []string{"hook install", "review"}, examples: []helpRefExample{helpRefEx("none", "hook --help")}}
	helpRefs["hook install"] = helpRef{when: "Install from the repository checkout; foreign hooks require explicit replacement.", related: []string{"hook", "review"}, defaults: map[string]string{"--max": hookDefaultMaxSeconds}, flags: map[string]string{"--force": "Replace a foreign pre-commit hook without chaining or backing it up.", "--max": "Review wait in seconds; default " + hookDefaultMaxSeconds + ". Timeout refuses the commit.", "--changelog-only": "Install only the staged CHANGELOG.md block-id check (no model, no cost); cannot be combined with --max.", "--pre-push": "Install the pre-push push gate (B1237) next to the pre-commit hook, which stays unchanged; --force replaces a foreign pre-push hook; cannot be combined with --changelog-only."}, examples: []helpRefExample{helpRefEx("none", "hook install --help")}}
	helpRefs["hook skips on"] = helpRef{when: "Owner only, at a terminal with no active autopilot grant on a run of this repository: after fixing the files a skip audit escape named, sign the proof-skip state on for every escape. Agents never run it.", related: []string{"hook install", "review", "status", "doctor"}, examples: []helpRefExample{helpRefEx("none", "hook skips on --help")}}
	helpRefs["hook check-changelog"] = helpRef{when: "Refuse duplicate block entries in the staged Unreleased changelog before commit, including block worktrees.", related: []string{"hook install"}, examples: []helpRefExample{helpRefEx("none", "hook check-changelog --help")}}
	ref := helpRefs["review"]
	if ref.flags == nil {
		ref.flags = map[string]string{}
	}
	ref.flags["--staged"] = "Review an isolated snapshot of the index, with no unstaged file edits; skip block worktrees."
	helpRefs["review"] = ref
}
func hookQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// hookResolve finds the binary when the hook runs (B1197): the pinned path,
// else code-forge on PATH (an npm or nvm reinstall moved it), else a clear
// refusal that says how to fix it, never a bare exit 127.
func hookResolve(binary string) string {
	pinned := hookQuote(binary)
	return "cf=" + pinned + `
if [ ! -x "$cf" ]; then
  cf=$(command -v code-forge 2>/dev/null) || cf=
  if [ -z "$cf" ]; then
    echo "code-forge pre-commit: the code-forge binary this hook was installed with is gone: "` + pinned + `" (moved or reinstalled), and code-forge is not on PATH. Run: code-forge hook install" >&2
    exit 1
  fi
  echo "code-forge pre-commit: "` + pinned + `" is gone; using $cf. Run code-forge hook install to pin it again." >&2
fi
`
}

// hookScript is the installed pre-commit; an empty max installs only the
// changelog check (B1198).
func hookScript(binary, max string) string {
	script := "#!/bin/sh\n" + hookTag + "\nunset CODE_FORGE_RUN_ID\n" + hookResolve(binary)
	if max == "" {
		return script + "# changelog check only (hook install --changelog-only)\nexec \"$cf\" hook check-changelog\n"
	}
	return script + `"$cf" hook check-changelog || exit $?
# Blocks have their own review gate; do not launch a reviewer here.
marker=$(git rev-parse --git-path code-forge-guard.conf) || exit 1
[ ! -f "$marker" ] || exit 0
branch=$(git symbolic-ref --quiet --short HEAD) || branch=
case "$branch" in forge/*) exit 0 ;; esac
unset CODE_FORGE_RUN_ID
# B1238: a linked worktree defers the model review to the background.
exec "$cf" hook pre-commit --max ` + max + "\n"
}

// hookWriteScript atomically replaces the hook itself, including a symlink.
func hookWriteScript(target, script string) error {
	hooks := filepath.Dir(target)
	if err := os.MkdirAll(hooks, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(hooks, ".code-forge-"+filepath.Base(target)+"-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(script); err == nil {
		err = tmp.Chmod(0755)
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	return err
}

func hookGitPath(root string, args ...string) (string, error) {
	out, err := gitx.Run(root, append([]string{"rev-parse"}, args...)...)
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	return filepath.Clean(path), nil
}
func hookBlockWorktree(root string) bool {
	path, err := hookGitPath(root, "--git-path", refguard.MarkerName)
	if err == nil {
		if _, err = os.Stat(path); err == nil {
			return true
		}
	}
	// Guard installation may be unavailable. The default block branch still
	// identifies a block checkout without trusting an inherited run-id variable.
	branch, err := gitx.Run(root, "symbolic-ref", "--quiet", "--short", "HEAD")
	return err == nil && strings.HasPrefix(strings.TrimSpace(branch), "forge/")
}
func hookAuditDir(root string) (string, error) {
	common, err := hookGitPath(root, "--git-common-dir")
	return filepath.Join(common, "code-forge-hook"), err
}
func runHookVerb(args []string) int {
	fail := func(code int, message string) int {
		fmt.Fprintln(safeStderr, "hook: "+message)
		if code == 2 && message != strings.TrimSpace(hookUsage) {
			fmt.Fprint(safeStderr, hookUsage)
		}
		return code
	}
	if len(args) == 0 {
		return fail(2, strings.TrimSpace(hookUsage))
	}
	if cliHelp(args[0]) {
		fmt.Fprint(safeStdout, hookUsage)
		return 0
	}
	if args[0] == "check-changelog" {
		return runHookChangelog(args[1:])
	}
	if args[0] == "pre-push" {
		return runHookPrePush(args[1:])
	}
	if args[0] == "pre-commit" {
		return runHookPreCommit(args[1:]) // B1238
	}
	if args[0] == "skips" {
		return runHookSkips(args[1:]) // B1381
	}
	if args[0] == "deferred-review" {
		return runHookDeferredReview(args[1:]) // B1238
	}
	if args[0] != "install" {
		return fail(2, strings.TrimSpace(hookUsage))
	}
	p, bad := cliParseFlags(args[1:], cliSpec{values: []string{"max"}, booleans: []string{"force", "help", "changelog-only", "pre-push"}})
	if bad != "" {
		return fail(2, bad)
	}
	if p.booleans["help"] {
		fmt.Fprint(safeStdout, hookUsage)
		return 0
	}
	if len(p.positionals) > 0 {
		return fail(2, "unexpected argument "+reviewQuote(p.positionals[0]))
	}
	max := hookDefaultMaxSeconds
	prePush := p.booleans["pre-push"]
	if prePush && p.booleans["changelog-only"] {
		return fail(2, "cannot combine --pre-push with --changelog-only")
	}
	if p.booleans["changelog-only"] {
		if _, ok := p.values["max"]; ok {
			return fail(2, "cannot combine --changelog-only with --max")
		}
		max = ""
	} else if value, ok := p.values["max"]; ok {
		if !reviewMaxRe.MatchString(value) {
			return fail(2, "--max must be whole seconds")
		}
		max = strings.TrimSuffix(value, "s")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(1, err.Error())
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil {
		return fail(2, "not inside a git repository")
	}
	if hookBlockWorktree(root) {
		return fail(1, "install from the repository checkout outside a block worktree")
	}
	hooks, err := refguard.HooksDir(root)
	if err != nil {
		return fail(1, err.Error())
	}
	name, tag := "pre-commit", hookTag
	if prePush {
		name, tag = "pre-push", hookPushTag
	}
	target := filepath.Join(hooks, name)
	old, err := os.ReadFile(target)
	if err != nil && !os.IsNotExist(err) {
		return fail(1, err.Error())
	}
	if err == nil && !strings.Contains(string(old), tag) && !p.booleans["force"] {
		return fail(1, "foreign "+name+" hook exists; use --force to replace it")
	}
	binary, err := os.Executable()
	if err != nil {
		return fail(1, err.Error())
	}
	binary, err = filepath.EvalSymlinks(binary)
	if err != nil {
		return fail(1, err.Error())
	}
	script := hookScript(binary, max)
	if prePush {
		script = hookPushScript(binary, max)
	}
	if err = hookWriteScript(target, script); err != nil {
		return fail(1, err.Error())
	}
	audit, err := hookAuditDir(root)
	if err != nil {
		return fail(1, err.Error())
	}
	if err = os.MkdirAll(audit, 0700); err != nil {
		return fail(1, err.Error())
	}
	checkpoint := filepath.Join(audit, "last-run")
	if _, err = os.Stat(checkpoint); os.IsNotExist(err) {
		head := reviewCommitOf("HEAD", root)
		if err = os.WriteFile(checkpoint, []byte(head+"\n"), 0600); err != nil {
			return fail(1, err.Error())
		}
	}
	if prePush {
		fmt.Fprintln(safeStdout, "installed pre-push: "+target)
		return 0
	}
	if max == "" {
		fmt.Fprintln(safeStdout, "installed pre-commit (changelog check only): "+target)
		return 0
	}
	fmt.Fprintln(safeStdout, "installed pre-commit: "+target)
	return 0
}
