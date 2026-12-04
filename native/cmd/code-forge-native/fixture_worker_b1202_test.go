package main

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/procguard"
)

// TestB1202Sleeper is the body of a sibling process of this test binary.
func TestB1202Sleeper(t *testing.T) {
	if os.Getenv("B1202_SLEEPER") == "1" {
		time.Sleep(30 * time.Second)
	}
}

// b1202Sibling starts this test binary through a shell that exits at once, so
// init adopts it: it runs the same binary but does not descend from this
// test, like a parallel cf-gotest shard. extra is added to its env.
func b1202Sibling(t *testing.T, extra ...string) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `"$0" -test.run='^TestB1202Sleeper$' >/dev/null 2>&1 </dev/null & echo $!`, os.Args[0])
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, procguard.OwnedEnv+"=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(append(env, "B1202_SLEEPER=1"), extra...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("pid %q: %v", out, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	for deadline := time.Now().Add(5 * time.Second); ; {
		ppid, _ := exec.Command("/bin/ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
		if strings.TrimSpace(string(ppid)) == "1" {
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("sibling %d still has parent %q", pid, ppid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// B1202: the binary scope counts only this test's own fixture processes. A
// sibling run of the same test binary (another cf-gotest shard) is not one;
// a direct child, and a detached process this test root owns, are.
func TestB1202BinaryScopeSkipsSiblingRuns(t *testing.T) {
	root := os.Getenv(procguard.Env)
	if root == "" {
		root = strconv.Itoa(os.Getpid())
	}
	sibling := b1202Sibling(t)
	owned := b1202Sibling(t, procguard.OwnedEnv+"="+root)
	child, _ := b1113StartChild(t, t, t.TempDir())
	got := b1113FixtureProcesses(t, "", os.Args[0])
	if slices.Contains(got, sibling) {
		t.Errorf("binary scope counts sibling run %d as its fixture: %v", sibling, got)
	}
	if !slices.Contains(got, child.Process.Pid) {
		t.Errorf("binary scope misses its own child %d: %v", child.Process.Pid, got)
	}
	if !slices.Contains(got, owned) {
		t.Errorf("binary scope misses its owned detached process %d: %v", owned, got)
	}
}
