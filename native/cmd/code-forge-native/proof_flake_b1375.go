package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/childreg"
	"github.com/ricardov03/code-forge/native/ledger"
)

type proofFlake struct {
	n, load, greenPasses, redFailures int
	child                             *proofChildFault // nil without --child-fault
}

func (f *proofFlake) fields() ledger.Object {
	return append(ledger.Object{{Key: "kind", Value: "flake"}, {Key: "n", Value: f.n}, {Key: "load", Value: f.load}, {Key: "green_passes", Value: f.greenPasses}, {Key: "red_failures", Value: f.redFailures}}, f.child.fields()...)
}

// run is one measured run of the selected tests and the number of times it
// started the command of --child-fault. A run that never met the fault says
// nothing about it, so the callers do not count it.
func (f *proofFlake) run(h *prHook, dir string, env map[string]string, timeout time.Duration) (*prRed, int, error) {
	if f.child == nil {
		r, err := h.red(dir, env, timeout)
		return r, 1, err
	}
	env, starts, err := f.child.env(env)
	if err != nil {
		return nil, 0, err
	}
	r, err := h.red(dir, env, timeout)
	return r, starts(), err
}

func (f *proofFlake) red(h *prHook, dir string, env map[string]string, timeout time.Duration) (*prRed, error) {
	if f.child != nil {
		// The old tests must pass without the fault: only then does the fault
		// explain the failures below.
		r, err := h.red(dir, env, timeout)
		if err != nil {
			return nil, err
		}
		if r.verdict == "RED" {
			r.verdict, r.kind = "RED_INVALID", "fault-control"
		}
		if r.verdict != "NOT_RED" {
			return r, nil
		}
	}
	aggregate := &prRed{verdict: "NOT_RED", kind: "none"}
	for i := 0; i < f.n; i++ {
		r, starts, err := f.run(h, dir, env, timeout)
		if err != nil {
			return nil, err
		}
		if r.verdict == "RED_INVALID" || r.verdict == "RED" && r.kind != "assertion" {
			return r, nil
		}
		if r.verdict == "RED" && starts > 0 {
			f.redFailures++
			f.child.lowest(true, starts)
			aggregate = r
		}
	}
	return aggregate, nil
}

func (f *proofFlake) green(h *prHook, dir string, env map[string]string, timeout time.Duration) string {
	for i := 0; i < f.n; i++ {
		r, starts, err := f.run(h, dir, env, timeout)
		if err == nil && r.verdict == "NOT_RED" && starts > 0 {
			f.greenPasses++
			f.child.lowest(false, starts)
		}
	}
	if f.greenPasses == f.n {
		return "GREEN"
	}
	return "NOT_GREEN"
}

// The supervisor owns and reaps its low-priority loops. Its stdin is a
// lifeline: EOF also stops the group when proofExec re-raises an interrupt
// (or this process dies without running defers). No timer drives the load.
func (f *proofFlake) startLoad() (func(), error) {
	if f.load == 0 {
		return func() {}, nil
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("/bin/sh", "-c", `
pids=
stop() { trap '' HUP INT TERM; for p in $pids; do kill -KILL "$p" 2>/dev/null; done; for p in $pids; do wait "$p" 2>/dev/null; done; }
trap stop EXIT
for sig in HUP INT TERM; do trap 'exit 1' "$sig"; done
n=$1
while [ "$n" -gt 0 ]; do
 /usr/bin/nice -n 20 /bin/sh -c 'while :; do :; done' &
 pids="$pids $!"
 n=$((n-1))
done
printf .
read -r end
`, "proof-flake-load", fmt.Sprint(f.load))
	cmd.Args[0] = "proof-flake-load"
	cmd.Stdin = read
	readyRead, readyWrite, err := os.Pipe()
	if err != nil {
		read.Close()
		write.Close()
		return nil, err
	}
	defer readyRead.Close()
	cmd.Stdout = readyWrite
	// A private group cannot accidentally receive the test runner's signals.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	childreg.ApplyEnv(cmd)
	err = cmd.Start()
	read.Close()
	readyWrite.Close()
	if err != nil {
		write.Close()
		return nil, err
	}
	settled := childreg.Begin(nil, cmd.Process.Pid, "proof-flake-load")
	var ready [1]byte
	if _, err := io.ReadFull(readyRead, ready[:]); err != nil {
		write.Close()
		_ = cmd.Wait()
		settled()
		return nil, err
	}
	return func() { write.Close(); _ = cmd.Wait(); settled() }, nil
}
