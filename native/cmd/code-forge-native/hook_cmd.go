package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/refguard"
)

const hookUsage = "usage: code-forge hook install [--force] [--max <seconds>]\n       code-forge hook check-changelog\n"
const hookTag = "# code-forge staged review (B1077)"
const hookDefaultMaxSeconds = "60"

func init() {
	routes["hook"] = runHookVerb
	helpCommands = append(helpCommands,
		helpEntry{name: "hook check-changelog", summary: "Check staged changelog block entries"},
		helpEntry{name: "hook", summary: "Manage local commit review hooks", namespace: true},
		helpEntry{name: "hook install", summary: "Install staged review before human commits", options: []helpOption{{"--force", "Replace a foreign pre-commit hook"}, {"--max <seconds>", "Review wait in seconds (default " + hookDefaultMaxSeconds + ")"}}},
	)
	helpRefs["hook"] = helpRef{when: "Set up optional review for commits made outside block worktrees.", related: []string{"hook install", "review"}, examples: []helpRefExample{helpRefEx("none", "hook --help")}}
	helpRefs["hook install"] = helpRef{when: "Install from the repository checkout; foreign hooks require explicit replacement.", related: []string{"hook", "review"}, defaults: map[string]string{"--max": hookDefaultMaxSeconds}, flags: map[string]string{"--force": "Replace a foreign pre-commit hook without chaining or backing it up.", "--max": "Review wait in seconds; default " + hookDefaultMaxSeconds + ". Timeout refuses the commit."}, examples: []helpRefExample{helpRefEx("none", "hook install --help")}}
	helpRefs["hook check-changelog"] = helpRef{when: "Refuse duplicate block entries in the staged Unreleased changelog before commit, including block worktrees.", related: []string{"hook install"}, examples: []helpRefExample{helpRefEx("none", "hook check-changelog --help")}}
	ref := helpRefs["review"]
	if ref.flags == nil {
		ref.flags = map[string]string{}
	}
	ref.flags["--staged"] = "Review an isolated snapshot of the index, with no unstaged file edits; skip block worktrees."
	helpRefs["review"] = ref
}
func hookQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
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
	if args[0] != "install" {
		return fail(2, strings.TrimSpace(hookUsage))
	}
	p, bad := cliParseFlags(args[1:], cliSpec{values: []string{"max"}, booleans: []string{"force", "help"}})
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
	if value, ok := p.values["max"]; ok {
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
	target := filepath.Join(hooks, "pre-commit")
	old, err := os.ReadFile(target)
	if err != nil && !os.IsNotExist(err) {
		return fail(1, err.Error())
	}
	if err == nil && !strings.Contains(string(old), hookTag) && !p.booleans["force"] {
		return fail(1, "foreign pre-commit hook exists; use --force to replace it")
	}
	binary, err := os.Executable()
	if err != nil {
		return fail(1, err.Error())
	}
	binary, err = filepath.EvalSymlinks(binary)
	if err != nil {
		return fail(1, err.Error())
	}
	script := "#!/bin/sh\n" + hookTag + "\nunset CODE_FORGE_RUN_ID\n" + hookQuote(binary) + " hook check-changelog || exit $?\n" + `# Blocks have their own review gate; do not launch a reviewer here.
marker=$(git rev-parse --git-path code-forge-guard.conf) || exit 1
[ ! -f "$marker" ] || exit 0
branch=$(git symbolic-ref --quiet --short HEAD) || branch=
case "$branch" in forge/*) exit 0 ;; esac
unset CODE_FORGE_RUN_ID
exec ` + hookQuote(binary) + " review --staged --max " + max + "\n"
	if err = os.MkdirAll(hooks, 0755); err != nil {
		return fail(1, err.Error())
	}
	// Rename replaces a foreign symlink itself instead of following it.
	tmp, err := os.CreateTemp(hooks, ".code-forge-pre-commit-")
	if err != nil {
		return fail(1, err.Error())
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
	if err != nil {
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
	fmt.Fprintln(safeStdout, "installed pre-commit: "+target)
	return 0
}
