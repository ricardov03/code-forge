package session

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The child is a worker with four tickets; Exec is a fake provider. Workers
// share only HOME and the provider's event log, not a Go semaphore.
func TestB1112ReviewMachineSlots(t *testing.T) {
	if os.Getenv("B1112_WORKER") != "" {
		b1112Tickets(t)
		return
	}
	for _, limit := range []int{4, 1} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			home := t.TempDir()
			var cmds []*exec.Cmd
			var outputs [3]strings.Builder
			for i := 0; i < 3; i++ {
				cmd := exec.Command(os.Args[0], "-test.run=^TestB1112ReviewMachineSlots$")
				cmd.Env = b1112Env(home, "B1112_WORKER=1", "B1112_LIMIT="+strconv.Itoa(limit))
				cmd.Stdout = &outputs[i]
				cmd.Stderr = &outputs[i]
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				cmds = append(cmds, cmd)
				t.Cleanup(func() {
					if cmd.ProcessState == nil {
						_ = cmd.Process.Signal(syscall.SIGTERM)
						_ = cmd.Wait()
					}
				})
			}
			for i, cmd := range cmds {
				if err := cmd.Wait(); err != nil {
					t.Fatalf("worker %d: %v %s", i, err, &outputs[i])
				}
			}
			data, err := os.ReadFile(filepath.Join(home, "events"))
			if err != nil {
				t.Fatal(err)
			}
			live, peak, starts := 0, 0, 0
			for _, event := range strings.Fields(string(data)) {
				if event == "start" {
					live++
					starts++
				} else {
					live--
				}
				if live > peak {
					peak = live
				}
				if live < 0 {
					t.Fatal("unpaired provider exit")
				}
			}
			if starts != 12 || live != 0 || peak > limit || peak < 1 {
				t.Fatalf("12 tickets, limit %d: starts=%d live=%d peak=%d", limit, starts, live, peak)
			}
		})
	}
}

func b1112Env(home string, extra ...string) []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "HOME=") && !strings.HasPrefix(e, "CODE_FORGE_RUN_ID=") && !strings.HasPrefix(e, "B1112_") {
			env = append(env, e)
		}
	}
	return append(append(env, "HOME="+home), extra...)
}

func b1112Event(t *testing.T, home, event string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(home, "events"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if _, err = fmt.Fprintln(f, event); err != nil {
		t.Fatal(err)
	}
}
func b1112Tickets(t *testing.T) {
	home := os.Getenv("HOME")
	limit, _ := strconv.Atoi(os.Getenv("B1112_LIMIT"))
	o, _ := testSetup(t)
	if limit != 4 {
		o.Cfg["review"] = map[string]any{"machine_parallel": float64(limit)}
	}
	o.RunGateClear = true
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := Spawn(o, Deps{Home: home, Exec: func(execOpts) execResult {
				b1112Event(t, home, "start")
				time.Sleep(250 * time.Millisecond)
				b1112Event(t, home, "end")
				return execResult{OK: true, Code: 0.0, Stdout: `{"result":"ok"}`}
			}})
			if err != nil || res.Get("status") != "ok" {
				t.Errorf("Spawn: %v %v", res, err)
			}
		}()
	}
	wg.Wait()
}

func TestB1112ReviewMachineCrash(t *testing.T) {
	if os.Getenv("B1112_CRASH") != "" {
		o, _ := testSetup(t)
		o.RunGateClear = true
		o.Cfg["review"] = map[string]any{"machine_parallel": float64(1)}
		_, err := Spawn(o, Deps{Exec: func(execOpts) execResult {
			slots, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".code-forge", "queue", "review", "*.lock"))
			if len(slots) != 1 {
				t.Fatalf("live reviewer must hold one slot, got %v", slots)
			}
			f, err := os.OpenFile(slots[0], os.O_RDWR, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
				t.Fatal("provider slot is not locked")
			}
			if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "held"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(5 * time.Second); ; {
				if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "exit")); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("parent did not release crashed holder")
				}
				time.Sleep(100 * time.Millisecond)
			}
			os.Exit(19)
			return execResult{}
		}})
		t.Fatalf("holder did not exit: %v", err)
	}
	home := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestB1112ReviewMachineCrash$")
	cmd.Env = b1112Env(home, "B1112_CRASH=1")
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	var childErr error
	go func() { childErr = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Signal(syscall.SIGTERM)
			<-exited
		}
	})
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(home, "held")); err == nil {
			break
		}
		select {
		case <-exited:
			t.Fatalf("holder never acquired slot: %v %s", childErr, &output)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("holder did not become ready")
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Setenv("HOME", home)
	o, _ := testSetup(t)
	o.RunGateClear = true
	o.TimeoutMs = 2000
	o.Cfg["review"] = map[string]any{"machine_parallel": float64(1)}
	called := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		_, err := Spawn(o, Deps{Exec: func(execOpts) execResult {
			close(called)
			return execResult{OK: true, Code: 0.0, Stdout: `{"result":"ok"}`}
		}})
		finished <- err
	}()
	select {
	case <-called:
		t.Fatal("waiter ran while the holder was alive")
	case <-time.After(150 * time.Millisecond):
	}
	if err := os.WriteFile(filepath.Join(home, "exit"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("holder did not exit")
	}
	if e, ok := childErr.(*exec.ExitError); !ok || e.ExitCode() != 19 {
		t.Fatalf("crashed holder: %v %s", childErr, &output)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("exited holder retained slot: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiting review did not acquire released slot within one second")
	}
}
