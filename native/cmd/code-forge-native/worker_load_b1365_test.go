package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/testslot"
)

// Native exit observation is separate from permission to send another signal.
// The drain regression uses this seam to release a child only once cleanup
// actually observes it, rather than relying on the scheduler or a sleep.
var b1365FixtureExitProbe = testslot.ProcessStart

// known distinguishes a guard denial or UID mismatch from an unavailable UID probe.
var b1365FixtureOwnership = func(pid int, sig syscall.Signal) (owned, known bool) {
	if !procguard.Allowed(pid, sig) {
		return false, true
	}
	out, ok := runPsOutput("-p", strconv.Itoa(pid), "-o", "uid=")
	uid, err := strconv.Atoi(strings.TrimSpace(out))
	if !ok || err != nil {
		return false, false
	}
	return uid == os.Getuid(), true
}

func TestB1365WorkerSlotTimingUnderLoad(t *testing.T) {
	for _, mode := range []string{"transient-enumeration", "no-workers", "failed-enumeration", "exited-worker-snapshot", "fork-descendant-snapshot", "independent-workers-snapshot"} {
		t.Run(mode, func(t *testing.T) {
			bin := t.TempDir()
			probe := filepath.Join(bin, "pgrep")
			var wantPIDs []int
			body := "#!/bin/sh\nprintf 'x\\n' >> \"$0.calls\"\n"
			switch mode {
			case "transient-enumeration":
				wantPIDs = []int{os.Getpid()}
				body += "if [ ! -f \"$0.once\" ]; then : > \"$0.once\"; exit 2; fi\nprintf '%s\\n' " + strconv.Itoa(os.Getpid()) + "\n"
			case "no-workers":
				body += "exit 1\n"
			case "failed-enumeration":
				body += "exit 2\n"
			case "exited-worker-snapshot":
				dead, _ := startSleeper(t)
				defer dead.Process.Kill()
				_ = dead.Process.Kill()
				_ = dead.Wait()
				body += "printf '%s\\n' " + strconv.Itoa(dead.Process.Pid) + "\n"
			case "fork-descendant-snapshot":
				child, _ := startSleeper(t)
				defer child.Process.Kill()
				wantPIDs = []int{os.Getpid()}
				body += "printf '%s\\n' " + strconv.Itoa(os.Getpid()) + " " + strconv.Itoa(child.Process.Pid) + "\n"
			case "independent-workers-snapshot":
				first, _ := startSleeper(t)
				defer first.Process.Kill()
				second, _ := startSleeper(t)
				defer second.Process.Kill()
				wantPIDs = []int{first.Process.Pid, second.Process.Pid}
				body += "printf '%s\\n' " + strconv.Itoa(first.Process.Pid) + " " + strconv.Itoa(second.Process.Pid) + "\n"
			}
			if err := os.WriteFile(probe, []byte(body), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			var pids []int
			var failed any
			func() { defer func() { failed = recover() }(); pids = b884Workers("r-b1365-enumeration") }()
			if mode == "failed-enumeration" {
				probeErr, ok := failed.(error)
				var exit *exec.ExitError
				if !ok || !errors.As(probeErr, &exit) || exit.ExitCode() != 2 {
					t.Fatalf("failed enumeration was reported as workers=%v error=%v; want pgrep exit 2", pids, failed)
				}
			} else if failed != nil {
				t.Fatalf("worker enumeration failed: %v", failed)
			} else {
				if len(pids) != len(wantPIDs) {
					t.Fatalf("worker snapshot=%v want=%v (mode %s)", pids, wantPIDs, mode)
				}
				for i, pid := range wantPIDs {
					if pids[i] != pid {
						t.Fatalf("worker snapshot[%d]=%d want=%d", i, pids[i], pid)
					}
				}
			}
			calls, err := os.ReadFile(probe + ".calls")
			if err != nil {
				t.Fatal(err)
			}
			want := 2
			if mode != "transient-enumeration" && mode != "failed-enumeration" {
				want = 1
			}
			if len(calls) != 2*want {
				t.Fatalf("pgrep calls=%d want=%d", len(calls)/2, want)
			}
			t.Logf("mode=%s probe_calls=%d workers=%d failed_closed=%t", mode, want, len(pids), failed != nil)
		})
	}
	for _, tc := range []struct {
		name    string
		matches bool
	}{
		{"kill-recorded-worker-despite-empty-snapshot", true},
		{"preserve-reused-recorded-pid", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			child, started := startSleeper(t)
			defer child.Process.Kill()
			f := b884Fix{home: t.TempDir(), repo: t.TempDir()}
			run := "r-b1365-recorded"
			if !tc.matches {
				started = "different-start"
			}
			b460Write(t, filepath.Join(f.home, ".code-forge", "runs", run+".json"),
				`{"workers":[{"pid":`+strconv.Itoa(child.Process.Pid)+`,"started_at":`+strconv.Quote(started)+`}]}`)
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "pgrep"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			b826KillWorker(t, f, run)
			_, gone := testslot.ProcessStart(child.Process.Pid)
			if gone != tc.matches {
				t.Fatalf("recorded worker pid %d: gone=%t want=%t, pin_matches=%t", child.Process.Pid, gone, tc.matches, tc.matches)
			}
			_ = child.Process.Kill()
			_ = child.Wait()
		})
	}

	cmd, start := startSleeper(t)
	defer cmd.Process.Kill()
	pid := cmd.Process.Pid
	for _, tc := range []struct {
		name     string
		failures int
		identity string
		want     bool
	}{
		{"transient-probe-failure", 1, start, true},
		{"persistent-probe-failure", 2, start, true},
		{"reused-pid", 0, "different-start", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := reviewWaitStarted
			calls := 0
			reviewWaitStarted = func(child int, argv0 string) func() {
				if argv0 == "/bin/ps" {
					calls++
					if calls <= tc.failures {
						// Only the ps child just started by this call is killed.
						_ = syscall.Kill(child, syscall.SIGKILL)
						// Reap here so even an already-exited ps deterministically
						// reports failure to the command runner.
						var status syscall.WaitStatus
						_, _ = syscall.Wait4(child, &status, 0, nil)
					}
				}
				return nil
			}
			t.Cleanup(func() { reviewWaitStarted = before })
			w := ledger.Object{{Key: "pid", Value: float64(pid)}, {Key: "start_time", Value: tc.identity},
				{Key: "heartbeat_at", Value: time.Now().Add(-2 * time.Minute).Format(time.RFC3339Nano)}}
			live, known := reviewWaitWorkerLive(context.Background(), w, time.Now().Add(10*time.Second))
			t.Logf("probe_failures=%d probe_calls=%d live=%t known=%t", tc.failures, calls, live, known)
			wantCalls := min(tc.failures+1, 2)
			if calls != wantCalls {
				t.Fatalf("probe calls=%d want=%d (at most one retry)", calls, wantCalls)
			}
			if !known || live != tc.want {
				t.Fatalf("worker pid %d: live=%t known=%t, want live=%t after %d failed probes", pid, live, known, tc.want, tc.failures)
			}
		})
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	w := ledger.Object{{Key: "pid", Value: float64(pid)}, {Key: "start_time", Value: start}}
	if live, known := reviewWaitWorkerLive(context.Background(), w, time.Now().Add(time.Second)); live || !known {
		t.Fatalf("dead fixture pid %d: live=%t known=%t", pid, live, known)
	}
}

func TestB1365FixtureCleanupWaitsForWorkers(t *testing.T) {
	if os.Getenv("B1365_DRAIN_WORKER") == "1" {
		ready := os.NewFile(3, "b1365-ready")
		gate := os.NewFile(4, "b1365-drain")
		defer ready.Close()
		defer gate.Close()
		stopped := make(chan os.Signal, 1)
		signal.Notify(stopped, syscall.SIGTERM)
		defer signal.Stop(stopped)
		_, _ = ready.Write([]byte{'R'})
		select {
		case <-stopped:
		case <-time.After(30 * time.Second):
			t.Fatal("child did not receive TERM")
		}
		_, _ = ready.Write([]byte{'T'})
		b := make([]byte, 1)
		if _, err := io.ReadFull(gate, b); err != nil {
			t.Fatal(err)
		}
		return
	}
	readyR, readyW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer readyR.Close()
	defer readyW.Close()
	gateR, gateW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer gateR.Close()
	defer gateW.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestB1365FixtureCleanupWaitsForWorkers$")
	cmd.Env = append(os.Environ(), "B1365_DRAIN_WORKER=1")
	cmd.ExtraFiles = []*os.File{readyW, gateR}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := b1113WaitChild(t, cmd)
	// Fallback also releases the drain on the failing base, before child cleanup.
	defer func() { _, _ = gateW.Write([]byte{'G'}); _ = gateW.Close(); _ = cmd.Process.Kill() }()
	ack := make(chan byte, 2)
	go func() {
		b := make([]byte, 1)
		for i := 0; i < 2; i++ {
			if _, err := io.ReadFull(readyR, b); err != nil {
				return
			}
			ack <- b[0]
		}
	}()
	waitAck := func(want byte) {
		t.Helper()
		select {
		case got := <-ack:
			if got != want {
				t.Fatalf("child ack=%q want=%q", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("child missing %q ack", want)
		}
	}
	waitAck('R')
	beforeSignal, beforeProbe, beforeOwnership := b1265FixtureStopSignal, b1365FixtureExitProbe, b1365FixtureOwnership
	t.Cleanup(func() {
		b1265FixtureStopSignal, b1365FixtureExitProbe, b1365FixtureOwnership = beforeSignal, beforeProbe, beforeOwnership
	})
	root := os.Getenv(procguard.Env)
	t.Setenv(procguard.Env, strconv.Itoa(2147483647))
	captureUnknowns := 0
	b1365FixtureOwnership = func(pid int, sig syscall.Signal) (bool, bool) {
		if pid == cmd.Process.Pid && captureUnknowns == 0 {
			captureUnknowns++
			t.Setenv(procguard.Env, root)
			return false, false
		}
		return beforeOwnership(pid, sig)
	}
	signalled, observations := false, 0
	b1265FixtureStopSignal = func(pid int, sig syscall.Signal) error {
		err := beforeSignal(pid, sig)
		if pid == cmd.Process.Pid && sig == syscall.SIGTERM && err == nil {
			waitAck('T')
			signalled = true
			// Model an ownership probe that no longer proves permission during
			// shutdown. Monitoring this exact identity requires no such permission.
			t.Setenv(procguard.Env, strconv.Itoa(2147483647))
		}
		return err
	}
	b1365FixtureExitProbe = func(pid int) (string, bool) {
		if pid == cmd.Process.Pid && signalled {
			observations++
			if observations == 1 {
				_, _ = gateW.Write([]byte{'G'})
				return "", false // an unknown native probe must still be occupied
			}
		}
		return beforeProbe(pid)
	}
	b1113StopWorkers(t, cmd.Process.Pid)
	_, gone := testslot.ProcessStart(cmd.Process.Pid)
	t.Logf("capture_unknowns=%d TERM_delivered=%t exit_observations=%d gone=%t", captureUnknowns, signalled, observations, gone)
	if !signalled || !gone || observations < 2 {
		t.Fatalf("cleanup did not confirm fixture pid %d exit: TERM=%t gone=%t observations=%d", cmd.Process.Pid, signalled, gone, observations)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("exited child not reaped")
	}
}
