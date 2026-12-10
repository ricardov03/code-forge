package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestB1300GitProcess(t *testing.T) {
	if os.Getenv("B1300_GIT_PROCESS") != "1" {
		return
	}
	time.Sleep(2 * time.Second)
	_, _ = os.Stdout.WriteString("b1300 git completed\n")
	os.Exit(0)
}

func TestB1300GitCallerBudget(t *testing.T) {
	if CommandTimeout != 30*time.Second {
		t.Fatalf("ordinary default = %s, want 30s", CommandTimeout)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	stub := "#!/bin/sh\nexec '" + strings.ReplaceAll(self, "'", "'\\''") + "' -test.run '^TestB1300GitProcess$' -- \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("B1300_GIT_PROCESS", "1")
	old := CommandTimeout
	CommandTimeout = time.Second
	t.Cleanup(func() { CommandTimeout = old })
	t.Run("ordinary-call-still-capped", func(t *testing.T) {
		if out, err := Run(bin, "read-tree"); err == nil || out != "" {
			t.Fatalf("ordinary call beyond 1s must fail: %q %v", out, err)
		}
	})
	t.Run("caller-budget-survives-short-cap", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, err := RunContext(ctx, bin, "read-tree")
		if err != nil || out != "b1300 git completed\n" {
			t.Fatalf("caller budget must allow delayed output: %q %v", out, err)
		}
	})
	t.Run("caller-budget-still-capped", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		out, err := RunContext(ctx, bin, "read-tree")
		if err == nil || out != "" || ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("expired caller budget must fail: %q %v context=%v", out, err, ctx.Err())
		}
	})
}
