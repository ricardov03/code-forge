package main

import (
	"os"
	"os/exec"
	"syscall"
	"testing"

	"github.com/ricardov03/code-forge/native/procguard"
)

var b1265FixtureStopSignal = procguard.Kill

func TestB1265FixtureStopIgnoresUnownedPID(t *testing.T) {
	for _, race := range []bool{false, true} {
		name := "unowned"
		if race {
			name = "ownership-lost-before-signal"
		}
		t.Run(name, func(t *testing.T) {
			child := exec.Command("/bin/sleep", "30")
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			reaped := false
			stop := func() {
				if !reaped {
					_ = child.Process.Kill()
					_ = child.Wait()
					reaped = true
				}
			}
			t.Cleanup(stop)
			defer stop()
			// This child belongs to us, but the guard must refuse it once
			// the root no longer proves ownership. No foreign pid is used.
			t.Setenv(procguard.Env, os.Getenv(procguard.Env))
			unown := func() { t.Setenv(procguard.Env, "2147483647") }
			if !race {
				unown()
			}
			attempts := 0
			oldSignal := b1265FixtureStopSignal
			t.Cleanup(func() { b1265FixtureStopSignal = oldSignal })
			b1265FixtureStopSignal = func(pid int, sig syscall.Signal) error {
				attempts++
				unown()
				return procguard.Kill(pid, sig) // EPERM without a real signal
			}
			b1113StopWorkers(t, child.Process.Pid)
			want := 0
			if race {
				want = 1
			}
			if attempts != want {
				t.Fatalf("signal attempts=%d want=%d", attempts, want)
			}
			var status syscall.WaitStatus
			pid, err := syscall.Wait4(child.Process.Pid, &status, syscall.WNOHANG, nil)
			if pid == child.Process.Pid {
				// Wait4 reaped it: cleanup must never signal this pid again.
				reaped = true
				_ = child.Process.Release()
			}
			if err != nil || pid != 0 {
				t.Fatalf("unowned child exited: wait pid=%d err=%v", pid, err)
			}
		})
	}
}
