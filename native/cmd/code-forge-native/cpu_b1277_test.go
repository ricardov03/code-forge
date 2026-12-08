package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/cpuguard"
)

func TestB1277Batch50AtTwoProcs(t *testing.T) {
	s := b1233Setup(t, 50)
	b460Write(t, filepath.Join(s.repo, ".code-forge.yml"), b553Config+"runtime: {max_procs: 2}\n")
	s.env = b1264Env(s.env, map[string]string{"GOMAXPROCS": "<unset>"})
	start := time.Now()
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	elapsed := time.Since(start)
	t.Logf("50-file review at max_procs 2: %s", elapsed)
	if n := s.approved(b1233Labels(text)); code != 0 || n != 50 {
		t.Fatalf("code=%d approved=%d want 50\n%s", code, n, text)
	}
	if n := s.reviewerCalls(t); n != 50 {
		t.Fatalf("reviewer calls=%d want 50", n)
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("50-file review took %s, want under 10s", elapsed)
	}
}

// Dedicated subprocesses observe real policy; ordinary fixtures never change
// the test runner's irreversible niceness.
func b1277FixtureLower(log io.Writer) {
	cpuguard.Lower(log)
	nice, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	if err != nil {
		fmt.Fprintf(log, "B1277 getpriority nice: %v\n", err)
		return
	}
	if runtime.GOOS == "linux" {
		nice = 20 - nice
	}
	background := 0
	if runtime.GOOS == "darwin" {
		background, err = syscall.Getpriority(4, 0)
		if err != nil {
			fmt.Fprintf(log, "B1277 getpriority background: %v\n", err)
			return
		}
	}
	fmt.Fprintf(log, "B1277_LOWER nice=%d background=%d\n", nice, background)
}
func TestB1277WorkerNiceNotBackground(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("priority is a no-op on this OS")
	}
	if os.Getenv("B1264_WORKER_CHILD") == "1" {
		b1264WorkerChild(t, false)
		return
	}
	out, _, _ := b1264Worker(t, t.Name(), 2, "<unset>", false)
	var nice, background int
	at := strings.Index(out, "B1277_LOWER")
	if at < 0 {
		t.Fatalf("worker did not lower CPU priority: %s", out)
	}
	if _, err := fmt.Sscanf(out[at:], "B1277_LOWER nice=%d background=%d", &nice, &background); err != nil || nice < 10 || background != 0 {
		t.Fatalf("worker priority: %s", out)
	}
	t.Log(strings.TrimSpace(out))
	// Exercise the deferred-review startup path with a private copy of the
	// executable, recording the actual kernel background policy.
	f := b1235Setup(t)
	b1264NativeFixture(t, &f.b1077Fixture)
	parent := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.stage(t, "src/a.txt", "hello\nB1277-DEFERRED\n")
	tree := f.mustGit(t, f.repo, "write-tree")
	if err := os.MkdirAll(filepath.Join(f.repo, ".git", "code-forge-hook", "deferred"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := b1264Command(t, f.binary, f.repo, f.env, "hook", "deferred-review", "--parent", parent, "--tree", tree, "--max", "60")
	t.Cleanup(func() { b1264Kill(cmd) })
	defer b1264Kill(cmd)
	data, err := cmd.CombinedOutput()
	if err != nil || !b1264LoggedBackground(string(data)) {
		t.Fatalf("deferred QoS: %v %s", err, data)
	}
}
