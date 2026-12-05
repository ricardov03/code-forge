package contextpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B1221: a block worktree (the review root) lacks a git-ignored context
// file; the digest reads it from the run's working tree, and refuses with
// the true reason when that copy is not a regular file inside it.
func TestB1221ReviewDigestFallsBackToWorkingTree(t *testing.T) {
	const rel = ".claude/plans/blocks/coder-rules.md"
	cfg := map[string]any{"context": map[string]any{"rules": []any{rel}}}
	setup := func(t *testing.T) (worktree, workspace, outside string) {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		worktree, workspace, outside = filepath.Join(dir, "wt"), filepath.Join(dir, "repo"), filepath.Join(dir, "outside")
		for _, d := range []string{worktree, workspace, filepath.Join(outside, "plans", "blocks")} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	write := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("an ignored file absent from the worktree comes from the working tree", func(t *testing.T) {
		wt, ws, _ := setup(t)
		write(t, filepath.Join(ws, rel), "keep functions short\n")
		got, err := ReviewDigestIn(wt, ws, cfg, nil)
		if err != nil || got != "keep functions short" {
			t.Fatalf("digest = %q, %v", got, err)
		}
		if _, err := ReviewDigest(wt, cfg, nil); err == nil || !strings.Contains(err.Error(), `"`+rel+`" does not exist`) {
			t.Fatalf("without a workspace the worktree alone is read: %v", err)
		}
	})
	t.Run("a file the worktree holds is read from the worktree", func(t *testing.T) {
		wt, ws, _ := setup(t)
		write(t, filepath.Join(wt, rel), "BASE COPY\n")
		write(t, filepath.Join(ws, rel), "WORKING COPY\n")
		if got, err := ReviewDigestIn(wt, ws, cfg, nil); err != nil || got != "BASE COPY" {
			t.Fatalf("digest = %q, %v", got, err)
		}
	})
	t.Run("a folder symlinked outside the repository is refused with the reason", func(t *testing.T) {
		wt, ws, outside := setup(t)
		write(t, filepath.Join(outside, "plans", "blocks", "coder-rules.md"), "OUTSIDE\n")
		if err := os.Symlink(outside, filepath.Join(ws, ".claude")); err != nil {
			t.Fatal(err)
		}
		_, err := ReviewDigestIn(wt, ws, cfg, nil)
		if err == nil || err.Error() != `context.rules: "`+rel+`" leads outside the repository` {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a final symlink is refused as a symlink", func(t *testing.T) {
		wt, ws, _ := setup(t)
		write(t, filepath.Join(ws, "real-rules.md"), "REAL\n")
		write(t, filepath.Join(ws, ".claude/plans/blocks/keep"), "")
		if err := os.Symlink("../../../real-rules.md", filepath.Join(ws, rel)); err != nil {
			t.Fatal(err)
		}
		_, err := ReviewDigestIn(wt, ws, cfg, nil)
		if err == nil || err.Error() != `context.rules: "`+rel+`" is a symlink` {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing everywhere still does not exist", func(t *testing.T) {
		wt, ws, _ := setup(t)
		_, err := ReviewDigestIn(wt, ws, cfg, nil)
		if err == nil || err.Error() != `context.rules: "`+rel+`" does not exist` {
			t.Fatalf("err = %v", err)
		}
	})
}
