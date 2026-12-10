package worker

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

// The worker in the initial snapshot exits before its environment is read.
// No real process is selected or signalled by this scan.
func b1299ExitedWorkerScan() LeakScan {
	p := ProcInfo{UID: os.Getuid(), PID: 2147483600, State: "S", Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run b1299"}
	reads := 0
	return LeakScan{
		Processes: func() []ProcInfo {
			if reads > 0 {
				reads++
				// A dying worker can remain non-zombie briefly even after
				// its environment becomes unreadable.
				if reads > 2 {
					return []ProcInfo{}
				}
			}
			return []ProcInfo{p}
		},
		ReadEnv: func(ProcInfo) map[string]string { reads++; return nil },
		Signal:  func(int, syscall.Signal) error { return fmt.Errorf("must not signal an unverified worker") },
	}
}

func TestB1299CleanupIgnoresExitedWorker(t *testing.T) {
	t.Run("reparented-worker", func(t *testing.T) {
		dir := t.TempDir()
		p := ProcInfo{UID: os.Getuid(), PID: 2147483600, PPID: 42, State: "S", Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run b1299"}
		reads, signals := 0, 0
		scan := LeakScan{
			Processes: func() []ProcInfo {
				q := p
				if reads > 0 {
					q.PPID = 1
				}
				return []ProcInfo{q}
			},
			ReadEnv: func(q ProcInfo) map[string]string {
				reads++
				// EnvFromPs rejects the old PPID after the launcher exits.
				if q.PPID != 1 {
					return nil
				}
				return map[string]string{"HOME": filepath.Join(filepath.Dir(dir), "b1299-unrelated-home")}
			},
			Signal: func(int, syscall.Signal) error { signals++; return nil },
		}
		if err := scan.CleanDir(dir, true); err != nil {
			t.Fatalf("unrelated reparented worker blocked cleanup: %v", err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) || signals != 0 {
			t.Fatalf("TMPDIR err=%v signals=%d, want absent and zero signals", err, signals)
		}
	})
	for _, name := range []string{"unreadable-live-worker", "failed-confirmation"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := ProcInfo{UID: os.Getuid(), PID: 2147483600, State: "S", Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run b1299"}
			reads, signals := 0, 0
			scan := LeakScan{
				Processes: func() []ProcInfo {
					reads++
					if name == "failed-confirmation" && reads > 1 {
						return nil
					}
					return []ProcInfo{p}
				},
				ReadEnv: func(ProcInfo) map[string]string { return nil },
				Signal:  func(int, syscall.Signal) error { signals++; return nil },
			}
			if err := scan.CleanDir(dir, true); err == nil {
				t.Fatal("unverified live worker allowed directory removal")
			}
			if _, err := os.Stat(dir); err != nil || signals != 0 {
				t.Fatalf("protected directory err=%v signals=%d, want present and zero signals", err, signals)
			}
		})
	}
	dir := filepath.Join(t.TempDir(), "b1299-tmpdir")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := b1299ExitedWorkerScan().CleanDir(dir, true); err != nil {
		t.Fatalf("worker exited between snapshot and environment read: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("exited worker retained TMPDIR: %v", err)
	}
}

// TestB1265B753SweepsStaleDirs in cmd/code-forge-native covers the real
// b753Main handler. This isolated regression forces CleanDir's snapshot/env
// race under SIGTERM: the handler cannot delete anything without CleanDir,
// and base CleanDir leaves TMPDIR behind after Wait (3/3 assertion failures).
func TestB1299SigtermRemovesTmpdirBeforeExit(t *testing.T) {
	if dir := os.Getenv("CODE_FORGE_B1299_SIGTERM_DIR"); dir != "" {
		stopped := make(chan os.Signal, 1)
		signal.Notify(stopped, syscall.SIGTERM)
		fmt.Println("b1299-ready")
		// Bound the child's lifetime even if its parent test binary dies.
		select {
		case <-stopped:
			if err := b1299ExitedWorkerScan().CleanDir(dir, true); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			os.Exit(1)
		case <-time.After(20 * time.Second):
			_ = os.RemoveAll(dir)
			os.Exit(2)
		}
	}
	dir := filepath.Join(t.TempDir(), "b1299-signal-tmpdir")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := testexec.CommandTimeout(t, 30*time.Second, os.Args[0], "-test.run=^TestB1299SigtermRemovesTmpdirBeforeExit$", "-test.count=1")
	c.Env = append(os.Environ(), "TMPDIR="+dir, "CODE_FORGE_B1299_SIGTERM_DIR="+dir)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	stdout, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() { _ = c.Process.Kill(); _ = c.Wait() }
	t.Cleanup(stop)
	defer stop()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "b1299-ready\n" {
		t.Fatalf("child readiness=%q err=%v", line, err)
	}
	if err := c.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	if c.ProcessState.ExitCode() != 1 {
		t.Fatalf("SIGTERM exit=%v stderr=%s", c.ProcessState, &stderr)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("SIGTERM left TMPDIR after Wait: %v; cleanup: %s", err, &stderr)
	}
}
