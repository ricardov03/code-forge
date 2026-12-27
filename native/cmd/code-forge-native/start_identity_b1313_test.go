package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/healq"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testslot"
	"github.com/ricardov03/code-forge/native/worker"
)

// B1313: who a process is does not depend on the time zone. Each test starts
// its own child processes, and TZ is set only for this test process.

const b1313Home = "America/Santo_Domingo"

var b1313Zones = []string{"Asia/Tokyo", "Asia/Kolkata"}

// The child of b1313Worker only waits for its input, before any test starts.
func init() {
	if os.Getenv("B1313_WORKER") == "1" {
		_, _ = os.Stdin.Read(make([]byte, 1))
		os.Exit(0)
	}
}

// b1313Worker starts a child whose command line is the worker of run id. The
// child is this test binary: macOS hides the environment of /bin/bash, and a
// worker with a hidden environment stops every temp folder sweep (B1391).
func b1313Worker(t *testing.T, id string) *exec.Cmd {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := &exec.Cmd{Path: self, Args: []string{"code-forge-native", "worker", "--run", id}, Dir: dir,
		Env: []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "B1313_WORKER=1"}, SysProcAttr: &syscall.SysProcAttr{Setpgid: true}}
	if _, err := cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	b1313Start(t, cmd)
	return cmd
}

// b1313Start starts cmd and reaps it, so a stopped child is gone at once.
func b1313Start(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
}

func b1313Runs(cmd *exec.Cmd) bool { return syscall.Kill(cmd.Process.Pid, 0) == nil }

func b1313Gone(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if !b1313Runs(cmd) {
			return
		}
	}
	t.Fatalf("pid %d still runs", cmd.Process.Pid)
}

// b1313Text is the local start text of pid in zone, moved by shift.
func b1313Text(t *testing.T, zone string, pid int, shift time.Duration) string {
	t.Helper()
	cmd := exec.Command("/bin/ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C", "TZ="+zone)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	const layout = "Mon Jan 2 15:04:05 2006"
	at, err := time.Parse(layout, strings.Join(strings.Fields(string(out)), " "))
	if err != nil {
		t.Fatal(err)
	}
	return at.Add(shift).Format(layout)
}

// b1313OtherToken is a well formed start token that is not the one of pid.
func b1313OtherToken(t *testing.T, pid int) string {
	t.Helper()
	token, _ := testslot.ProcessStart(pid)
	if token == "" {
		t.Skip("this platform has no start token")
	}
	last := token[len(token)-1]
	return token[:len(token)-1] + string('0'+(last-'0'+1)%10)
}

func b1313Write(t *testing.T, file string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// b1313Announced writes the queue records of a worker that is silent for an
// hour, so only its start says whether it lives.
func b1313Announced(t *testing.T, root, run string, pid int, start, token string) {
	t.Helper()
	old := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	w := map[string]any{"pid": pid, "start_time": start, "run": run, "started_at": old, "heartbeat_at": old}
	if token != "" {
		w["start_token"] = token
	}
	b1313Write(t, filepath.Join(root, ".code-forge", "workers", fmt.Sprintf("%d-%s.json", pid, start)), w)
	b1313Write(t, filepath.Join(root, ".code-forge", "queue", "worker.json"), w)
}

func b1313Git(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
}

// b1313Seen asks every reader of the run and queue records about the worker
// pid of run r-test.
func b1313Seen(t *testing.T, f runFixture, pid int) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	record, err := state.ReadRun(f.home, "r-test")
	if err != nil {
		t.Fatal(err)
	}
	code, out, errs := runVerbCall(t, "status", "--run", "r-test")
	var status map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &status) != nil {
		t.Fatalf("run status = %d %q %q", code, out, errs)
	}
	seen["run status"] = status["worker_live"] == true
	pin, _ := record.Get("worker").(ledger.Object)
	seen["pin"] = rwlPinAlive(pin)
	check, _ := runCheckPin(record.Get("workers"), record.Get("workers") != nil, record.Get("worker"))
	seen["run end pin check"] = check.ok
	event, _ := blockclose.Pin(record, nil, statusStart)
	seen["block close pin check"] = event == ""

	live, err := worker.Live(f.workspace, worker.LiveOpts{Pid: pid}, worker.Probes{})
	if err != nil {
		t.Fatal(err)
	}
	seen["queue"] = live != nil
	data, err := os.ReadFile(filepath.Join(f.workspace, ".code-forge", "queue", "worker.json"))
	if err != nil {
		t.Fatal(err)
	}
	w, err := ledger.ParseObject(data)
	if err != nil {
		t.Fatal(err)
	}
	ours, decided := reviewWaitWorkerLive(context.Background(), w, time.Now().Add(10*time.Second))
	seen["review wait"] = ours && decided
	seen["run start"] = runWorkerLiveAtBoot(w)
	unpinned := f.read(t, "r-test")
	delete(unpinned, "worker")
	delete(unpinned, "workers")
	warnings, _ := statusWorkerWarnings(unpinned)
	seen["status warning"] = len(warnings) == 1
	return seen
}

func b1313WantAll(t *testing.T, zone string, seen map[string]bool, want bool) {
	t.Helper()
	for reader, alive := range seen {
		if alive != want {
			t.Errorf("TZ=%s: %s sees the worker as alive = %v, want %v", zone, reader, alive, want)
		}
	}
}

// b1313Orphans is what a sweep dry run lists for a child of init whose owner
// is the live pid, recorded with the start text recorded.
func b1313Orphans(t *testing.T, owner int, recorded string) string {
	t.Helper()
	const child = 2147480000
	home, _ := b486Env(t, nil, nil)
	rows := []runProc{
		{uid: os.Getuid(), pid: child, ppid: 1, state: "S", start: "Mon Jan 1 00:00:00 2001", command: "sh -c long-task"},
		{uid: os.Getuid(), pid: owner, ppid: 4242, state: "S", start: b1313Text(t, os.Getenv("TZ"), owner, 0), command: "owner"},
	}
	runReadProcesses = func() []runProc { return append([]runProc{}, rows...) }
	runReadEnv = func(p runProc) map[string]string {
		if p.pid != child {
			return nil
		}
		return map[string]string{"HOME": home, "CODE_FORGE_OWNER_PID": strconv.Itoa(owner), "CODE_FORGE_OWNER_START_TIME": recorded}
	}
	code, out, errs, err := b486Call(t)
	if code != 0 || err != nil {
		t.Fatalf("sweep = %d %q %q %v", code, out, errs, err)
	}
	listed := strings.Contains(out, strconv.Itoa(child))
	if items := len(runSweepItems(home)) > 0; items != listed {
		t.Errorf("run start's sweep lists the child = %v, the sweep verb = %v", items, listed)
	}
	return out
}

// TestB1313LiveAcrossTimeZones: records that this version writes in one time
// zone name the same live process in every other one.
func TestB1313LiveAcrossTimeZones(t *testing.T) {
	t.Run("run record and queue", func(t *testing.T) {
		t.Setenv("TZ", b1313Home)
		f := newRunFixture(t)
		b1313Git(t, f.workspace)
		w := b1313Worker(t, "r-test")
		pid := w.Process.Pid
		f.record(t, "r-test", "active", `,"blocks":{}`)
		if _, err := runPinLocked(f.home, "r-test", float64(pid), false); err != nil {
			t.Fatal(err)
		}
		silent := worker.Probes{Now: func() time.Time { return time.Now().Add(-time.Hour) }}
		if _, err := worker.Announce(f.workspace, pid, "r-test", silent); err != nil {
			t.Fatal(err)
		}
		for _, zone := range append([]string{b1313Home}, b1313Zones...) {
			t.Setenv("TZ", zone)
			b1313WantAll(t, zone, b1313Seen(t, f, pid), true)
		}
		// The worker pinned in another zone is still proven, so it is stopped.
		code, out, errs := runVerbCall(t, "end", "--run", "r-test")
		if code != 0 || out != "run r-test ended\n" || errs != "" {
			t.Fatalf("run end = %d %q %q", code, out, errs)
		}
		b1313Gone(t, w)
		if rows := f.rows(t); rows[len(rows)-1]["worker_check"] != "ok" || rows[len(rows)-1]["worker_stopped"] != true {
			t.Fatalf("rows: %#v", rows)
		}
	})
	t.Run("locks", func(t *testing.T) {
		t.Setenv("TZ", b1313Home)
		t.Setenv("HOME", t.TempDir())
		lock, err := filelock.TryLock("b1313", filelock.Options{})
		if err != nil || !lock.OK {
			t.Fatalf("first lock = %v %v", lock.OK, err)
		}
		defer lock.Release()
		file, err := filelock.Path("b1313")
		if err != nil {
			t.Fatal(err)
		}
		for _, zone := range b1313Zones {
			t.Setenv("TZ", zone)
			if second, err := filelock.TryLock("b1313", filelock.Options{}); err != nil || second.OK {
				t.Errorf("TZ=%s: the lock of a live process was taken (%v)", zone, err)
			}
			if _, outcome := healq.Reap(os.Getenv("HOME"), "lock b1313 is locked ("+file+")"); outcome != "kept: owner alive" {
				t.Errorf("TZ=%s: the queue reaper answers %q for the lock of a live process", zone, outcome)
			}
		}
	})
	t.Run("temp roots and their children", func(t *testing.T) {
		t.Setenv("TZ", b1313Home)
		base := t.TempDir()
		if err := os.Chmod(base, 0o700); err != nil {
			t.Fatal(err)
		}
		owned := filepath.Join(base, "r-owned")
		if err := os.Mkdir(owned, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := contextWriteOwner(owned); err != nil {
			t.Fatal(err)
		}
		child := b1313Worker(t, "r-child")
		b748DeadRoot(t, base, "r-dead")
		if err := session.RegisterPid(filepath.Join(base, "r-dead", "pids"), child.Process.Pid, "bash"); err != nil {
			t.Fatal(err)
		}
		started := b1313Text(t, b1313Home, os.Getpid(), 0)
		for _, zone := range b1313Zones {
			t.Setenv("TZ", zone)
			if state := runOwnerState(owned); state != "alive" {
				t.Errorf("TZ=%s: the owner of the temp root is %q", zone, state)
			}
			if worker.OwnerDead(map[string]string{"CODE_FORGE_OWNER_PID": strconv.Itoa(os.Getpid()), "CODE_FORGE_OWNER_START_TIME": started}) {
				t.Errorf("TZ=%s: the owner of a lane is seen as dead", zone)
			}
			if out := b1313Orphans(t, os.Getpid(), started); strings.Contains(out, "2147480000") {
				t.Errorf("TZ=%s: the sweep lists the child of a live owner:\n%s", zone, out)
			}
		}
		b1313RealTable(t)
		runSweepRoots(base)
		if _, err := os.Stat(owned); err != nil {
			t.Errorf("the temp root of a live process was removed: %v", err)
		}
		b1313Gone(t, child) // registered in another zone, still proven
	})
}

var (
	b1313Processes = runReadProcesses
	b1313Environ   = runReadEnv
)

// b1313RealTable undoes b486Env's process table for the rest of the test.
func b1313RealTable(t *testing.T) {
	t.Helper()
	runReadProcesses, runReadEnv = b1313Processes, b1313Environ
}

// TestB1313OldRecordStaysAlive: a record of an older version has only the
// local start text. It keeps its live process alive after the upgrade, also
// when the time zone changed; so does a record that lost its token because an
// older version rewrote it, and one whose token cannot be read.
func TestB1313OldRecordStaysAlive(t *testing.T) {
	for _, token := range []string{"", "windows:12"} {
		t.Run("token "+strconv.Quote(token), func(t *testing.T) {
			for _, zone := range append([]string{b1313Home}, b1313Zones...) {
				t.Setenv("TZ", zone)
				f := newRunFixture(t)
				b1313Git(t, f.workspace)
				w := b1313Worker(t, "r-test")
				pid := w.Process.Pid
				old := b1313Text(t, b1313Home, pid, 0)
				// An older version writes no start_token key at all.
				// The pin and the owner of a ledger append lock (ledger.appendOwner)
				// both hold pid and started_at; the queue reaper reads that key too.
				field := ""
				owner := map[string]any{"pid": pid, "started_at": old}
				if token != "" {
					field = fmt.Sprintf(`,"start_token":%q`, token)
					owner["start_token"] = token
				}
				f.record(t, "r-test", "active", fmt.Sprintf(`,"blocks":{},"worker":{"pid":%d,"started_at":%q%s}`, pid, old, field))
				b1313Announced(t, f.workspace, "r-test", pid, old, token)
				b1313WantAll(t, zone, b1313Seen(t, f, pid), true)

				lock := filepath.Join(f.home, ".code-forge", "ledger", "unit.append.lock")
				b1313Write(t, lock, owner)
				if _, outcome := healq.Reap(f.home, "ledger unit is locked ("+lock+")"); outcome != "kept: owner alive" {
					t.Errorf("TZ=%s: the queue reaper answers %q", zone, outcome)
				}
				if zone == b1313Zones[0] { // waits the 5 s of the ledger lock
					if _, err := ledger.AppendObject(filepath.Dir(lock), "unit", ledger.Object{{Key: "event", Value: "x"}}, 1<<20); err == nil {
						t.Errorf("TZ=%s: the ledger lock of a live process was taken", zone)
					}
				}
				if err := os.Remove(lock); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}

				// The command of the process is the second fact: it is the worker
				// of exactly this run, so run end may stop it.
				code, out, errs := runVerbCall(t, "end", "--run", "r-test")
				if code != 0 || out != "run r-test ended\n" || errs != "" {
					t.Fatalf("TZ=%s: run end = %d %q %q", zone, code, out, errs)
				}
				b1313Gone(t, w)
			}
		})
	}
	t.Run("a worker that handed over keeps its entry", func(t *testing.T) {
		t.Setenv("TZ", b1313Home)
		root := t.TempDir()
		w := b1313Worker(t, "r-test")
		self, err := worker.Announce(root, w.Process.Pid, "r-test", worker.Probes{})
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := worker.AnnounceHandOver(root, self, worker.Probes{}); err != nil || !ok {
			t.Fatalf("hand-over = %v %v", ok, err)
		}
		for _, zone := range b1313Zones {
			t.Setenv("TZ", zone)
			if live, err := worker.Live(root, worker.LiveOpts{Pid: w.Process.Pid}, worker.Probes{}); err != nil || live == nil {
				t.Errorf("TZ=%s: no live worker after the hand-over (%v)", zone, err)
			}
		}
	})
}

var b1313Left = regexp.MustCompile(`pid \d+ stays running: .*no signal was sent`)

// TestB1313ReusedPidIsNeverSignalled: a start that does not match is another
// process, and one that matches only apart from a time zone is no proof.
func TestB1313ReusedPidIsNeverSignalled(t *testing.T) {
	const run = "r-test"
	for _, tc := range []struct {
		name  string
		serve string // the run in the command of the live process
		zone  string // of the recorded text
		shift time.Duration
		token func(*testing.T, int) string
		left  bool // the process is named as left running
	}{
		{"another start", run, b1313Home, 7 * time.Minute, nil, false},
		{"a second later", run, b1313Home, time.Second, nil, false},
		{"more than any time zone apart", run, b1313Home, 27 * time.Hour, nil, false},
		{"same text, another token", run, b1313Home, 0, b1313OtherToken, false},
		{"zone apart, worker of another run", "r-test-2", b1313Zones[0], 0, nil, true},
		{"same text, unusable token, worker of another run", "r-test-2", b1313Home, 0, func(*testing.T, int) string { return "windows:12" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TZ", b1313Home)
			f := newRunFixture(t)
			b1313Git(t, f.workspace)
			w := b1313Worker(t, tc.serve)
			pid := w.Process.Pid
			text, token := b1313Text(t, tc.zone, pid, tc.shift), ""
			if tc.token != nil {
				token = tc.token(t, pid)
			}
			f.record(t, run, "active", fmt.Sprintf(`,"blocks":{},"worker":{"pid":%d,"started_at":%q,"start_token":%q}`, pid, text, token))
			b1313Announced(t, f.workspace, run, pid, text, token)
			b1313WantAll(t, b1313Home, b1313Seen(t, f, pid), tc.left)

			if killed := rvfReapWorkers(f.home, f.workspace, run); killed != 0 || !b1313Runs(w) {
				t.Fatalf("the review clean-up stopped a process that is not proven ours (killed %d)", killed)
			}
			code, out, errs := runVerbCall(t, "end", "--run", run)
			if code != 0 || out != "run r-test ended\n" {
				t.Fatalf("run end = %d %q %q", code, out, errs)
			}
			if named := b1313Left.MatchString(errs); named != tc.left {
				t.Errorf("run end names the process left running = %v, want %v: %q", named, tc.left, errs)
			}

			base := t.TempDir()
			if err := os.Chmod(base, 0o700); err != nil {
				t.Fatal(err)
			}
			b748DeadRoot(t, base, "r-dead")
			b1313Write(t, filepath.Join(base, "r-dead", "pids", strconv.Itoa(pid)+".json"), map[string]any{"pid": pid, "start_time": text, "start_token": token})
			runSweepRoots(base)
			time.Sleep(200 * time.Millisecond)
			if !b1313Runs(w) {
				t.Fatal("a signal went to a process that is not proven ours")
			}
		})
	}
	t.Run("a sweep can read the environment of the worker", func(t *testing.T) {
		w := b1313Worker(t, run)
		var env map[string]string
		for _, p := range b736Processes(t) {
			if p.PID == w.Process.Pid {
				env = worker.ReadProcessEnv(p)
			}
		}
		if env["HOME"] != w.Dir {
			t.Fatalf("the environment of the worker reads as %v, want HOME=%s", env, w.Dir)
		}
	})
	t.Run("the owner of an orphan", func(t *testing.T) {
		t.Setenv("TZ", b1313Home)
		if out := b1313Orphans(t, os.Getpid(), b1313Text(t, b1313Home, os.Getpid(), 7*time.Minute)); !strings.Contains(out, "2147480000") {
			t.Errorf("the child of a dead owner whose pid was reused is not listed:\n%s", out)
		}
	})
}
