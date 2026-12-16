package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1364LiveWorkerProbeRetry(t *testing.T) {
	for _, launched := range []bool{false, true} {
		t.Run(fmt.Sprintf("launched=%t", launched), func(t *testing.T) {
			f := newStartFixture(t, "project:\n  slug: unit\ntmp:\n  root: TMPROOT\n")
			args := []string{"start", "--cwd", f.repo, "--run", "r-b1364"}
			failAt := 1
			if launched {
				// A worker whose own ps failed announces "unknown". This is
				// the plain run-start path used by review --staged.
				body := strings.Replace(fakeNodeScript, "st=$(LC_ALL=C /bin/ps -o lstart= -p $$ | tr -s ' ' | sed 's/^ //;s/ $//')", "st=unknown", 1)
				b460Write(t, filepath.Join(f.home, "fake-worker"), body)
				failAt = 2 // the pin, after the launch's cleanup identity probe
			} else {
				cmd, _ := startSleeper(t)
				defer cmd.Process.Kill()
				args = append(args, "--worker-pid", strconv.Itoa(cmd.Process.Pid))
			}
			before := runProbe
			calls, failures := 0, 0
			runProbe = func(pid float64) *string {
				calls++
				if calls == failAt {
					if !runAlive(pid) {
						t.Fatalf("injected probe failure needs a live pid, got %v", pid)
					}
					failures++
					return nil
				}
				return before(pid)
			}
			t.Cleanup(func() { runProbe = before })
			start := time.Now()
			code, out, errs := runVerbCall(t, args...)
			t.Logf("probe calls=%d failures=%d elapsed=%s exit=%d stderr=%q", calls, failures, time.Since(start), code, errs)
			if code != 0 || errs != "" || failures != 1 {
				t.Fatalf("live worker after a transient probe failure: exit=%d out=%q stderr=%q failures=%d", code, out, errs, failures)
			}
			if calls != failAt+1 {
				t.Fatalf("probe calls=%d, want %d (one retry)", calls, failAt+1)
			}
			pin := f.read(t, "r-b1364")["worker"].(map[string]any)
			pid := pin["pid"].(float64)
			actual := before(pid)
			if actual == nil || pin["started_at"] != *actual {
				t.Fatalf("worker pin=%v, want the live pid's measured start time %v", pin, actual)
			}
		})
	}
	t.Run("persistent probe failure keeps identity unpinned", func(t *testing.T) {
		f := newStartFixture(t, "project:\n  slug: unit\ntmp:\n  root: TMPROOT\n")
		cmd, _ := startSleeper(t)
		defer cmd.Process.Kill()
		pid := cmd.Process.Pid
		before := runProbe
		calls := 0
		runProbe = func(float64) *string { calls++; return nil }
		t.Cleanup(func() { runProbe = before })
		code, out, errs := runVerbCall(t, "start", "--cwd", f.repo, "--run", "r-b1364-unknown", "--worker-pid", strconv.Itoa(pid))
		want := fmt.Sprintf("run start: could not read start time for live worker pid %d; retry run start\n", pid)
		if code != 1 || out != "" || errs != want || calls != 2 {
			t.Fatalf("unreadable live identity: exit=%d out=%q stderr=%q calls=%d, want %q and 2 calls", code, out, errs, calls, want)
		}
		if _, err := os.Stat(filepath.Join(f.home, ".code-forge", "runs", "r-b1364-unknown.json")); !os.IsNotExist(err) {
			t.Fatalf("unreadable live identity created a run: %v", err)
		}
	})
}

func TestB1364DeadWorkerStillRefused(t *testing.T) {
	f := newStartFixture(t, "project:\n  slug: unit\ntmp:\n  root: TMPROOT\n")
	cmd := testexec.Command(t, "true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	code, out, errs := runVerbCall(t, "start", "--cwd", f.repo, "--run", "r-b1364-dead", "--worker-pid", strconv.Itoa(pid))
	want := fmt.Sprintf("run start: worker pid %d is not running\n", pid)
	if code != 1 || out != "" || errs != want {
		t.Fatalf("dead worker: exit=%d out=%q stderr=%q, want %q", code, out, errs, want)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".code-forge", "runs", "r-b1364-dead.json")); !os.IsNotExist(err) {
		t.Fatalf("dead worker created a run: %v", err)
	}
}
