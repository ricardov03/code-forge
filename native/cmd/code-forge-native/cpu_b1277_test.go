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
	for _, cap := range []int{1, 2} {
		t.Run(fmt.Sprintf("max_procs_%d", cap), func(t *testing.T) {
			s := b1233Setup(t, 50)
			b460Write(t, filepath.Join(s.repo, ".code-forge.yml"), b553Config+fmt.Sprintf("runtime: {max_procs: %d}\n", cap))
			// Staged reviews use HEAD's config; commit only the cap, leaving
			// the 50 sample files staged for the review below.
			s.mustGit(t, s.repo, "commit", "--only", "-qm", "B1279 forced CPU cap", "--", ".code-forge.yml")
			s.env = b1264Env(s.env, map[string]string{"GOMAXPROCS": "<unset>"})
			counts := b1279OverlapReviewer(t, s)
			start := time.Now()
			code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
			elapsed := time.Since(start)
			if n := s.approved(b1233Labels(text)); code != 0 || n != 50 {
				t.Fatalf("code=%d approved=%d want 50\n%s", code, n, text)
			}
			if n := s.reviewerCalls(t); n != 50 {
				t.Fatalf("reviewer calls=%d want 50", n)
			}
			data, err := os.ReadFile(counts)
			if err != nil {
				t.Fatal(err)
			}
			maxInFlight := 0
			for _, line := range strings.Fields(string(data)) {
				var n int
				if _, err := fmt.Sscanf(line, "%d", &n); err != nil {
					t.Fatalf("invalid in-flight count %q: %v", line, err)
				}
				maxInFlight = max(maxInFlight, n)
			}
			t.Logf("50-file review at max_procs %d: %s; max reviewer calls in flight=%d", cap, elapsed, maxInFlight)
			if maxInFlight < 2 {
				t.Fatalf("max reviewer calls in flight=%d, want >= 2", maxInFlight)
			}
		})
	}
}

// Keep the first reviewer in flight until another reviewer observes it.
// The bounded wait only releases a serial worker so it can finish and fail
// the overlap assertion; elapsed review time is diagnostic, not a bound.
func b1279OverlapReviewer(t *testing.T, s b1233Sample) string {
	t.Helper()
	root := filepath.Join(s.dir, "b1279-overlap")
	if err := os.MkdirAll(filepath.Join(root, "active"), 0700); err != nil {
		t.Fatal(err)
	}
	reviewer := filepath.Join(s.bin, "b1279-reviewer")
	if err := os.Rename(filepath.Join(s.bin, "claude"), reviewer); err != nil {
		t.Fatal(err)
	}
	counts := filepath.Join(root, "b1279-counts.txt")
	s.reviewer(t, fmt.Sprintf(`#!/bin/sh
set -eu
root='%s'
marker="$root/active/$$"
mkdir "$marker"
trap 'rmdir "$marker"' EXIT
n=0
for active in "$root"/active/*; do
  if [ -d "$active" ]; then n=$((n + 1)); fi
done
printf '%%s\n' "$n" >> '%s'
if [ "$n" -ge 2 ]; then touch "$root/overlapped"; fi
if mkdir "$root/first" 2>/dev/null; then
  tries=0
  while [ ! -f "$root/overlapped" ] && [ "$tries" -lt 200 ]; do
    sleep 0.1
    tries=$((tries + 1))
  done
fi
'%s' "$@"
`, root, counts, reviewer))
	return counts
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
	// executable, recording the actual kernel nice and background policy.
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
	if err != nil || !b1264LoggedLower(string(data)) {
		t.Fatalf("deferred priority: want nice >=10 without background I/O throttling: %v %s", err, data)
	}
}
