package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testslot"
)

// b1399Readings is one probe at a macOS pressure level, over the limits or not.
func b1399Readings(level int, short bool) testslot.Resources {
	swap := 30
	if short {
		swap = 94
	}
	var r testslot.Resources
	text := fmt.Sprintf(`{"Known":true,"FreeBytes":4096,"SwapUsed":%d,"SwapTotal":100,"CompressorBytes":20,"TotalBytes":100,"PressureLevel":%d}`, swap, level)
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		panic(err)
	}
	return r
}

// b1399Host fakes the readings and gives the machine a private HOME.
func b1399Host(t *testing.T, r testslot.Resources) (queue string) {
	t.Helper()
	b1394Probe(t, func() testslot.Resources { return r })
	coderBackgroundWait = 2 * time.Second // b1394Probe restores it
	home := t.TempDir()
	t.Setenv("HOME", home)
	return filepath.Join(home, ".code-forge", "queue")
}

type b1399Coder struct {
	opts Opts
	deps Deps
	dir  string
}

// b1399NewCoder is a coder whose fake CLI writes its pid and then lives until
// the file "stop" appears in dir (or about a minute, so a broken test leaves nothing).
func b1399NewCoder(dir string, background bool) (*b1399Coder, error) {
	prompt, bin := filepath.Join(dir, "brief.md"), filepath.Join(dir, "claude")
	if err := os.WriteFile(prompt, []byte("code this\n"), 0o600); err != nil {
		return nil, err
	}
	script := fmt.Sprintf("#!/bin/sh\necho $$ > '%[1]s/pid.tmp'\nmv '%[1]s/pid.tmp' '%[1]s/pid'\ni=0\nwhile [ ! -e '%[1]s/stop' ] && [ $i -lt 1500 ]; do i=$((i+1)); sleep 0.02; done\n", dir)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		return nil, err
	}
	return &b1399Coder{dir: dir,
		opts: Opts{Cfg: testCfg(), Level: "L1", Role: "coder", PromptPath: prompt, RunRoot: filepath.Join(dir, "root"), TimeoutMs: 60_000, Background: background},
		deps: Deps{Stderr: &strings.Builder{}, Bins: map[string]string{"claude": bin}, Environ: []string{"PATH=/usr/bin:/bin"},
			WriteRow: func(ledger.Object) error { return nil }}}, nil
}

func b1399Fake(t *testing.T, background bool) *b1399Coder {
	t.Helper()
	c, err := b1399NewCoder(t.TempDir(), background)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.stop)
	return c
}

func (c *b1399Coder) stop() { _ = os.WriteFile(filepath.Join(c.dir, "stop"), nil, 0o600) }

// pid waits for the fake CLI to run and returns its process id.
func (c *b1399Coder) pid(t *testing.T) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if data, err := os.ReadFile(filepath.Join(c.dir, "pid")); err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil || pid <= 1 {
				t.Fatalf("bad pid file %q", data)
			}
			return pid
		}
	}
	t.Fatal("the fake CLI never ran")
	return 0
}

func (c *b1399Coder) kill(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(c.pid(t), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

func (c *b1399Coder) start(t *testing.T) {
	t.Helper()
	res, err := Spawn(c.opts, c.deps)
	if err != nil || res.Get("status") != "started" {
		t.Fatalf("coder did not start: res=%v err=%v", res, err)
	}
	c.pid(t)
}

// b1399Refused is the refusal of a background coder that must not start now.
func b1399Refused(t *testing.T, wants ...string) {
	t.Helper()
	before := coderBackgroundWait
	coderBackgroundWait = 50 * time.Millisecond
	defer func() { coderBackgroundWait = before }()
	err := coderAdmission(Opts{Role: "coder", Background: true})
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Code != "forbidden" {
		t.Fatalf("background coder was not refused: %v", err)
	}
	for _, want := range append(wants, "coder-memory-wait: the coder was not started", "free=4096 bytes;", "swap=94/100 bytes", "\nnext: free memory") {
		if !strings.Contains(refusal.Message, want) {
			t.Fatalf("refusal misses %q: %s", want, refusal.Message)
		}
	}
}

// b1399Passes expects that a coder may start, now or as soon as the last holder is gone.
func b1399Passes(t *testing.T) {
	t.Helper()
	if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 5000}); err != nil {
		t.Fatalf("a coder that is alone at normal pressure did not pass: %v", err)
	}
}

func TestB1399LoneCoderStartsAtNormal(t *testing.T) {
	queue := b1399Host(t, b1399Readings(1, true))
	coderBackgroundWait = 200 * time.Millisecond
	capture := b1182CaptureStderr(t)
	for _, background := range []bool{false, true} {
		if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 200, Background: background}); err != nil {
			t.Fatalf("background=%v: lone coder at normal pressure did not start: %v", background, err)
		}
	}
	c := b1399Fake(t, true)
	c.start(t)
	if text := capture(); text != "" {
		t.Errorf("a coder that starts at once must print nothing, got: %s", text)
	}
	info, err := os.Lstat(filepath.Join(queue, "coder.lock"))
	if err != nil || info.Mode() != 0o600 {
		t.Errorf("lock file: info=%v err=%v, want a regular file with mode 0600", info, err)
	}
}

func TestB1399WarningStillWaits(t *testing.T) {
	for _, tc := range []struct {
		level       int
		text, other string
	}{
		{2, "pressure=warning(2)", "no"},
		{4, "pressure=critical(4)", "no"},
		{3, "pressure=unknown(3)", "no"},
		{0, "pressure=unknown;", "unknown"},
	} {
		t.Run(strconv.Itoa(tc.level), func(t *testing.T) {
			queue := b1399Host(t, b1399Readings(tc.level, true))
			capture := b1182CaptureStderr(t)
			if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 50}); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("lone coder did not wait: %v", err)
			}
			other := "another coder is running: " + tc.other
			for _, want := range []string{"coder admission: waiting for memory; free=4096 bytes;", tc.text, other, "need swap<=80% and compressor<=25%"} {
				if text := capture(); !strings.Contains(text, want) {
					t.Errorf("wait line misses %q: %s", want, text)
				}
			}
			b1399Refused(t, tc.text, other)
			if tc.level != 0 {
				return
			}
			// An unknown level touches nothing, also when memory is fine.
			coderResources = func() testslot.Resources { return b1399Readings(0, false) }
			b1399Passes(t)
			if _, err := os.Lstat(queue); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("an unknown level created the queue folder: %v", err)
			}
		})
	}
	t.Run("1", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, true))
		if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 50}); err != nil {
			t.Fatalf("control row: a lone coder at level 1 must pass: %v", err)
		}
	})
}

func TestB1399SecondCoderWaits(t *testing.T) {
	if mode := os.Getenv("B1399_HELPER"); mode != "" {
		b1399Helper(t, mode)
		return
	}
	const other = "another coder is running: yes"

	t.Run("a coder that entered without pressure counts", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, false))
		first := b1399Fake(t, true)
		first.start(t)
		coderResources = func() testslot.Resources { return b1399Readings(1, true) }
		b1399Refused(t, "pressure=normal(1)", other)
		coderResources = func() testslot.Resources { return b1399Readings(2, true) }
		b1399Refused(t, "pressure=warning(2)", other)
		coderResources = func() testslot.Resources { return b1399Readings(1, true) }

		// A foreground coder waits, says why, and starts when the first one ends.
		capture := b1182CaptureStderr(t)
		done := make(chan error, 1)
		go func() { done <- coderAdmission(Opts{Role: "coder", TimeoutMs: 10_000}) }()
		for deadline := time.Now().Add(5 * time.Second); !strings.Contains(capture(), other); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				first.stop()
				t.Fatalf("no wait line that names the other coder: err=%v stderr=%s", <-done, capture())
			}
		}
		select {
		case err := <-done:
			t.Fatalf("the second coder did not wait: %v", err)
		default:
		}
		first.stop()
		if err := <-done; err != nil {
			t.Fatalf("the second coder did not start after the first ended: %v", err)
		}
	})

	t.Run("a coder that passed as alone counts until it is killed", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, true))
		b1182CaptureStderr(t)
		first := b1399Fake(t, true)
		first.start(t) // Spawn returned: only the detached CLI holds the place
		b1399Refused(t, "pressure=normal(1)", other)
		first.kill(t)
		b1399Passes(t)
	})

	t.Run("coders without pressure run side by side", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, false))
		capture := b1182CaptureStderr(t)
		first, second := b1399Fake(t, true), b1399Fake(t, true)
		first.start(t)
		second.start(t)
		if text := capture(); text != "" {
			t.Errorf("no pressure must print nothing: %s", text)
		}
		coderResources = func() testslot.Resources { return b1399Readings(1, true) }
		first.kill(t)
		b1399Refused(t, other) // the second one still lives
		second.kill(t)
		b1399Passes(t)
	})

	t.Run("simultaneous starts in one process", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, true))
		coderBackgroundWait = 500 * time.Millisecond
		b1182CaptureStderr(t)
		coders := make([]*b1399Coder, 8)
		errs := make([]error, len(coders))
		for i := range coders {
			coders[i] = b1399Fake(t, true)
		}
		gate := make(chan struct{})
		var wg sync.WaitGroup
		for i, c := range coders {
			wg.Add(1)
			go func(i int, c *b1399Coder) {
				defer wg.Done()
				<-gate
				_, errs[i] = Spawn(c.opts, c.deps)
			}(i, c)
		}
		close(gate)
		wg.Wait()
		var winner *b1399Coder
		started, refused := 0, 0
		for i, err := range errs {
			var refusal *Error
			switch {
			case err == nil:
				started, winner = started+1, coders[i]
			case errors.As(err, &refusal) && refusal.Code == "forbidden" && strings.Contains(refusal.Message, "coder-memory-wait: the coder was not started"):
				refused++
			default:
				t.Errorf("coder %d failed for another reason than the refusal: %v", i, err)
			}
		}
		if started != 1 || refused != len(coders)-1 {
			t.Fatalf("started=%d refused=%d, want 1 and %d: %v", started, refused, len(coders)-1, errs)
		}
		winner.kill(t)
		b1399Passes(t)
	})

	t.Run("simultaneous starts in real processes", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, true))
		b1182CaptureStderr(t)
		coders := make([]*b1399Coder, 4)
		outs := make([]strings.Builder, len(coders))
		cmds := make([]*exec.Cmd, len(coders))
		for i := range coders {
			coders[i] = b1399Fake(t, true)
			cmds[i] = b1399Process(coders[i], "background")
			cmds[i].Stdout = &outs[i]
			if err := cmds[i].Start(); err != nil {
				t.Fatal(err)
			}
		}
		var winner *b1399Coder
		started, refused := 0, 0
		for i, cmd := range cmds {
			if err := cmd.Wait(); err != nil {
				t.Errorf("helper %d: %v: %s", i, err, outs[i].String())
			}
			if strings.Contains(outs[i].String(), "B1399 started") {
				started, winner = started+1, coders[i]
			}
			if strings.Contains(outs[i].String(), "B1399 refused") {
				refused++
			}
		}
		if started != 1 || refused != len(coders)-1 {
			t.Fatalf("started=%d refused=%d, want 1 and %d", started, refused, len(coders)-1)
		}
		b1399Refused(t, other)
		winner.kill(t)
		b1399Passes(t)
	})

	t.Run("a foreground CLI that outlives code-forge counts", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, true))
		b1182CaptureStderr(t)
		c := b1399Fake(t, false)
		cmd := b1399Process(c, "foreground")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() { _ = cmd.Wait(); close(ended) }()
		c.pid(t)
		b1399Refused(t, other)
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		<-ended
		b1399Refused(t, other)
		c.kill(t)
		b1399Passes(t)
	})

	t.Run("a foreground coder frees the place when it returns", func(t *testing.T) {
		b1399Host(t, b1399Readings(1, true))
		b1182CaptureStderr(t)
		c := b1399Fake(t, false)
		done := make(chan error, 1)
		go func() { _, err := Spawn(c.opts, c.deps); done <- err }()
		c.pid(t)
		b1399Refused(t, other)
		c.stop()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		b1399Passes(t)
	})

	t.Run("a start waits while another start is being decided", func(t *testing.T) {
		queue := b1399Host(t, b1399Readings(1, true))
		if err := os.MkdirAll(queue, 0o700); err != nil {
			t.Fatal(err)
		}
		gate, err := os.OpenFile(filepath.Join(queue, "coder.gate"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer gate.Close()
		if err := syscall.Flock(int(gate.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		capture := b1182CaptureStderr(t)
		b1399Refused(t, "pressure=normal(1)", "another coder is running: unknown")

		// Without pressure nothing has to be decided: the coder starts silently.
		before := len(capture())
		coderResources = func() testslot.Resources { return b1399Readings(1, false) }
		b1399Passes(t)
		if text := capture()[before:]; text != "" {
			t.Errorf("no pressure must print nothing, got: %s", text)
		}

		coderResources = func() testslot.Resources { return b1399Readings(1, true) }
		if err := gate.Close(); err != nil {
			t.Fatal(err)
		}
		b1399Passes(t)
	})
}

// b1399Process runs this test binary as a separate code-forge that starts c.
func b1399Process(c *b1399Coder, mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestB1399SecondCoderWaits$", "-test.count=1")
	cmd.Env = append(os.Environ(), "B1399_HELPER="+mode, "B1399_DIR="+c.dir)
	return cmd
}

func b1399Helper(t *testing.T, mode string) {
	coderResources = func() testslot.Resources { return b1399Readings(1, true) }
	coderBackgroundWait = 500 * time.Millisecond
	c, err := b1399NewCoder(os.Getenv("B1399_DIR"), mode == "background")
	if err != nil {
		t.Fatal(err)
	}
	if !c.opts.Background {
		c.opts.TimeoutMs = 20_000
	}
	_, err = Spawn(c.opts, c.deps)
	var refusal *Error
	switch {
	case err == nil:
		fmt.Println("B1399 started")
	case errors.As(err, &refusal) && strings.Contains(refusal.Message, "the coder was not started"):
		fmt.Println("B1399 refused")
	default:
		t.Fatal(err)
	}
}

func TestB1399LockFailureKeepsLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(t *testing.T, queue, lock string) error
	}{
		{"the lock is a folder", func(t *testing.T, queue, lock string) error { return os.MkdirAll(lock, 0o700) }},
		{"the queue folder is a file", func(t *testing.T, queue, lock string) error {
			if err := os.MkdirAll(filepath.Dir(queue), 0o700); err != nil {
				return err
			}
			return os.WriteFile(queue, nil, 0o600)
		}},
		{"the lock is a symlink", func(t *testing.T, queue, lock string) error {
			if err := os.MkdirAll(queue, 0o700); err != nil {
				return err
			}
			target := filepath.Join(filepath.Dir(queue), "target")
			t.Cleanup(func() {
				if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("the symlink was followed: %v", err)
				}
			})
			return os.Symlink(target, lock)
		}},
		{"the lock is not writable", func(t *testing.T, queue, lock string) error {
			if os.Geteuid() == 0 {
				t.Skip("root may write every file")
			}
			if err := os.MkdirAll(queue, 0o700); err != nil {
				return err
			}
			return os.WriteFile(lock, nil, 0o400)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			queue := b1399Host(t, b1399Readings(1, true))
			if err := tc.damage(t, queue, filepath.Join(queue, "coder.lock")); err != nil {
				t.Fatal(err)
			}
			capture := b1182CaptureStderr(t)
			const unknown = "another coder is running: unknown"
			if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 50}); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("a failed check started a coder: %v", err)
			}
			if text := capture(); !strings.Contains(text, unknown) {
				t.Errorf("wait line misses %q: %s", unknown, text)
			}
			b1399Refused(t, "pressure=normal(1)", unknown)

			// Without pressure the coder starts as before, with one line that says so.
			before := len(capture())
			coderResources = func() testslot.Resources { return b1399Readings(1, false) }
			b1399Passes(t)
			if text := capture()[before:]; strings.Count(text, "\n") != 1 || !strings.Contains(text, "other coders cannot see this one") {
				t.Errorf("want one line about the missing place, got: %q", text)
			}
		})
	}
	t.Run("the gate is a folder", func(t *testing.T) {
		queue := b1399Host(t, b1399Readings(1, true))
		if err := os.MkdirAll(filepath.Join(queue, "coder.gate"), 0o700); err != nil {
			t.Fatal(err)
		}
		b1182CaptureStderr(t)
		b1399Refused(t, "pressure=normal(1)", "another coder is running: unknown")
	})
}
