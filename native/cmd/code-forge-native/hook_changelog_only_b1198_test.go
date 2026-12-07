package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestB1198HookChangelogOnly: `hook install --changelog-only` installs the
// changelog check without the staged review: no reviewer runs, a duplicate
// block id still refuses, and --max cannot be combined with it.
func TestB1198HookChangelogOnly(t *testing.T) {
	f := b1077Setup(t)
	if code, text := f.call(t, f.repo, "hook", "install", "--changelog-only", "--max", "30"); code != 2 || !strings.Contains(text, "cannot combine --changelog-only with --max") {
		t.Fatalf("--changelog-only --max: %d %s", code, text)
	}
	if out := f.cf(t, "hook", "install", "--changelog-only"); !strings.Contains(out, "changelog check only") {
		t.Fatalf("install output: %s", out)
	}
	marker := filepath.Join(f.dir, "b1198-reviewer-called")
	f.reviewer(t, "#!/bin/sh\necho called > '"+marker+"'\nexit 9\n")
	f.mustGit(t, f.repo, "add", "src/a.txt")
	if code, text := f.git(t, f.repo, "commit", "-qm", "no review"); code != 0 {
		t.Fatalf("changelog-only hook refused a plain commit: %s", text)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("changelog-only hook ran a reviewer: %v", err)
	}
	const dup = "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- One (B7).\n\n### Fixed\n\n- Two (B7).\n"
	b460Write(t, filepath.Join(f.repo, "CHANGELOG.md"), dup)
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	if code, text := f.git(t, f.repo, "commit", "-qm", "dup"); code == 0 || !strings.Contains(text, "duplicate block B7") {
		t.Fatalf("changelog-only hook let a duplicate through: %d %s", code, text)
	}
	// A plain reinstall turns the staged review back on; since B1238 the hook
	// runs it through `hook pre-commit` (the changelog-only hook does not).
	f.cf(t, "hook", "install")
	script, err := os.ReadFile(filepath.Join(f.repo, ".git", "hooks", "pre-commit"))
	if err != nil || !strings.Contains(string(script), "hook pre-commit") {
		t.Fatalf("reinstall without --changelog-only: %s %v", script, err)
	}
}
