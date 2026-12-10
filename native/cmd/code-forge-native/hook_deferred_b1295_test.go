package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestB1295DeferredReviewNotBackground(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("priority is a no-op on this OS")
	}
	f := b1238Setup(t, "60", "60")
	// The private executable observes real kernel policy at the priority
	// operation, then revokes Darwin background mode so RED can finish too.
	b1264NativeFixture(t, &f.b1077Fixture)
	f.mode(t, "findings")
	cleanup := func() { b1113ReapFixture(t, f.home, f.binary) }
	t.Cleanup(cleanup)
	// Reap before the fixture's other cleanups; retain fallback on every exit.
	defer cleanup()
	started := time.Now()
	code, text, _ := f.commitIn(t, f.wt, "src/a.txt", "hello\nB1295-DEFERRED\n")
	if code != 0 || !strings.Contains(text, "the push gate waits for it") {
		t.Fatalf("linked-worktree commit did not detach its review: code=%d\n%s", code, text)
	}
	state := f.runningPID(t, f.wt)
	if state.PID <= 0 {
		t.Fatalf("detached review has no recorded pid: %+v", state)
	}
	sha := f.mustGit(t, f.wt, "rev-parse", "HEAD")
	code, text = f.git(t, f.wt, "push", "origin", "feature")
	if code == 0 || !strings.Contains(text, "push refused") || !strings.Contains(text, "commit "+sha+" ") || !strings.Contains(text, "src/a.txt") || !strings.Contains(text, "a bug") {
		t.Fatalf("push with a background finding: want refusal naming commit, file and finding: code=%d\n%s", code, text)
	}
	if strings.Contains(text, "reviewing commit") || f.remoteRef(t, "feature") != "" || f.signedReceipt(t, f.wt) {
		t.Fatalf("finding was not refused using only the detached review:\n%s", text)
	}
	data, err := os.ReadFile(state.Log)
	if err != nil {
		t.Fatal(err)
	}
	if !b1264LoggedLower(string(data)) || strings.Contains(string(data), "B1264_BACKGROUND") {
		t.Fatalf("detached review priority: want nice >=10 without background I/O throttling:\n%s", data)
	}
	if calls := f.callPackets(t); len(calls) == 0 || !strings.Contains(calls[0], "B1295-DEFERRED") {
		t.Fatalf("detached reviewer calls=%d, want the review of B1295-DEFERRED", len(calls))
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "B1277_LOWER") {
			t.Logf("detached pid=%d %s; push refused after %s", state.PID, line, time.Since(started))
		}
	}
}
