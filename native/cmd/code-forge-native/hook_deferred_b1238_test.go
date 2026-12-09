package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
)

// B1238: deferred review in linked worktrees. Each test commits through the
// installed pre-commit hook in a linked worktree (or the main checkout) and
// pushes through the installed pre-push hook to a local bare remote, with the
// B1235 fake reviewer whose own call log counts the reviewer calls.

type b1238Fix struct {
	b1235Fix
	remote string
	wt     string
}

// b1238Setup installs the pre-commit hook with --max commitMax and the
// pre-push hook with --max pushMax, and adds the linked worktree <dir>/wt
// on branch feature.
func b1238Setup(t *testing.T, commitMax, pushMax string) b1238Fix {
	t.Helper()
	base, remote := b1237Setup(t)
	f := b1238Fix{b1235Fix: base, remote: remote, wt: filepath.Join(base.dir, "wt")}
	f.cf(t, "hook", "install", "--max", commitMax)
	f.cf(t, "hook", "install", "--pre-push", "--max", pushMax)
	f.mustGit(t, f.repo, "worktree", "add", "-q", "-b", "feature", f.wt, "main")
	// A receipt can precede the background CLI's final worker exit. Wait
	// before the existing fixture reapers snapshot/signal those workers.
	// Later gate cleanups run first; this guard is 5x the 1s+2s kill grace.
	t.Cleanup(func() { b1265WaitNoWorkers(t, f.home, 15*time.Second) })
	return f
}

// slowReviewer logs each call, sleeps, then answers with the shared fake.
// gate, when not empty, is a file the reviewer waits for before it logs.
func (f b1238Fix) slowReviewer(t *testing.T, sleep, gate string) {
	t.Helper()
	wait := ""
	if gate != "" {
		wait = "while [ ! -f '" + gate + "' ]; do sleep 0.05; done\n"
	}
	approve := filepath.Join(f.bin, "approved-reviewer")
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\n"+wait+"printf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nsleep "+sleep+"\nprintf '%s' \"$in\" | '"+approve+"'\n")
}

// commitIn stages file at content in dir and commits through the hook; it
// returns the hook's exit, its output and the wall time.
func (f b1238Fix) commitIn(t *testing.T, dir, file, content string) (int, string, time.Duration) {
	t.Helper()
	b460Write(t, filepath.Join(dir, file), content)
	f.mustGit(t, dir, "add", "--", file)
	start := time.Now()
	code, text := f.git(t, dir, "commit", "-qm", "add "+file)
	return code, text, time.Since(start)
}

func (f b1238Fix) deferredDir() string {
	return filepath.Join(f.repo, ".git", "code-forge-hook", "deferred")
}

// deferredState is the background review state of dir's HEAD commit.
func (f b1238Fix) deferredState(t *testing.T, dir string) (hookDeferredState, bool) {
	t.Helper()
	parent, tree := f.mustGit(t, dir, "rev-parse", "HEAD^"), f.mustGit(t, dir, "rev-parse", "HEAD^{tree}")
	var s hookDeferredState
	data, err := os.ReadFile(filepath.Join(f.deferredDir(), config.Hash([]string{parent, tree})+".json"))
	if err != nil {
		return s, false
	}
	if err = json.Unmarshal(data, &s); err != nil {
		t.Fatalf("deferred state: %v\n%s", err, data)
	}
	return s, true
}

// runningPID waits up to 30 s for the background review of dir's HEAD
// commit to record its pid while running.
func (f b1238Fix) runningPID(t *testing.T, dir string) hookDeferredState {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		state, ok := f.deferredState(t, dir)
		if ok && state.PID > 0 || time.Now().After(deadline) {
			return state
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// signedReceipt is true when the signed receipt of dir's HEAD commit exists.
func (f b1238Fix) signedReceipt(t *testing.T, dir string) bool {
	t.Helper()
	parent, tree := f.mustGit(t, dir, "rev-parse", "HEAD^"), f.mustGit(t, dir, "rev-parse", "HEAD^{tree}")
	_, err := os.Stat(filepath.Join(f.repo, ".git", "code-forge-hook", "receipts", config.Hash([]string{parent, tree})))
	return err == nil
}

// waitReceipt waits up to 90 s for the background review to write the
// signed receipt of dir's HEAD commit.
func (f b1238Fix) waitReceipt(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for !f.signedReceipt(t, dir) {
		if time.Now().After(deadline) {
			t.Fatalf("no signed receipt from the background review after 90s; calls=%d", len(f.callPackets(t)))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (f b1238Fix) remoteRef(t *testing.T, ref string) string {
	t.Helper()
	_, text := f.git(t, f.dir, "--git-dir", f.remote, "rev-parse", "--verify", "--quiet", ref)
	return text
}

func TestB1238WorktreeCommitDefers(t *testing.T) {
	b1238WorktreeCommitDefers(t, false)
}

func b1238WorktreeCommitDefers(t *testing.T, speed bool) {
	f := b1238Setup(t, "30", "60")
	gate := filepath.Join(f.dir, "reviewer-gate")
	t.Cleanup(func() { _ = os.WriteFile(gate, []byte("go\n"), 0600) }) // never leave the reviewer waiting
	f.slowReviewer(t, "0", gate)
	code, text, elapsed := f.commitIn(t, f.wt, "src/a.txt", "hello\nDEFERRED-LINE\nthree\n")
	t.Logf("B1238 linked worktree commit took %s\n%s", elapsed, text)
	if code != 0 {
		t.Fatalf("worktree commit = %d\n%s", code, text)
	}
	b1238CommitTime(t, elapsed, speed)
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("reviewer calls during the commit = %d, want 0", len(calls))
	}
	state, ok := f.deferredState(t, f.wt)
	if !ok || state.State != "running" || len(state.Files) != 1 || state.Files[0] != "src/a.txt" {
		t.Fatalf("background review state = %+v (found %v), want running for [src/a.txt]", state, ok)
	}
	if state = f.runningPID(t, f.wt); state.PID <= 0 {
		t.Fatalf("background review state = %+v, want a running pid", state)
	}
	if !strings.HasPrefix(state.Log, filepath.Join(f.repo, ".git", "code-forge-hook")+string(filepath.Separator)) {
		t.Fatalf("background review log %q is not under the git common dir code-forge-hook/", state.Log)
	}
	b460Write(t, gate, "go\n") // let the background reviewer run
	f.waitReceipt(t, f.wt)
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "DEFERRED-LINE") {
		t.Fatalf("background reviewer calls = %d, want 1 for src/a.txt", len(calls))
	}
	if log, err := os.ReadFile(state.Log); err != nil || !strings.Contains(string(log), "src/a.txt") {
		t.Fatalf("background review log %s does not name src/a.txt: %v\n%s", state.Log, err, log)
	}
}

func TestB1238PushWaitsForReview(t *testing.T) {
	b1238PushWaitsForReview(t, false)
}

func b1238PushWaitsForReview(t *testing.T, speed bool) {
	t.Run("pass", func(t *testing.T) {
		f := b1238Setup(t, "30", "60")
		f.slowReviewer(t, "2", "")
		code, text, elapsed := f.commitIn(t, f.wt, "src/a.txt", "hello\nWAIT-PASS\nthree\n")
		b1238CommitTime(t, elapsed, speed)
		if code != 0 {
			t.Fatalf("worktree commit = %d in %s, want 0\n%s", code, elapsed, text)
		}
		sha := f.mustGit(t, f.wt, "rev-parse", "HEAD")
		code, text = f.git(t, f.wt, "push", "origin", "feature")
		t.Logf("push:\n%s", text)
		if code != 0 {
			t.Fatalf("push after a passing background review = %d\n%s", code, text)
		}
		if !strings.Contains(text, "waiting for the background review of commit "+sha) {
			t.Fatalf("push did not wait for the background review of %s:\n%s", sha, text)
		}
		if got := f.remoteRef(t, "feature"); got != sha {
			t.Fatalf("remote feature = %q, want %s", got, sha)
		}
		if calls := f.callPackets(t); len(calls) != 1 {
			t.Fatalf("reviewer calls = %d, want 1 (the background review only)", len(calls))
		}
	})
	t.Run("timeout", func(t *testing.T) {
		f := b1238Setup(t, "30", "1")
		f.slowReviewer(t, "6", "")
		code, text, elapsed := f.commitIn(t, f.wt, "src/a.txt", "hello\nWAIT-TIMEOUT\nthree\n")
		b1238CommitTime(t, elapsed, speed)
		if code != 0 {
			t.Fatalf("worktree commit = %d in %s, want 0\n%s", code, elapsed, text)
		}
		sha := f.mustGit(t, f.wt, "rev-parse", "HEAD")
		code, text = f.git(t, f.wt, "push", "origin", "feature")
		if code == 0 || !strings.Contains(text, "commit "+sha+" ") || !strings.Contains(text, "src/a.txt") || !strings.Contains(text, "timeout") || !strings.Contains(text, "push refused") {
			t.Fatalf("push during an unfinished background review = %d, want refused with commit, file and timeout:\n%s", code, text)
		}
		if got := f.remoteRef(t, "feature"); got != "" {
			t.Fatalf("remote feature = %q after a refused push, want none", got)
		}
		// The background review ends and signs; the next push goes with no new call.
		f.waitReceipt(t, f.wt)
		if code, text = f.git(t, f.wt, "push", "origin", "feature"); code != 0 {
			t.Fatalf("push after the background review passed = %d\n%s", code, text)
		}
		if calls := f.callPackets(t); len(calls) != 1 {
			t.Fatalf("reviewer calls = %d, want 1", len(calls))
		}
	})
	t.Run("dead", func(t *testing.T) {
		f := b1238Setup(t, "30", "60")
		f.slowReviewer(t, "5", "")
		code, text, elapsed := f.commitIn(t, f.wt, "src/a.txt", "hello\nWAIT-DEAD\nthree\n")
		b1238CommitTime(t, elapsed, speed)
		if code != 0 {
			t.Fatalf("worktree commit = %d in %s, want 0\n%s", code, elapsed, text)
		}
		state := f.runningPID(t, f.wt)
		if state.State != "running" || state.PID <= 0 {
			t.Fatalf("background review state = %+v, want running with a pid", state)
		}
		// The background review this commit started dies before it ends.
		if err := syscall.Kill(state.PID, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		sha := f.mustGit(t, f.wt, "rev-parse", "HEAD")
		code, text = f.git(t, f.wt, "push", "origin", "feature")
		if code == 0 || !strings.Contains(text, "commit "+sha+" ") || !strings.Contains(text, "src/a.txt") || !strings.Contains(text, "died") || !strings.Contains(text, "push refused") {
			t.Fatalf("push after the background review died = %d, want refused with commit, file and died:\n%s", code, text)
		}
		if got := f.remoteRef(t, "feature"); got != "" {
			t.Fatalf("remote feature = %q after a refused push, want none", got)
		}
		// The death cleared the background state: the next push reviews the
		// commit itself and goes.
		if code, text = f.git(t, f.wt, "push", "origin", "feature"); code != 0 || !strings.Contains(text, "reviewing commit "+sha) {
			t.Fatalf("next push after the death = %d, want it to review %s and go:\n%s", code, sha, text)
		}
		if got := f.remoteRef(t, "feature"); got != sha {
			t.Fatalf("remote feature = %q, want %s", got, sha)
		}
	})
}

func TestB1238FindingRefusesPush(t *testing.T) {
	b1238FindingRefusesPush(t, false)
}

func b1238FindingRefusesPush(t *testing.T, speed bool) {
	f := b1238Setup(t, "30", "60")
	f.mode(t, "findings")
	code, text, elapsed := f.commitIn(t, f.wt, "src/a.txt", "hello\nBAD-DEFERRED\nthree\n")
	b1238CommitTime(t, elapsed, speed)
	if code != 0 {
		t.Fatalf("worktree commit = %d in %s, want 0\n%s", code, elapsed, text)
	}
	sha := f.mustGit(t, f.wt, "rev-parse", "HEAD")
	code, text = f.git(t, f.wt, "push", "origin", "feature")
	t.Logf("push:\n%s", text)
	if code == 0 || !strings.Contains(text, "commit "+sha+" ") || !strings.Contains(text, "push refused") {
		t.Fatalf("push with a finding = %d, want refused naming commit %s:\n%s", code, sha, text)
	}
	if !strings.Contains(text, "src/a.txt") || !strings.Contains(text, "a bug") {
		t.Fatalf("refusal does not print the file and the finding:\n%s", text)
	}
	if got := f.remoteRef(t, "feature"); got != "" {
		t.Fatalf("remote feature = %q after a refused push, want none", got)
	}
	if strings.Contains(text, "reviewing commit") {
		t.Fatalf("the push gate reviewed the commit again instead of using the background review:\n%s", text)
	}
	if calls := f.callPackets(t); len(calls) == 0 || !strings.Contains(calls[0], "BAD-DEFERRED") {
		t.Fatalf("reviewer calls = %d, want the background review of src/a.txt", len(calls))
	}
	if f.signedReceipt(t, f.wt) {
		t.Fatalf("a refused background review wrote a signed receipt")
	}
}

func TestB1238MainCheckoutNeverDefers(t *testing.T) {
	f := b1238Setup(t, "30", "60")
	f.slowReviewer(t, "2", "")
	code, text, elapsed := f.commitIn(t, f.repo, "src/a.txt", "hello\nMAIN-BLOCKS\nthree\n")
	t.Logf("B1238 main checkout commit took %s", elapsed)
	if code != 0 {
		t.Fatalf("main checkout commit = %d\n%s", code, text)
	}
	if elapsed < 2*time.Second {
		t.Fatalf("main checkout commit took %s, want it to wait for the 2s review", elapsed)
	}
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "MAIN-BLOCKS") {
		t.Fatalf("reviewer calls when the commit returned = %d, want 1", len(calls))
	}
	if !f.signedReceipt(t, f.repo) {
		t.Fatalf("no signed receipt when the main checkout commit returned")
	}
	if entries, _ := os.ReadDir(f.deferredDir()); len(entries) != 0 {
		t.Fatalf("main checkout started %d background review file(s), want 0", len(entries))
	}
	// Boundary: a finding in the main checkout refuses the commit itself.
	f.mode(t, "findings")
	if code, text, _ = f.commitIn(t, f.repo, "src/a.txt", "hello\nMAIN-FINDING\nthree\n"); code == 0 {
		t.Fatalf("main checkout commit with a finding went through:\n%s", text)
	}
}

// Each speed sample uses the same behavioural assertions as its CI test.
func TestB1238SpeedCheckDeferredCommits(t *testing.T) {
	if os.Getenv("CODE_FORGE_SPEED_CHECK") != "1" {
		t.Skip("deferred commit timing requires a quiet machine; set CODE_FORGE_SPEED_CHECK=1")
	}
	t.Run("defers", func(t *testing.T) { b1238WorktreeCommitDefers(t, true) })
	t.Run("push", func(t *testing.T) { b1238PushWaitsForReview(t, true) })
	t.Run("finding", func(t *testing.T) { b1238FindingRefusesPush(t, true) })
}

func b1238CommitTime(t *testing.T, elapsed time.Duration, speed bool) {
	t.Helper()
	t.Logf("linked worktree commit: %s; speed limit=1.5s", elapsed)
	if speed && elapsed >= 1500*time.Millisecond {
		t.Fatalf("worktree commit took %s, want under 1.5s (target 0.5s)", elapsed)
	}
}
