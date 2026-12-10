package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
)

// The wrapper execs this test process so cancellation kills the delay itself,
// without leaving a shell's sleep child behind.
func TestB1300GitHelper(t *testing.T) {
	if os.Getenv("B1300_GIT_HELPER") != "1" {
		return
	}
	args := os.Args
	for len(args) > 0 && args[0] != "--" {
		args = args[1:]
	}
	if len(args) < 2 {
		os.Exit(2)
	}
	args = args[1:]
	if args[0] == os.Getenv("B1300_SLOW_VERB") {
		time.Sleep(4 * time.Second)
	}
	real := os.Getenv("B1300_REAL_GIT")
	if err := syscall.Exec(real, append([]string{real}, args...), os.Environ()); err != nil {
		os.Exit(3)
	}
}

func b1300SnapshotFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	g := func(args ...string) string {
		t.Helper()
		out, err := gitx.Run(root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	g("init", "-qb", "main")
	b460Write(t, filepath.Join(root, "b1300.txt"), "staged snapshot bytes\n")
	g("add", "b1300.txt")
	g("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "base")
	tree := g("write-tree")
	b1300SlowGit(t)
	return root, tree
}

func b1300SlowGit(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	b460Write(t, filepath.Join(bin, "git"), "#!/bin/sh\nexec '"+strings.ReplaceAll(self, "'", "'\\''")+"' -test.run '^TestB1300GitHelper$' -- \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("B1300_GIT_HELPER", "1")
	t.Setenv("B1300_REAL_GIT", real)
}

func TestB1300SlowSnapshotGitSurvives(t *testing.T) {
	t.Run("staged-review", func(t *testing.T) {
		f := b1234Setup(t)
		f.stage(t, "src/a.txt", b1234Staged)
		b1300SlowGit(t)
		t.Setenv("B1300_SLOW_VERB", "read-tree")
		f.env = append(f.env, "PATH="+f.bin+string(os.PathListSeparator)+os.Getenv("PATH"), "B1300_GIT_HELPER=1", "B1300_REAL_GIT="+os.Getenv("B1300_REAL_GIT"), "B1300_SLOW_VERB=read-tree")
		old := gitx.CommandTimeout
		gitx.CommandTimeout = 3 * time.Second
		t.Cleanup(func() { gitx.CommandTimeout = old })
		code, text := b1234InProcess(t, f, "")
		if code != 0 || !strings.Contains(text, `"ok":true`) || f.reviewed(t, "src/a.txt") != 1 {
			t.Fatalf("staged review must pass despite snapshot exceeding ordinary 3s cap: exit=%d\n%s", code, text)
		}
	})
	for _, verb := range []string{"clone", "read-tree"} {
		t.Run(verb, func(t *testing.T) {
			root, tree := b1300SnapshotFixture(t)
			t.Setenv("B1300_SLOW_VERB", verb)
			old := gitx.CommandTimeout
			gitx.CommandTimeout = 3 * time.Second
			t.Cleanup(func() { gitx.CommandTimeout = old })
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			snapshot := filepath.Join(t.TempDir(), "repo")
			start := time.Now()
			if err := stagedSnapshot(ctx, root, snapshot, tree); err != nil {
				t.Fatalf("snapshot within 15s budget must survive ordinary 3s cap: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(snapshot, "b1300.txt"))
			if err != nil || string(got) != "staged snapshot bytes\n" {
				t.Fatalf("snapshot bytes = %q, %v", got, err)
			}
			t.Logf("%s snapshot completed in %s; delay=4s ordinary cap=3s budget=15s", verb, time.Since(start))
		})
	}
}

func TestB1300SnapshotBudgetFailsClosed(t *testing.T) {
	root, tree := b1300SnapshotFixture(t)
	t.Setenv("B1300_SLOW_VERB", "read-tree")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	err := stagedSnapshot(ctx, root, filepath.Join(t.TempDir(), "repo"), tree)
	if err == nil || ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("expired snapshot budget must refuse: err=%v context=%v", err, ctx.Err())
	}
	t.Logf("snapshot refused in %s with 1s budget", time.Since(start))
}
