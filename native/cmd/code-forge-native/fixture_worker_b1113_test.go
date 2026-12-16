package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/testslot"
	"github.com/ricardov03/code-forge/native/worker"
)

// Scope is a freshly allocated fixture HOME or an exact test-built binary.
// No run-id-only match: unrelated tests and real runs can reuse names.
func b1113FixtureWorkers(t *testing.T, home, binary string) {
	t.Helper()
	// Workers survive a hard-killed fixture only for the shortened owner grace.
	t.Setenv("CODE_FORGE_REVIEW_OWNER_PID", strconv.Itoa(os.Getpid()))
	if token, _ := testslot.ProcessStart(os.Getpid()); token != "" {
		t.Setenv("CODE_FORGE_REVIEW_OWNER_TOKEN", token)
	}
	if start := filelock.ProcessStartTime(os.Getpid()); start != nil {
		t.Setenv("CODE_FORGE_REVIEW_OWNER_START_TIME", *start)
	}
	t.Setenv("CODE_FORGE_OWNER_GRACE", "1s")
	baseline := map[int]string{}
	for _, pid := range b1113FixtureProcesses(t, home, binary) {
		start, _ := testslot.ProcessStart(pid)
		baseline[pid] = start
	}
	t.Cleanup(func() {
		var fresh []int
		for _, pid := range b1113FixtureProcesses(t, home, binary) {
			start, _ := testslot.ProcessStart(pid)
			if baseline[pid] != start {
				fresh = append(fresh, pid)
			}
		}
		b1113StopWorkers(t, fresh...)
		for _, pid := range b1113FixtureProcesses(t, home, binary) {
			start, _ := testslot.ProcessStart(pid)
			if baseline[pid] != start {
				t.Errorf("fixture worker %d survived cleanup", pid)
			}
		}
	})
}

func b1113FixtureProcesses(t *testing.T, home, binary string) []int {
	t.Helper()
	read, pause := b1268FixturePS, b1268FixturePause
	if read == nil {
		read = b1268FixturePsOutput
	}
	if pause == nil {
		pause = time.Sleep
	}
	var out string
	var failures []string
	for attempt := 1; attempt <= 3; attempt++ {
		var err error
		out, err = read("-A", "-ww", "-o", "uid=,pid=,ppid=,stat=,rss=,lstart=,command=")
		if err == nil {
			break
		}
		failures = append(failures, fmt.Sprintf("attempt %d: %v", attempt, err))
		if attempt < 3 {
			pause(50 * time.Millisecond)
		}
	}
	if len(failures) == 3 {
		t.Errorf("fixture cleanup could not inspect processes after 3 attempts: %s", strings.Join(failures, "; "))
		return nil
	}
	var pids []int
	rows := worker.ParseProcesses(out)
	ppids := map[int]int{}
	for _, p := range rows {
		ppids[p.PID] = p.PPID
	}
	matched := map[int]bool{}
	for _, p := range rows {
		if p.UID != os.Getuid() || p.PID <= 1 || p.PID == os.Getpid() || strings.HasPrefix(p.State, "Z") {
			continue
		}
		// B1202: the same binary also runs as sibling shards (cf-gotest runs
		// one pkg.test several times at once). Only a descendant of this test,
		// or a detached process this test root owns (procguard's OwnedEnv
		// verdict), is this test's fixture.
		ownBinary := binary != "" && strings.HasPrefix(p.Command, binary+" ") &&
			(b1202Descends(ppids, p.PID, os.Getpid()) || procguard.Allowed(p.PID, syscall.SIGTERM))
		// Only inspect possible worker/serve processes, not arbitrary user programs.
		if !ownBinary && !strings.Contains(p.Command, "worker") && !strings.Contains(p.Command, "internal serve") && (home == "" || !strings.Contains(p.Command, filepath.Dir(home)+string(os.PathSeparator))) {
			continue
		}
		ownHome := false
		if home != "" {
			env := worker.ReadProcessEnv(p)
			actual, _ := filepath.EvalSymlinks(env["HOME"])
			want, _ := filepath.EvalSymlinks(home)
			ownHome = actual != "" && actual == want
		}
		if ownBinary || ownHome {
			pids = append(pids, p.PID)
			matched[p.PID] = true
		}
	}
	// Include descendants before stopping their parent: reviewer subprocesses
	// can have no fixture path in argv and can be reparented during shutdown.
	for changed := true; changed; {
		changed = false
		for _, p := range rows {
			if !matched[p.PID] && matched[p.PPID] && p.UID == os.Getuid() && !strings.HasPrefix(p.State, "Z") {
				matched[p.PID] = true
				pids = append(pids, p.PID)
				changed = true
			}
		}
	}
	return pids
}

// b1202Descends reports whether pid's parent chain reaches top (pid != top).
func b1202Descends(ppids map[int]int, pid, top int) bool {
	seen := map[int]bool{}
	for cur := pid; cur > 1 && !seen[cur]; {
		seen[cur] = true
		ppid, ok := ppids[cur]
		if !ok {
			return false
		}
		if ppid == top {
			return true
		}
		cur = ppid
	}
	return false
}

func b1113ReapFixture(t *testing.T, home, binary string) {
	t.Helper()
	b1113StopWorkers(t, b1113FixtureProcesses(t, home, binary)...)
	if left := b1113FixtureProcesses(t, home, binary); len(left) != 0 {
		t.Errorf("fixture workers survived cleanup: %v", left)
	}
}

// Start-time tokens prevent a stale pid from becoming a signal to its reuse.
// procguard adds the test-root check for direct and detached test children.
func b1113FixtureOwns(pid int, sig syscall.Signal) bool {
	owned, known := b1365FixtureOwnership(pid, sig)
	return owned && known
}

func b1113StopWorkers(t *testing.T, pids ...int) {
	t.Helper()
	owned := map[int]string{}
	for _, pid := range pids {
		if pid <= 1 || pid == os.Getpid() {
			continue
		}
		captured, gone, unknown := false, false, false
		for attempt := 0; attempt < 2; attempt++ {
			start, exited := b1365FixtureExitProbe(pid)
			gone = exited
			if gone {
				break
			}
			if start == "" {
				unknown = true
				continue
			}
			allowed, known := b1365FixtureOwnership(pid, syscall.SIGTERM)
			if allowed && known {
				owned[pid] = start
				captured = true
				break
			}
			unknown = !known
		}
		if !captured && !gone && unknown {
			t.Errorf("could not capture fixture worker pid %d identity/ownership after 2 probes", pid)
		}
	}
	b1113StopKnownWorkers(t, owned)
}

// The caller has already verified these exact native identities. Do not
// recapture them through a potentially incomplete process snapshot.
func b1113StopKnownWorkers(t *testing.T, owned map[int]string) {
	t.Helper()
	signalRoot := os.Getenv(procguard.Env)
	owns := b1113FixtureOwns
	signal := func(sig syscall.Signal) {
		for pid, start := range owned {
			now, gone := testslot.ProcessStart(pid)
			if gone || now != "" && now != start {
				delete(owned, pid)
				continue
			}
			if now == "" || !owns(pid, sig) && !owns(pid, sig) {
				continue // no permission to signal is not proof of exit
			}
			if err := b1265FixtureStopSignal(pid, sig); err != nil && err != syscall.ESRCH {
				now, gone = testslot.ProcessStart(pid)
				if gone || now != "" && now != start {
					delete(owned, pid)
				} else if err == syscall.EPERM && sig == syscall.SIGTERM && os.Getenv(procguard.Env) != signalRoot && !owns(pid, sig) {
					// The guard test explicitly revokes its test root before
					// TERM is delivered. That child belongs to the new scope,
					// unlike a failed ownership probe in this unchanged scope.
					delete(owned, pid)
				} else if err != syscall.EPERM {
					t.Errorf("stop fixture pid %d: %v", pid, err)
				}
			}
		}
	}
	wait := func(limit time.Duration) bool {
		for deadline := time.Now().Add(limit); ; {
			live := false
			for pid, start := range owned {
				now, gone := b1365FixtureExitProbe(pid)
				// Permission to send another signal can disappear during
				// shutdown (or a ps failure). Observe the captured native
				// identity until it exits; an unknown probe is still occupied.
				if !gone && (now == "" || now == start) {
					live = true
				} else {
					delete(owned, pid)
				}
			}
			if !live {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	signal(syscall.SIGTERM)
	if !wait(30 * time.Second) {
		signal(syscall.SIGKILL)
		if !wait(5 * time.Second) {
			t.Errorf("fixture workers survived TERM and KILL: %v", owned)
		}
	}
}

func TestB1113FixtureWorkerCleanup(t *testing.T) {
	if os.Getenv("B1113_WORKER") == "1" {
		stopped := make(chan os.Signal, 1)
		signal.Notify(stopped, syscall.SIGTERM)
		if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "ready"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stopped:
			if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "stopped"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Minute):
			t.Fatal("fixture child outlived its parent cleanup")
		}
		return
	}
	// The unrelated child has the same run id but a separate private HOME.
	parent := t
	outsider, outsiderDone := b1113StartChild(t, parent, t.TempDir())
	for _, scope := range []string{"home", "binary"} {
		var child *exec.Cmd
		var done <-chan struct{}
		if !t.Run(scope, func(t *testing.T) {
			home := t.TempDir()
			registry := ""
			if scope == "home" {
				f := b553Fixture(t, "approve")
				home = f.home
				registry = filepath.Join(f.repo, ".code-forge", "workers", "*.json")
			} else {
				b1113FixtureWorkers(t, "", os.Args[0])
			}
			child, done = b1113StartChild(t, parent, home)
			// Check after readiness: cleanup must work without a live registry.
			if registry != "" {
				if entries, _ := filepath.Glob(registry); len(entries) != 0 {
					t.Fatal("expected no registry for the running worker")
				}
			}
		}) {
			return
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s cleanup left worker pid %d alive", scope, child.Process.Pid)
		}
		if _, gone := testslot.ProcessStart(child.Process.Pid); !gone {
			t.Fatalf("worker %s survives cleanup", strconv.Itoa(child.Process.Pid))
		}
		select {
		case <-outsiderDone:
			t.Fatalf("%s cleanup stopped unrelated worker %d", scope, outsider.Process.Pid)
		default:
		}
	}
}

// The parent owns fallback cleanup: a failing assertion on the base helpers
// must not leak the very child used to demonstrate the missing cleanup.
func b1113StartChild(t, parent *testing.T, home string) (*exec.Cmd, <-chan struct{}) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestB1113FixtureWorkerCleanup$", "--", "worker", "--run", "r-b1113-fixture")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "HOME=") && !strings.HasPrefix(entry, "CODE_FORGE_RUN_ID=") && !strings.HasPrefix(entry, "B1113_WORKER=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+home, "B1113_WORKER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := b1113WaitChild(parent, cmd)
	for deadline := time.Now().Add(10 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(home, "ready")); err == nil {
			return cmd, done
		}
		select {
		case <-done:
			t.Fatal("fixture child exited before readiness")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture child did not become ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func b1113WaitChild(t *testing.T, cmd *exec.Cmd) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		select {
		case <-done:
			return
		default:
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("fixture child needed fallback KILL")
		}
	})
	return done
}

func b1113AssertStopped(t *testing.T, cmd *exec.Cmd, done <-chan struct{}, limit time.Duration) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("fixture cleanup left child pid %d running", cmd.Process.Pid)
	}
	if _, gone := testslot.ProcessStart(cmd.Process.Pid); !gone {
		t.Fatalf("fixture cleanup returned before child pid %d was reaped", cmd.Process.Pid)
	}
}

func TestB1113RunFixtureCleanup(t *testing.T) {
	parent := t
	var cmd *exec.Cmd
	var done <-chan struct{}
	if !t.Run("fixture", func(t *testing.T) {
		f := newRunFixture(t)
		cmd, done = b1113StartChild(t, parent, f.home)
	}) {
		return
	}
	b1113AssertStopped(t, cmd, done, 3*time.Second)
}

func TestB1113DoctorRunFixtureCleanup(t *testing.T) {
	parent := t
	var cmd *exec.Cmd
	var done <-chan struct{}
	if !t.Run("fixture", func(t *testing.T) {
		f := b525Setup(t, b525Case{config: "provider: anthropic\n" + b474Levels}, "")
		// No pid file or registry: cleanup must discover the private HOME.
		cmd, done = b1113StartChild(t, parent, f.home)
	}) {
		return
	}
	b1113AssertStopped(t, cmd, done, 3*time.Second)
}

func TestB1113DoctorProbeFixtureCleanup(t *testing.T) {
	parent := t
	var cmd *exec.Cmd
	var done <-chan struct{}
	if !t.Run("fixture", func(t *testing.T) {
		f := newB524Fixture(t, "")
		cmd, done = b1113StartChild(t, parent, f.home)
	}) {
		return
	}
	b1113AssertStopped(t, cmd, done, 3*time.Second)
}

func TestB1113StartFixtureCleanup(t *testing.T) {
	parent := t
	var cmd *exec.Cmd
	var done <-chan struct{}
	if !t.Run("fixture", func(t *testing.T) {
		f := newStartFixture(t, "project:\n  slug: unit\n")
		cmd, done = b1113StartChild(t, parent, f.home)
	}) {
		return
	}
	b1113AssertStopped(t, cmd, done, 3*time.Second)
}

func TestB1113LaunchFixtureCleanup(t *testing.T) {
	parent := t
	home := t.TempDir()
	var cmd *exec.Cmd
	var done <-chan struct{}
	if !t.Run("fixture", func(t *testing.T) {
		// Exercise the existing B593 fixture and its registered cleanup, then
		// leave a recorded child for that cleanup instead of the launch path.
		TestB593StrictUndecidedLaunchReapsChild(t)
		cmd, done = b1113StartChild(t, parent, home)
		if err := os.WriteFile(os.Getenv("B524_PIDS"), []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}) {
		return
	}
	// Use the launch fixture's own shutdown bound for its recorded child.
	b1113AssertStopped(t, cmd, done, b891LaunchBound)
	if _, err := os.Stat(filepath.Join(home, "stopped")); err != nil {
		t.Fatalf("fixture cleanup killed child without graceful shutdown: %v", err)
	}
}

func TestB1113BinaryFixtureCleanup(t *testing.T) {
	parent := t
	home := t.TempDir()
	var cmd *exec.Cmd
	var done <-chan struct{}
	if !t.Run("fixture", func(t *testing.T) {
		binary := b511BuildNative(t)
		// native-status is a long-lived stdin companion from the exact
		// fixture binary. A response proves it is serving before cleanup.
		cmd = exec.Command(binary, "native-status")
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "HOME=") && !strings.HasPrefix(entry, "CODE_FORGE_RUN_ID=") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "HOME="+home)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		parent.Cleanup(func() { _ = stdin.Close() })
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done = b1113WaitChild(parent, cmd)
		if _, err := stdin.Write([]byte("{}\n")); err != nil {
			t.Fatal(err)
		}
		response := make(chan string, 1)
		go func() { line, _ := bufio.NewReader(stdout).ReadString('\n'); response <- line }()
		select {
		case line := <-response:
			if !strings.Contains(line, "\"ok\":false") {
				t.Fatalf("fixture companion readiness response = %q", line)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("fixture companion did not respond")
		}
	}) {
		return
	}
	b1113AssertStopped(t, cmd, done, 3*time.Second)
}

func TestB1265KilledTestBinaryLeaksNothing(t *testing.T) {
	bin := b553Binary(t)
	base := t.TempDir()
	manifest := filepath.Join(base, "b1265-killed.json")
	c := b1265StartChild(t, base, "killed", manifest, bin)
	m := b1265ReadManifest(t, manifest)
	// Parent-owned fallback survives failed assertions in the killed child.
	f := b553Fix{home: m["home"], repo: m["repo"]}
	defer b553Reap(t, f)
	_ = c.Process.Kill()
	_ = c.Wait()
	b1265WaitNoWorkers(t, m["home"], 6*time.Second)
}
