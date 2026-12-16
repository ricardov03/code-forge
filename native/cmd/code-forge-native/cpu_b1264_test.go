package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/ricardov03/code-forge/native/cpuguard"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/worker"
)

func b1264Env(env []string, overrides map[string]string) []string {
	out := []string{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if _, set := overrides[k]; !set {
			out = append(out, kv)
		}
	}
	for k, v := range overrides {
		if v != "<unset>" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func b1264Command(t *testing.T, binary, dir string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	return cmd
}

func b1264Kill(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// A private copy of the test executable can run the real CLI, including all
// its spawned worker/review commands. Priority seams observe the real kernel
// policy; the fixture revokes Darwin background mode after observing it,
// while irreversible nice changes stay inside these private subprocesses.
func init() {
	// Ordinary unit fixtures call worker serve in the test process. Keep its
	// scheduler policy isolated; dedicated subprocess fixtures below exercise
	// the real OS operation and observe it before restoring their own policy.
	processBackground = func(io.Writer) {}
	processLower = func(io.Writer) {}
	if os.Getenv("B1264_NATIVE_FIXTURE") == "1" {
		processBackground = b1264FixtureBackground
		processLower = b1277FixtureLower
		main()
	}
}

func b1264FixtureBackground(log io.Writer) {
	cpuguard.Background(log)
	priority := 0
	if runtime.GOOS == "darwin" {
		priority, _ = syscall.Getpriority(4, 0)
		_ = syscall.Setpriority(4, 0, 0)
	} else if runtime.GOOS == "linux" {
		value, _ := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
		priority = 20 - value
	}
	fmt.Fprintf(log, "B1264_BACKGROUND priority=%d\n", priority)
}

func b1264LoggedBackground(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		var priority int
		if _, err := fmt.Sscanf(line, "B1264_BACKGROUND priority=%d", &priority); err == nil {
			if runtime.GOOS == "darwin" && priority == 1 || runtime.GOOS == "linux" && priority >= 10 {
				return true
			}
		}
	}
	return false
}

func b1264LoggedLower(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		var nice, background int
		if _, err := fmt.Sscanf(line, "B1277_LOWER nice=%d background=%d", &nice, &background); err == nil && nice >= 10 && background == 0 {
			return true
		}
	}
	return false
}

func b1264NativeFixture(t *testing.T, f *b1077Fixture) {
	t.Helper()
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.binary, data, 0755); err != nil {
		t.Fatal(err)
	}
	f.env = b1264Env(f.env, map[string]string{"B1264_NATIVE_FIXTURE": "1"})
}

func TestB1264ProcsDefaultCap(t *testing.T) {
	binary := b511BuildNative(t)
	dir := t.TempDir()
	env := b1264Env(os.Environ(), map[string]string{"GOMAXPROCS": "<unset>", "HOME": dir, "CODE_FORGE_RUN_ID": "", "CODE_FORGE_NODE": "/nonexistent"})
	cmd := b1264Command(t, binary, dir, env, "doctor", "--json")
	out, _ := cmd.Output() // no config is a normal doctor exit 1
	var result struct{ Rows []struct{ ID, Detail string } }
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("doctor JSON: %v: %s", err, out)
	}
	want := fmt.Sprintf("GOMAXPROCS %d (cap %d; cores %d)", max(2, min(4, runtime.NumCPU()/2)), max(2, min(4, runtime.NumCPU()/2)), runtime.NumCPU())
	for _, row := range result.Rows {
		if row.ID == "review-concurrency" && strings.Contains(row.Detail, want) {
			t.Log(row.Detail)
			return
		}
	}
	t.Fatalf("fresh process doctor missing %q: %s", want, out)
}

// The child serves a real fixture worker; only its reviewer is replaced with
// an instant local fake. The same test binary supplies the bounded CPU load.
func b1264WorkerChild(t *testing.T, load bool) {
	processBackground = b1264FixtureBackground
	processLower = b1277FixtureLower
	f := newB489Fix(t)
	base := reviewCommitOf("HEAD", f.root)
	n, _ := strconv.Atoi(os.Getenv("B1264_CONFIG_PROCS"))
	f.withConfig(t, base, fmt.Sprintf(`{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"native":{"daemon":false},"review":{"parallel_tickets":16},"runtime":{"max_procs":%d},"version":1}`, n))
	if load {
		for i := 0; i < 8; i++ {
			id := fmt.Sprintf("%024x", i+1)
			b460Write(t, filepath.Join(worker.QueueDir(f.root), id+".json"), fmt.Sprintf(`{"id":%q,"enqueued_at":"2026-12-07T00:00:00Z"}`, id))
		}
	}
	old := workerServing
	defer func() { workerServing = old }()
	var live, peak, done atomic.Int32
	workerServing = func(l *worker.Loop) {
		procs := runtime.GOMAXPROCS(0)
		limit, _ := l.Pool.Limits()
		fmt.Printf("B1264_WORKER procs=%d tickets=%d priority=%d\n", procs, limit, b1264Priority(t, os.Getpid()))
		if !load {
			_, _, err := config.ParseTextOrdered("version: 1\nruntime: {max_procs: 1}\n", "historical.yml")
			if err != nil || runtime.GOMAXPROCS(0) != procs {
				t.Errorf("historical parse replaced active cap: %v procs=%d want=%d", err, runtime.GOMAXPROCS(0), procs)
			}
			l.Stop()
			return
		}
		l.Pool.FileKey = func(id string) (worker.FileKey, bool) { return worker.FileKey{Key: id, Block: "B1"}, true }
		l.Pool.RunOne = func(id string) (int, bool) {
			current := live.Add(1)
			for {
				p := peak.Load()
				if current <= p || peak.CompareAndSwap(p, current) {
					break
				}
			}
			time.Sleep(50 * time.Millisecond)
			if err := os.WriteFile(filepath.Join(worker.QueueDir(f.root), id+".done"), []byte("{}"), 0600); err != nil {
				t.Error(err)
			}
			live.Add(-1)
			done.Add(1)
			return 1, false
		}
		var before syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &before)
		began := time.Now()
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				x := uint64(1)
				for {
					select {
					case <-stop:
						return
					default:
					}
					for j := 0; j < 10000; j++ {
						x = x*1664525 + 1013904223
					}
					runtime.KeepAlive(x)
				}
			}()
		}
		go func() {
			time.Sleep(5 * time.Second)
			close(stop)
			wg.Wait()
			var after syscall.Rusage
			_ = syscall.Getrusage(syscall.RUSAGE_SELF, &after)
			cpu := float64(after.Utime.Sec-before.Utime.Sec+after.Stime.Sec-before.Stime.Sec) + float64(after.Utime.Usec-before.Utime.Usec+after.Stime.Usec-before.Stime.Usec)/1e6
			wall := time.Since(began).Seconds()
			fmt.Printf("B1264_CPU cpu_seconds=%.3f wall_seconds=%.3f cores=%.3f\n", cpu, wall, cpu/wall)
			l.Stop()
		}()
	}
	code, stdout, stderr := b460Call(t, "worker", "--run", "r1", "--poll-ms", "5")
	fmt.Print(stdout, stderr)
	if code != 0 {
		t.Fatalf("worker code=%d: %s", code, stderr)
	}
	if strings.Contains(stderr, "cpu guard:") {
		t.Fatalf("CPU policy leaked to worker stderr: %q", stderr)
	}
	if load {
		fmt.Printf("B1264_LOAD peak=%d done=%d\n", peak.Load(), done.Load())
	}
}

func b1264Worker(t *testing.T, test string, n int, gomax string, load bool) (string, *os.ProcessState, time.Duration) {
	t.Helper()
	env := b1264Env(os.Environ(), map[string]string{"B1264_WORKER_CHILD": "1", "B1264_CONFIG_PROCS": strconv.Itoa(n), "GOMAXPROCS": gomax, "CODE_FORGE_RUN_ID": ""})
	cmd := b1264Command(t, os.Args[0], "", env, "-test.run=^"+test+"$", "-test.v")
	t.Cleanup(func() { b1264Kill(cmd) })
	defer b1264Kill(cmd)
	began := time.Now()
	out, err := cmd.CombinedOutput()
	elapsed := time.Since(began)
	if err != nil {
		t.Fatalf("worker child: %v\n%s", err, out)
	}
	return string(out), cmd.ProcessState, elapsed
}

func TestB1264ProcsEnvAndConfig(t *testing.T) {
	if os.Getenv("B1264_WORKER_CHILD") == "1" {
		b1264WorkerChild(t, false)
		return
	}
	for _, c := range []struct {
		n    int
		env  string
		want int
	}{{2, "<unset>", min(2, runtime.NumCPU())}, {2, "3", 3}, {0, "<unset>", max(2, min(4, runtime.NumCPU()/2))}, {999, "<unset>", runtime.NumCPU()}} {
		out, _, _ := b1264Worker(t, t.Name(), c.n, c.env, false)
		if !strings.Contains(out, fmt.Sprintf("B1264_WORKER procs=%d tickets=%d", c.want, min(16, max(2, c.want)))) {
			t.Fatalf("config=%d env=%s: %s", c.n, c.env, out)
		}
		t.Log(strings.TrimSpace(out))
	}
}

func TestB1264TicketClamp(t *testing.T) {
	if os.Getenv("B1264_WORKER_CHILD") == "1" {
		b1264WorkerChild(t, true)
		return
	}
	out, _, _ := b1264Worker(t, t.Name(), 4, "<unset>", true)
	cap := min(4, runtime.NumCPU())
	if !strings.Contains(out, fmt.Sprintf("B1264_WORKER procs=%d tickets=%d", cap, cap)) || !strings.Contains(out, fmt.Sprintf("B1264_LOAD peak=%d done=8", cap)) {
		t.Fatalf("worker cap and eight fake reviews: %s", out)
	}
	var cpuSeconds, wallSeconds, cores float64
	at := strings.Index(out, "B1264_CPU")
	if at < 0 {
		t.Fatalf("no measured CPU window: %s", out)
	}
	if _, err := fmt.Sscanf(out[at:], "B1264_CPU cpu_seconds=%f wall_seconds=%f cores=%f", &cpuSeconds, &wallSeconds, &cores); err != nil || wallSeconds < 5 {
		t.Fatalf("CPU measurement: %v %s", err, out)
	}
	t.Logf("worker 8 tickets: peak=%d; GOMAXPROCS=%d; cpu_seconds=%.3f wall_seconds=%.3f measured_cores=%.3f (6 busy loops)", cap, cap, cpuSeconds, wallSeconds, cores)
	if runtime.NumCPU() < 8 {
		t.Logf("CPU bound skipped: NumCPU=%d < 8", runtime.NumCPU())
		return
	}
	if cores > 4.5 {
		t.Fatalf("measured %.3f cores > 4.5 over %.3fs", cores, wallSeconds)
	}
}

func b1264Priority(t *testing.T, pid int) int {
	t.Helper()
	which := syscall.PRIO_PROCESS
	if runtime.GOOS == "darwin" {
		// Darwin supports PRIO_DARWIN_PROCESS only for who=0;
		// ps exposes another process's priority (BG is 4; normal is 31).
		out, err := exec.Command("/bin/ps", "-o", "pri=", "-p", strconv.Itoa(pid)).Output()
		value, parseErr := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil || parseErr != nil {
			t.Fatalf("ps priority pid %d: %v %v %q", pid, err, parseErr, out)
		}
		return value
	}
	value, err := syscall.Getpriority(which, pid)
	if err != nil {
		t.Fatalf("getpriority pid %d: %v", pid, err)
	}
	if runtime.GOOS == "linux" {
		return 20 - value
	}
	return value
}

func b1264WantBackground(t *testing.T, pid int) {
	t.Helper()
	p := b1264Priority(t, pid)
	t.Logf("pid=%d priority=%d", pid, p)
	if runtime.GOOS == "darwin" && p > 4 || runtime.GOOS == "linux" && p < 10 {
		t.Errorf("pid %d priority=%d, want background QoS", pid, p)
	}
}

func TestB1264BackgroundQoS(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("background priority is a no-op on this OS")
	}
	if os.Getenv("B1264_WORKER_CHILD") == "1" {
		b1264WorkerChild(t, false)
		return
	}
	out, _, _ := b1264Worker(t, t.Name(), 2, "<unset>", false)
	var procs, tickets, p int
	at := strings.Index(out, "B1264_WORKER")
	if at < 0 {
		t.Fatal(out)
	}
	_, err := fmt.Sscanf(out[at:], "B1264_WORKER procs=%d tickets=%d priority=%d", &procs, &tickets, &p)
	if err != nil || !strings.Contains(out, "B1277_LOWER nice=") || runtime.GOOS == "darwin" && !strings.Contains(out, "background=0") || runtime.GOOS == "linux" && p < 10 {
		t.Fatalf("worker QoS: %s", out)
	}
	// Keep a foreground command alive on its stdin; an audit-marked instance
	// exercises the identical startup path used by the detached audit job.
	binary := b511BuildNative(t)
	foregroundBaseline := b1264Priority(t, os.Getpid())
	fixtureBinary := filepath.Join(t.TempDir(), "b1264-native-fixture")
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixtureBinary, data, 0755); err != nil {
		t.Fatal(err)
	}
	for _, background := range []bool{false, true} {
		dir := t.TempDir()
		marker := ""
		if background {
			marker = "1"
		}
		env := b1264Env(os.Environ(), map[string]string{"HOME": dir, "CODE_FORGE_BACKGROUND_REVIEW": marker, "B1264_NATIVE_FIXTURE": "1"})
		target := binary
		if background {
			target = fixtureBinary
		}
		cmd := b1264Command(t, target, dir, env, "internal", "state-golden", "--home", dir, "--run", "r-b1264", "--op", "lock")
		in, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b1264Kill(cmd) })
		defer b1264Kill(cmd)

		buf := make([]byte, 7)
		if _, err := io.ReadFull(stdout, buf); err != nil {
			b1264Kill(cmd)
			_ = cmd.Wait()
			t.Fatalf("foreground lock: %v %s", err, stderr.String())
		}
		if !background {
			p := b1264Priority(t, cmd.Process.Pid)
			if runtime.GOOS == "darwin" && p <= 4 || runtime.GOOS == "linux" && p != foregroundBaseline {
				t.Errorf("foreground priority=%d, inherited=%d", p, foregroundBaseline)
			}
		}
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Fatalf("lock command: %v %s", err, stderr.String())
		}
		if background {
			if !b1264LoggedLower(stderr.String()) {
				t.Errorf("audit-marked priority: want nice >=10 without background I/O throttling: %s", stderr.String())
			}
		}
	}
	// Start the real detached audit and observe its native review process.
	f := b1235Setup(t)
	b1264NativeFixture(t, &f.b1077Fixture)
	for _, kv := range f.env {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			t.Setenv(k, v)
		}
	}
	parent := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.stage(t, "src/a.txt", "hello\nB1264-AUDIT\n")
	tree := f.mustGit(t, f.repo, "write-tree")
	gate := filepath.Join(f.dir, "b1264-audit-gate")
	defer os.WriteFile(gate, []byte("go"), 0600)
	t.Cleanup(func() { _ = os.WriteFile(gate, []byte("go"), 0600) })
	approve := filepath.Join(f.bin, "approved-reviewer")
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\necho called >> '"+f.calls+"'\nwhile [ ! -f '"+gate+"' ]; do sleep 0.05; done\nprintf '%s' \"$in\" | '"+approve+"'\n")
	queue := filepath.Join(f.repo, ".git", "code-forge-hook", "audit")
	if err := os.MkdirAll(queue, 0700); err != nil {
		t.Fatal(err)
	}
	oldSelf := rvfSelf
	rvfSelf = func() (string, error) { return f.binary, nil }
	defer func() { rvfSelf = oldSelf }()
	if err := hookAuditStart(f.repo, queue, hookAuditItem{Commit: tree, Parent: parent, Tree: tree, Files: []string{"src/a.txt"}}); err != nil {
		t.Fatal(err)
	}
	pidText, _ := os.ReadFile(filepath.Join(queue, tree+".pid"))
	auditPID, _ := strconv.Atoi(strings.TrimSpace(string(pidText)))
	cleanupAudit := func() {
		if strings.Contains(b511Command(auditPID), queue) {
			_ = syscall.Kill(-auditPID, syscall.SIGKILL)
		}
	}
	defer cleanupAudit()
	t.Cleanup(cleanupAudit)
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(f.calls); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("audit reviewer did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}

	_ = os.WriteFile(gate, []byte("go"), 0600)
	for {
		if _, err := os.Stat(filepath.Join(queue, tree+".out")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("audit did not finish")
		}
		time.Sleep(50 * time.Millisecond)
	}
	auditLog, _ := os.ReadFile(filepath.Join(queue, tree+".out.err"))
	if !b1264LoggedLower(string(auditLog)) {
		t.Fatalf("audit full review priority: want nice >=10 without background I/O throttling: %s", auditLog)
	}

}

// A notice is the barrier proving each contender observed both real flocks.
// Review/priority/receipt integration is covered by B1277/B1240; this test
// must not spend its slot budget running five complete review pipelines.
type b1365SlotLog struct{ notices chan<- string }

func (l b1365SlotLog) Write(p []byte) (int, error) {
	l.notices <- string(p)
	return len(p), nil
}

func TestB1264DeferredReviewSlots(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var mu sync.Mutex
	live, peak, starts := 0, 0, 0
	acquire := func(log io.Writer) (func(), error) {
		release, err := hookDeferredSlot(time.Now().Add(60*time.Second), log)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		live++
		starts++
		peak = max(peak, live)
		mu.Unlock()
		var once sync.Once
		return func() { once.Do(func() { mu.Lock(); live--; release(); mu.Unlock() }) }, nil
	}
	release1, err := acquire(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer release1()
	release2, err := acquire(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer release2()
	type result struct {
		release func()
		err     error
	}
	results := make(chan result, 3)
	notices := make(chan string, 3)
	releases := []func(){release1, release2}
	launched, received := 0, 0
	var wg sync.WaitGroup
	// Release every acquired lock and join every waiter even on an assertion
	// failure. Draining while joining lets the last waiter acquire and exit.
	defer func() {
		for _, release := range releases {
			release()
		}
		for received < launched {
			r := <-results
			received++
			if r.release != nil {
				r.release()
			}
		}
		wg.Wait()
	}()
	for i := 0; i < 3; i++ {
		launched++
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := acquire(b1365SlotLog{notices})
			results <- result{release, err}
		}()
	}
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	for i := 0; i < 3; i++ {
		select {
		case notice := <-notices:
			if strings.TrimSpace(notice) != "waiting for a deferred-review slot (2 busy)" {
				t.Fatalf("notice %d = %q", i, notice)
			}
		case <-deadline.C:
			t.Fatal("three contenders did not observe both held slots")
		}
	}
	// Keep exactly two holders until each queued contender has acquired a
	// released slot. No scheduler timing or sleeping reviewer creates overlap.
	for i := 0; i < 3; i++ {
		releases[i]()
		select {
		case r := <-results:
			received++
			if r.err != nil {
				t.Fatal(r.err)
			}
			releases = append(releases, r.release)
		case <-deadline.C:
			t.Fatal("waiter did not acquire a released slot")
		}
	}
	for _, release := range releases {
		release()
	}
	wg.Wait()
	t.Logf("5 deferred holders: peak_reviewers=%d notices=3 completed=%d", peak, starts)
	if peak != 2 || live != 0 || starts != 5 {
		t.Fatalf("peak=%d live=%d starts=%d want 2/0/5", peak, live, starts)
	}

	// Both slots held: one bounded waiter refuses and does not enter review.
	release1, err = hookDeferredSlot(time.Now().Add(time.Second), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer release1()
	release2, err = hookDeferredSlot(time.Now().Add(time.Second), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer release2()
	var log bytes.Buffer
	began := time.Now()
	if release, err := hookDeferredSlot(time.Now().Add(120*time.Millisecond), &log); err == nil {
		release()
		t.Fatal("full slots admitted third review")
	}
	elapsed := time.Since(began)
	t.Logf("full-slot refusal=%s", elapsed)
	if elapsed > time.Second || strings.Count(log.String(), "waiting for a deferred-review slot (2 busy)") != 1 {
		t.Fatalf("wait=%s log=%q", elapsed, log.String())
	}
}

func TestB1264ConfigFixAddsMaxProcs(t *testing.T) {
	old := b791Fixed
	got := cfxRun(".code-forge.yml", old)
	if got.unsafe != "" || got.loadErr != "" || got.after != old || len(got.applied) != 0 || len(got.left) != 0 {
		t.Fatalf("optional runtime default changed explicit policy: %+v", got)
	}
	unknown := old + "runtime:\n  other: keep # unknown policy\n"
	if fixed := cfxRun(".code-forge.yml", unknown); fixed.after != unknown || fixed.unsafe != "" || fixed.loadErr != "" || len(fixed.applied) != 0 || len(fixed.left) != 1 || !strings.Contains(fixed.left[0], "unknown key runtime.other:") {
		t.Fatalf("unknown runtime policy changed: %+v", fixed)
	}
	for _, n := range []int{0, 2, 999} {
		text := old + fmt.Sprintf("runtime:\n  max_procs: %d # keep\n", n)
		if fixed := cfxRun(".code-forge.yml", text); fixed.after != text {
			t.Fatalf("explicit %d changed: %+v", n, fixed)
		}
	}
	generated := initNewKeys(nil)
	section, _ := generated.Get("runtime").(ledger.Object)
	if section.Get("max_procs") != float64(0) {
		t.Fatalf("init runtime=%v", section)
	}
	text, err := initYAMLStringify(generated, nil)
	if err != nil || !strings.Contains(text, "runtime:\n  max_procs: 0 # 0 = auto: at most four cores or half the cores, never fewer than two") {
		t.Fatalf("init comment: %v %s", err, text)
	}
	cfg, _, err := config.ParseTextOrdered(b791Fixed, "example.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []float64{0, 2, 999} {
		cfg["runtime"] = map[string]any{"max_procs": n}
		if err := config.ValidateSchema(cfg, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []float64{-1, 1.5} {
		cfg["runtime"] = map[string]any{"max_procs": n}
		if err := config.ValidateSchema(cfg, ""); err == nil {
			t.Fatalf("schema accepted max_procs %v", n)
		}
	}
}
