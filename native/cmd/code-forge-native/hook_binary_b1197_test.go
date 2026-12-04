package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestB1197HookSurvivesAMovedBinary: the hook pinned the installing binary's
// absolute path (an nvm path); after a reinstall at a new path every commit
// failed with exit 127. The hook now falls back to code-forge on PATH, and
// without one it refuses with the fix instead of 127.
func TestB1197HookSurvivesAMovedBinary(t *testing.T) {
	f := b1077Setup(t)
	old := b553Binary(t)
	if code, text := b1197Install(t, f, old); code != 0 {
		t.Fatalf("install: %d %s", code, text)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	f.mustGit(t, f.repo, "add", "src/a.txt")
	before := f.mustGit(t, f.repo, "rev-parse", "HEAD")

	code, text := f.git(t, f.repo, "commit", "-qm", "binary gone")
	if code == 0 || code == 127 || !strings.Contains(text, "code-forge hook install") || !strings.Contains(text, old) {
		t.Fatalf("a gone binary must refuse with the fix (not 127): %d\n%s", code, text)
	}
	if after := f.mustGit(t, f.repo, "rev-parse", "HEAD"); after != before {
		t.Fatalf("refused hook moved HEAD")
	}

	// A reinstall at a new path puts code-forge on PATH: the hook uses it.
	if err := os.Symlink(f.binary, filepath.Join(f.bin, "code-forge")); err != nil {
		t.Fatal(err)
	}
	code, text = f.git(t, f.repo, "commit", "-qm", "binary on PATH")
	if code != 0 || !strings.Contains(text, "using "+filepath.Join(f.bin, "code-forge")) {
		t.Fatalf("hook did not fall back to code-forge on PATH: %d\n%s", code, text)
	}
	if after := f.mustGit(t, f.repo, "rev-parse", "HEAD"); after == before {
		t.Fatalf("commit did not land")
	}
}

func b1197Install(t *testing.T, f b1077Fixture, binary string, args ...string) (int, string) {
	t.Helper()
	code, out, errs := b969Exec(t, f.repo, f.env, append([]string{binary, "hook", "install"}, args...)...)
	return code, out + errs
}
