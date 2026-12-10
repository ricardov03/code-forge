package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1130BusyWorkerSIGTERM(t *testing.T) {
	bin := b553Binary(t)
	f := newB489Fix(t)
	t.Setenv("CODE_FORGE_RUN_ID", "")
	if err := os.Unsetenv("CODE_FORGE_RUN_ID"); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(f.tmpRoot, "B1130-busy")
	reviewer := filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "claude")
	// Both the reviewer and its child ignore TERM, requiring group escalation.
	script := fmt.Sprintf("#!/bin/sh\ntrap '' TERM\nsleep 60 &\necho \"$$ $!\" > %q\nwait\n", marker)
	b460Write(t, reviewer, script)
	if err := os.Chmod(reviewer, 0755); err != nil {
		t.Fatal(err)
	}
	ticket := f.ticket(t, "B1", "a.txt", "hello\nworld\n")
	log, err := os.Create(filepath.Join(f.tmpRoot, "B1130-worker.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd := exec.Command(bin, "worker", "--run", "r1", "--poll-ms", "10")
	cmd.Env = os.Environ()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var children []int
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if len(children) > 0 {
			_ = syscall.Kill(-children[0], syscall.SIGKILL)
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	deadline := time.Now().Add(15 * time.Second)
	for {
		data, _ := os.ReadFile(marker)
		if fields := strings.Fields(string(data)); len(fields) == 2 {
			for _, field := range fields {
				pid, _ := strconv.Atoi(field)
				if pid <= 1 {
					t.Fatalf("bad pid %q", field)
				}
				children = append(children, pid)
			}
			break
		}
		if time.Now().After(deadline) {
			data, _ := os.ReadFile(log.Name())
			t.Fatalf("reviewer never started: %s", data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	started := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		// Cleanup must not wait again for an already reaped worker.
		done <- err
		if err != nil {
			t.Fatalf("worker exit: %v", err)
		}
	// Hang guard is five times the configured two-second TERM grace.
	case <-time.After(10 * time.Second):
		t.Fatal("busy worker did not exit within ten seconds of SIGTERM")
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second || elapsed < session.KillGraceMs*time.Millisecond {
		t.Fatalf("stop took %s; want the two-second TERM grace preserved and exit within ten seconds", elapsed)
	}
	for _, pid := range children {
		out, _ := testexec.Command(t, "/bin/ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
		if state := strings.TrimSpace(string(out)); state != "" && !strings.HasPrefix(state, "Z") {
			t.Errorf("reviewer process %d still alive: %s", pid, state)
		}
	}
	children = nil // no cleanup signals to PIDs already reaped
	rows, _ := os.ReadFile(filepath.Join(f.home, ".code-forge", "ledger", "unit.jsonl"))
	count := 0
	for _, row := range strings.Split(string(rows), "\n") {
		if strings.Contains(row, `"event":"worker.exit"`) && strings.Contains(row, `"reason":"signal"`) && strings.Contains(row, `"mac":"`) {
			var value map[string]any
			if err := json.Unmarshal([]byte(row), &value); err != nil {
				t.Fatal(err)
			}
			verified, err := sign.VerifyRow(value, f.key)
			if err != nil || !verified.OK {
				t.Fatalf("invalid exit signature: %v %v", verified, err)
			}
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want one signed signal exit row, got %d: %s", count, rows)
	}
	entries, _ := filepath.Glob(filepath.Join(f.root, ".code-forge", "workers", "*.json"))
	if len(entries) != 0 {
		t.Fatalf("worker announcement retained: %v", entries)
	}
	// A second worker must acquire both the worker admission and file ticket lock.
	b460Write(t, reviewer, fmt.Sprintf(b489FakeClaude, filepath.Join(f.tmpRoot, "r1", "pids"), f.pidsSeen))
	next := exec.Command(bin, "worker", "--run", "r1", "--once")
	next.Env = os.Environ()
	next.Stdout, next.Stderr = log, log
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	nextDone := make(chan error, 1)
	go func() { nextDone <- next.Wait() }()
	select {
	case err := <-nextDone:
		if err != nil {
			data, _ := os.ReadFile(log.Name())
			t.Fatalf("replacement worker: %v: %s", err, data)
		}
	// Hang guard leaves fivefold headroom over the 10s process-start/git probes
	// used while acquiring the replacement worker and ticket locks.
	case <-time.After(50 * time.Second):
		_ = next.Process.Kill()
		<-nextDone
		t.Fatal("replacement worker could not acquire released locks")
	}
	if got := f.results(t, ticket); got != 1 {
		t.Fatalf("replacement completed %d reviews for %s, want 1", got, ticket)
	}
	data, err := os.ReadFile(filepath.Join(f.root, ".code-forge", "queue", ticket+".done"))
	if err != nil || !strings.Contains(string(data), `"status":"reviewed"`) {
		t.Fatalf("replacement did not finish ticket: %s %v", data, err)
	}
}
