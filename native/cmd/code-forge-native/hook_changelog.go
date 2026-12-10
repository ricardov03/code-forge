package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/releasecheck"
)

const hookChangelogUsage = "usage: code-forge hook check-changelog\n"

// Check the index without rewriting it or including unstaged edits. Refuse
// duplicates before block-worktree review skips, so fix-round commits cannot
// leave a second entry for the same block for the merge driver to reject.
func runHookChangelog(args []string) int {
	if len(args) == 1 && cliHelp(args[0]) {
		fmt.Fprint(safeStdout, hookChangelogUsage)
		return 0
	}
	if len(args) != 0 {
		fmt.Fprint(safeStderr, hookChangelogUsage)
		return 2
	}
	fail := func(err error) int { fmt.Fprintf(safeStderr, "hook: %v\n", err); return 1 }
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil {
		return fail(err)
	}
	// Partial commits supply a separate index; use the same selection as
	// staged review, while excluding unrelated inherited Git overrides.
	env := gitx.ChildEnv()
	if index := os.Getenv("GIT_INDEX_FILE"); index != "" {
		if !filepath.IsAbs(index) {
			index = filepath.Join(root, index)
		}
		env = append(env, "GIT_INDEX_FILE="+index)
	}
	changed, err := gitx.WithEnv(root, env, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z", "--", "CHANGELOG.md")
	if err != nil {
		return fail(err)
	}
	if changed == "" {
		return 0
	}
	text, err := gitx.WithEnv(root, env, "show", ":CHANGELOG.md")
	if err != nil {
		return fail(err)
	}
	if faults := releasecheck.ChangelogBlockDuplicates(text); len(faults) > 0 {
		return fail(fmt.Errorf("%s\nfix: merge each duplicate entry's text into its first entry under the first heading, remove the second entry, then run git add CHANGELOG.md and retry the commit", strings.Join(faults, "\n")))
	}
	// HEAD may not exist yet, or may not track a newly introduced changelog.
	old := ""
	exists, err := gitx.WithEnv(root, env, "ls-tree", "--name-only", "HEAD", "--", "CHANGELOG.md")
	if err != nil {
		if _, headErr := gitx.WithEnv(root, env, "rev-parse", "--verify", "HEAD"); headErr == nil {
			return fail(err)
		}
	} else if strings.TrimSpace(exists) != "" {
		old, err = gitx.WithEnv(root, env, "show", "HEAD:CHANGELOG.md")
		if err != nil {
			return fail(err)
		}
	}
	diff, err := gitx.WithEnv(root, env, "diff", "--cached", "-U0", "--", "CHANGELOG.md")
	if err != nil {
		return fail(err)
	}
	if faults := releasecheck.ChangelogReleasedFaults(old, text, diff, "HEAD"); len(faults) > 0 {
		return fail(fmt.Errorf("%s\nfix: put it under ## [Unreleased], then run git add CHANGELOG.md and retry the commit", strings.Join(faults, "\n")))
	}
	return 0
}
