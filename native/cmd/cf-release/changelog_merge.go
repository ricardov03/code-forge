package main

import (
	"fmt"
	"regexp"
	"strings"
)

// changelogMergeMain checks the committed result, never the index or worktree.
// Compare each parent's new entries against the common base so released/history
// edits and entries already removed before the fork do not create false losses.
func changelogMergeMain(a *app, args []string, root string) int {
	fail := func(err error) int { a.err("changelog merge check: " + err.Error() + "\n"); return 2 }
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return fail(fmt.Errorf("usage: cf-release changelog-merge-check <merge-ref>"))
	}
	git := func(args ...string) (string, error) {
		r := spawn(root, append([]string{"git"}, args...), 0, gitChildEnv())
		if r.failed() || r.code != 0 {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), or(r.errMsg, strings.TrimSpace(r.stderr), "failed"))
		}
		return strings.TrimSpace(r.stdout), nil
	}
	ref, err := git("rev-parse", "--verify", args[0]+"^{commit}")
	if err != nil {
		return fail(err)
	}
	ancestry, err := git("rev-list", "--parents", "-n", "1", ref)
	if err != nil {
		return fail(err)
	}
	parents := strings.Fields(ancestry)[1:]
	if len(parents) < 2 {
		return fail(fmt.Errorf("%s has fewer than two parents", ref))
	}
	base, err := git(append([]string{"merge-base", "--octopus"}, parents...)...)
	if err != nil {
		return fail(err)
	}
	entries := func(ref string) ([]string, error) {
		text, err := git("show", ref+":CHANGELOG.md")
		if err != nil {
			return nil, err
		}
		var out []string
		for _, group := range unreleasedEntries(text) {
			out = append(out, group.entries...)
		}
		return out, nil
	}
	baseEntries, err := entries(base)
	if err != nil {
		return fail(err)
	}
	merged, err := entries(ref)
	if err != nil {
		return fail(err)
	}
	old, kept, ids := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, entry := range baseEntries {
		old[entry] = true
	}
	for _, entry := range merged {
		kept[entry] = true
		if id := changelogMergeBlockID(entry); id != "" && !old[entry] {
			ids[id] = true
		}
	}
	lost := false
	for i, parent := range parents {
		added, err := entries(parent)
		if err != nil {
			return fail(err)
		}
		for _, entry := range added {
			if old[entry] || kept[entry] {
				continue
			}
			if id := changelogMergeBlockID(entry); id != "" && ids[id] {
				continue
			}
			a.err(fmt.Sprintf("LOST from parent %d %s: - %s\n", i+1, parent, entry))
			lost = true
		}
	}
	if lost {
		return 2
	}
	a.out("changelog merge check: every parent's new [Unreleased] entry survives\n")
	return 0
}

// Match the entry's block attribution at either edge, as the release duplicate
// check does; mentioning another block in prose does not preserve its entry.
var changelogMergeIDPrefix = regexp.MustCompile("^(?:\\*\\*|`)?(B[0-9]+[a-z]?)\\b")
var changelogMergeIDSuffix = regexp.MustCompile("(?:\\((B[0-9]+[a-z]?)\\)|\\b(B[0-9]+[a-z]?))\\.?\\s*$")

func changelogMergeBlockID(entry string) string {
	if m := changelogMergeIDPrefix.FindStringSubmatch(entry); m != nil {
		return m[1]
	}
	if m := changelogMergeIDSuffix.FindStringSubmatch(entry); m != nil {
		return or(m[1], m[2])
	}
	return ""
}
