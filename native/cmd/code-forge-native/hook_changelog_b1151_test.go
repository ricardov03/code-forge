package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1151HookRefusesDuplicateBlockEntries(t *testing.T) {
	f := b1077Setup(t)
	f.cf(t, "hook", "install")
	// Changelog checks must also run in block branches, before review skips.
	f.mustGit(t, f.repo, "branch", "-m", "forge/B1151")
	const first = "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- Add lane limits (B1133).\n"
	const duplicate = first + "\n### Fixed\n\n- Keep lane pin help complete (B1133).\n"
	const combined = "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- Add lane limits and keep lane pin help complete (B1133).\n"
	file := filepath.Join(f.repo, "CHANGELOG.md")
	b460Write(t, file, first)
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	f.mustGit(t, f.repo, "commit", "-qm", "B1133: add limits")
	head := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	b460Write(t, file, duplicate)
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	// A repaired worktree must not conceal a duplicate in the index.
	b460Write(t, file, combined)
	index := f.mustGit(t, f.repo, "write-tree")
	code, text := f.git(t, f.repo, "commit", "-qm", "B1133: repair help")
	if code == 0 || !strings.Contains(text, "duplicate block B1133") || !strings.Contains(text, "first at line 7") || !strings.Contains(text, "git add CHANGELOG.md") {
		t.Fatalf("duplicate commit must refuse with exact fix: %d %s", code, text)
	}
	if got := f.mustGit(t, f.repo, "rev-parse", "HEAD"); got != head {
		t.Fatalf("refusal moved HEAD: %s != %s", got, head)
	}
	if got := f.mustGit(t, f.repo, "write-tree"); got != index {
		t.Fatalf("refusal changed index: %s != %s", got, index)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != combined {
		t.Fatalf("refusal changed worktree: %q %v", got, err)
	}
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	// Unstaged duplicate text must not block a clean staged repair.
	b460Write(t, file, duplicate)
	f.mustGit(t, f.repo, "commit", "-qm", "B1133: combine help fix into first entry")
	if got := f.mustGit(t, f.repo, "show", "HEAD:CHANGELOG.md"); got != strings.TrimSpace(combined) {
		t.Fatalf("committed wrong bytes: %q", got)
	}
	// Git --only uses a temporary index populated from the worktree. The
	// ordinary index is clean here and must not conceal that duplicate.
	head = f.mustGit(t, f.repo, "rev-parse", "HEAD")
	code, text = f.git(t, f.repo, "commit", "--only", "CHANGELOG.md", "-qm", "B1133: partial duplicate")
	if code == 0 || !strings.Contains(text, "duplicate block B1133") {
		t.Fatalf("partial duplicate commit escaped: %d %s", code, text)
	}
	if got := f.mustGit(t, f.repo, "rev-parse", "HEAD"); got != head {
		t.Fatalf("partial refusal moved HEAD: %s != %s", got, head)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != duplicate {
		t.Fatalf("success changed unstaged bytes: %q %v", got, err)
	}
}
