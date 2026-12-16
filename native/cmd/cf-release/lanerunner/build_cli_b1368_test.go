package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1368LaneCLIBuildOnceNoDeadline(t *testing.T) {
	if os.Getenv("B1368_BUILD_PROBE") != "1" {
		// A fresh test process makes the count independent of test order.
		realGo, err := exec.LookPath("go")
		if err != nil {
			t.Fatal(err)
		}
		bin := t.TempDir()
		wrapper := "#!/bin/sh\nprintf '%s\\n' \"$4\" >> \"$B1368_BUILD_LOG\"\nexec \"$B1368_REAL_GO\" \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "go"), []byte(wrapper), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("B1368_BUILD_PROBE", "1")
		t.Setenv("B1368_REAL_GO", realGo)
		t.Setenv("B1368_BUILD_LOG", filepath.Join(bin, "builds"))
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		args := []string{"-test.run=^TestB1368LaneCLIBuildOnceNoDeadline$", "-test.v"}
		// Direct test binaries need their own test timeout. Leave the parent
		// headroom to collect the result; do not impose a build-only deadline.
		if deadline, ok := t.Deadline(); ok {
			remaining := time.Until(deadline)
			args = append(args, "-test.timeout="+(remaining-remaining/10).String())
		}
		cmd := exec.Command(os.Args[0], args...)
		stop := func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
		t.Cleanup(stop)
		defer stop()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build reuse probe: %v\n%s", err, out)
		} else {
			t.Logf("%s", out)
		}
		return
	}
	builds := func() []string {
		t.Helper()
		data, err := os.ReadFile(os.Getenv("B1368_BUILD_LOG"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
	// Exercise the real caller, so this also works against the pre-helper base.
	if !t.Run("first", TestB1160ContinueRunTranscriptClose) {
		return
	}
	first := builds()
	if len(first) != 1 {
		t.Fatalf("first call built %d CLIs, want 1: %q", len(first), first)
	}
	binary := first[0]
	if out, err := testexec.Command(t, binary, "internal", "version").CombinedOutput(); err != nil || !strings.Contains(string(out), `"goVersion":`) {
		t.Fatalf("built CLI is not working: %v: %s", err, out)
	}
	// A sentinel mtime detects a rebuild even on coarse timestamp filesystems.
	stamp := time.Unix(123456789, 0)
	if err := os.Chtimes(binary, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if !t.Run("second", TestB1160ContinueRunTranscriptClose) {
		return
	}
	second := builds()
	if len(second) != 1 || second[0] != binary {
		t.Fatalf("later call rebuilt CLI: got %d builds %q, want 1 at %q", len(second), second, binary)
	}
	info, err := os.Stat(binary)
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatalf("cached CLI mtime changed: stat=%v err=%v, want %s", info, err, stamp)
	}
	t.Log("CLI builds=1 across 2 calls; path and mtime reused")
}
