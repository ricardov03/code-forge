package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"
)

// B1194: TestB826FourCodersStartOneWorker failed once while 4 local test
// shards ran at once ("live workers [29555 29732]" with one "started worker"
// line). Under that load one `ps -o lstart=` probe can fail (fork or the 10 s
// timeout) for a live process. The pin of the worker a heal (or --add-worker,
// --reattach, run start) had just launched probed the pid again, read the
// failure as "worker pid N is not running", and SIGTERMed the healthy,
// announced worker. Its coder still got a ticket (the dying worker was live a
// moment longer), the next coder found no worker and started a second one,
// and both were alive at the check. The pin now uses the start time the
// launched worker announced (it probed itself) when ps gives nothing for a
// pid that is alive.
func TestB1194AddWorkerPinsThroughAPsGlitch(t *testing.T) {
	binary := b511BuildNative(t)
	f := newStartFixture(t, "project:\n  slug: unit\ntmp:\n  root: TMPROOT\n")
	runWorkerBinary = func() (string, error) { return binary, nil }
	t.Setenv("CODE_FORGE_KEY_BACKEND", "file")
	t.Setenv("CODE_FORGE_KEY_JEV", "")
	t.Setenv("CODE_FORGE_NATIVE", "1")
	t.Setenv("CODE_FORGE_HANDOVER_LOG", "1")
	t.Setenv("CODE_FORGE_TMP_ROOT", f.tmpRoot)
	runID := b511RunID(t)
	launched := []int{}
	before := runProbe
	t.Cleanup(func() {
		runProbe = before
		b511Stop(t, launched...)
		if left := b511Pgrep("worker --run " + runID); left != "" {
			t.Errorf("worker processes left: %s", left)
		}
	})

	code, out, errs := runVerbCall(t, "start", "--cwd", f.repo, "--run", runID)
	m := regexp.MustCompile(`worker pid (\d+)\n$`).FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("start = %d %q %q", code, out, errs)
	}
	first, _ := strconv.Atoi(m[1])

	// The customer's dead worker: killed, announcements gone.
	_ = syscall.Kill(first, syscall.SIGKILL)
	for deadline := time.Now().Add(30 * time.Second); syscall.Kill(first, 0) == nil; {
		if time.Now().After(deadline) {
			t.Fatalf("worker %d did not die", first)
		}
		time.Sleep(20 * time.Millisecond)
	}
	repo, _ := filepath.EvalSymlinks(f.repo)
	_ = os.Remove(filepath.Join(repo, ".code-forge", "queue", "worker.json"))
	entries, _ := filepath.Glob(filepath.Join(repo, ".code-forge", "workers", "*.json"))
	for _, e := range entries {
		_ = os.Remove(e)
	}

	// One ps probe of the new worker fails, as under load: its second probe,
	// the one the pin makes after the launch.
	var mu sync.Mutex
	probes := map[float64]int{}
	runProbe = func(pid float64) *string {
		mu.Lock()
		probes[pid]++
		n := probes[pid]
		mu.Unlock()
		if pid != float64(first) && n == 2 {
			return nil
		}
		return before(pid)
	}

	code, out, errs = runVerbCall(t, "start", "--add-worker", "--run", runID)
	runProbe = before
	m = regexp.MustCompile(`^run ` + runID + `: added worker pid (\d+) \(review\.workers limit 1\)\n$`).FindStringSubmatch(out)
	if m != nil {
		added, _ := strconv.Atoi(m[1])
		launched = append(launched, added)
	}
	for _, p := range b884Workers(runID) {
		if len(launched) == 0 || p != launched[0] {
			launched = append(launched, p)
		}
	}
	if code != 0 || errs != "" || m == nil {
		t.Fatalf("add after a ps glitch = %d %q %q", code, out, errs)
	}
	added := launched[0]
	mu.Lock()
	glitched := probes[float64(added)] >= 2
	mu.Unlock()
	if !glitched {
		t.Fatalf("the probe of pid %d never failed: %v", added, probes)
	}
	if got, want := b511Command(added), binary+" worker --run "+runID; got != want {
		t.Fatalf("the added worker runs %q, want %q (stopped?)", got, want)
	}
	if live := b884Workers(runID); len(live) != 1 || live[0] != added {
		t.Fatalf("live workers %v, want only %d", live, added)
	}
	record := f.read(t, runID)
	pinned := 0
	for _, w := range record["workers"].([]any) {
		if w.(map[string]any)["pid"] == float64(added) {
			pinned++
		}
	}
	if pinned != 1 {
		t.Fatalf("pid %d pinned %d times: %#v", added, pinned, record["workers"])
	}
}
