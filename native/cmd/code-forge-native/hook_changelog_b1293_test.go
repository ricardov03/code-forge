package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const b1293Log = "# Changelog\n\n## [Unreleased]\n\n### Fixed\n\n- Pending fix (B2).\n\n## [1.0.0] — 2026-01-01\n\n### Added\n\n- First release (B1).\n\n## [0.9.0] — 2025-12-01\n\n### Added\n\n- Older release (B0).\n"

func TestB1293RefusesLineUnderReleasedHeading(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"add", "- First release (B1).", "- First release (B1).\n- Late fix (B3)."},
		{"change", "- First release (B1).", "- Changed history (B1)."},
		{"older version", "- Older release (B0).", "- Older release (B0).\n- Late fix (B3)."},
		{"extra entry during release", "### Fixed\n\n- Pending fix (B2).", "## [1.0.1] — 2026-02-01\n\n### Fixed\n\n- Pending fix (B2).\n- Late fix (B3)."},
		{"copy pending entry", "- First release (B1).", "- First release (B1).\n- Pending fix (B2)."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := b1077Setup(t)
			file := filepath.Join(f.repo, "CHANGELOG.md")
			b460Write(t, file, b1293Log)
			f.mustGit(t, f.repo, "add", "CHANGELOG.md")
			f.mustGit(t, f.repo, "commit", "-qm", "base changelog")
			f.cf(t, "hook", "install", "--changelog-only")
			head := f.mustGit(t, f.repo, "rev-parse", "HEAD")
			bad := strings.Replace(b1293Log, tc.before, tc.after, 1)
			b460Write(t, file, bad)
			f.mustGit(t, f.repo, "add", "CHANGELOG.md")
			index := f.mustGit(t, f.repo, "write-tree")
			// A repaired worktree cannot conceal invalid staged history.
			b460Write(t, file, b1293Log)
			want := tc.after[strings.LastIndex(tc.after, "\n")+1:]
			line := 0
			for i, l := range strings.Split(bad, "\n") {
				if l == want {
					line = i + 1
				}
			}
			for _, args := range [][]string{{"hook", "check-changelog"}, nil} {
				var code int
				var out string
				if args != nil {
					code, out = f.call(t, f.repo, args...)
				} else {
					code, out = f.git(t, f.repo, "commit", "-qm", "bad history")
				}
				if code != 1 || !strings.Contains(out, fmt.Sprintf("CHANGELOG.md line %d", line)) || !strings.Contains(out, want) || !strings.Contains(out, "put it under ## [Unreleased]") {
					t.Fatalf("released history must refuse with line and fix: exit=%d %s", code, out)
				}
			}
			if f.mustGit(t, f.repo, "rev-parse", "HEAD") != head || f.mustGit(t, f.repo, "write-tree") != index {
				t.Fatal("refusal changed HEAD or index")
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != b1293Log {
				t.Fatalf("worktree changed: %q %v", got, err)
			}
			// A good index passes even with bad unstaged bytes; --only must check its temporary index.
			f.mustGit(t, f.repo, "add", "CHANGELOG.md")
			b460Write(t, file, bad)
			f.cf(t, "hook", "check-changelog")
			if code, out := f.git(t, f.repo, "commit", "--only", "CHANGELOG.md", "-qm", "bad partial history"); code != 1 || !strings.Contains(out, want) {
				t.Fatalf("partial commit: %d %s", code, out)
			}
		})
	}
}

func TestB1293ReleaseMovePasses(t *testing.T) {
	f := b1077Setup(t)
	file := filepath.Join(f.repo, "CHANGELOG.md")
	const links = "\n[Unreleased]: https://example.invalid/compare/v1.0.0...HEAD\n"
	b460Write(t, file, b1293Log+links)
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	f.mustGit(t, f.repo, "commit", "-qm", "base changelog")
	f.cf(t, "hook", "install", "--changelog-only")
	// The release tool inserts a new version heading, preserves the section body and updates links.
	released := strings.Replace(b1293Log+links, "## [Unreleased]\n", "## [Unreleased]\n\n## [1.0.1] — 2026-02-01\n", 1)
	released = strings.Replace(released, links, "\n[Unreleased]: https://example.invalid/compare/v1.0.1...HEAD\n[1.0.1]: https://example.invalid/compare/v1.0.0...v1.0.1\n", 1)
	b460Write(t, file, released)
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	f.cf(t, "hook", "check-changelog")
	f.mustGit(t, f.repo, "commit", "-qm", "release 1.0.1")
	if got := f.mustGit(t, f.repo, "show", "HEAD:CHANGELOG.md"); got != strings.TrimSpace(released) {
		t.Fatalf("release bytes: %q", got)
	}
	stamped := strings.Replace(released, "## [Unreleased]\n", "## [Unreleased]\n\n### Fixed\n\n- Document the release (B3).\n", 1)
	b460Write(t, file, stamped)
	f.mustGit(t, f.repo, "add", "CHANGELOG.md")
	f.mustGit(t, f.repo, "commit", "-qm", "stamp docs under Unreleased")
}
