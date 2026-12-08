package main

import (
	"github.com/ricardov03/code-forge/native/testslot"
	"path/filepath"

	"fmt"
	"github.com/ricardov03/code-forge/native/worker"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"

	"github.com/ricardov03/code-forge/native/diskguard"
)

// TestMain gives the whole test binary its own TMPDIR (B753). Tests run verbs
// in-process (autopilot waive, jev ask, ...) that make the CLI's lazy run root
// <TMPDIR>/code-forge/proc-<pid>-<ms>; in the real binary main() releases it
// at exit (childregRelease), but a test binary never runs main(), so each such
// root stayed under the machine's real $TMPDIR/code-forge with a dead owner
// and every later run start had to sweep it. Here every root lands in a
// private directory that is released and removed when the tests end.
//
// A test that re-runs this binary as a child (os.Args[0] -test.run=...)
// passes it the TMPDIR it wants; the child inherits b753TmpEnv from the
// parent and keeps that TMPDIR as given.
func TestMain(m *testing.M) {
	// B924: no test (nor a child it starts) makes a real RAM disk; the
	// ram_tmp tests clear this and use a fake Mac.
	_ = os.Setenv("CODE_FORGE_RAM_TMP", "off")
	// B1109: fake coder fixtures must not wait on the host's swap pressure.
	// Queue behaviour tests explicitly pass an empty switch to enable it;
	// preserve that opt-in, as well as a parent's configured queue policy.
	if _, set := os.LookupEnv("CODE_FORGE_TEST_QUEUE"); !set {
		_ = os.Setenv("CODE_FORGE_TEST_QUEUE", "off")
	}
	os.Exit(b753Main(m))
}

// b753TmpEnv marks a child of a test binary that already has its own TMPDIR.
const b753TmpEnv = "CODE_FORGE_B753_TEST_TMPDIR"

func b753Main(m *testing.M) int {
	// B961: the disk guard reads this instead of the machine's disk, so no
	// test depends on how full the disk is; a B961 test sets its own value.
	if os.Getenv(diskguard.TestFreeEnv) == "" {
		_ = os.Setenv(diskguard.TestFreeEnv, "1000")
	}
	if os.Getenv(b753TmpEnv) != "" {
		return m.Run()
	}
	real, hadReal := os.LookupEnv("TMPDIR")
	// A prior test binary has a different procguard root. The scoped cleaner
	// proves directory containment, dead owner and both process identities before
	// every signal; its explicit signal seam permits reclaiming that old fixture.
	scan := worker.LeakScan{Signal: syscall.Kill}
	for _, stale := range scan.StaleDirs(os.TempDir()) {
		_ = scan.CleanDir(stale, false)
	}
	dir, err := os.MkdirTemp("", "cf-b753-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "b753: cannot make the test TMPDIR:", err)
		return 1
	}
	if err := worker.MarkTemp(dir); err != nil {
		_ = os.RemoveAll(dir)
		return 1
	}
	var cleanup sync.Once
	clean := func() { cleanup.Do(func() { childregRelease(); _ = scan.CleanDir(dir, true) }) }
	signals := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	defer close(done)
	go func() {
		select {
		case <-signals:
			clean()
			os.Exit(1)
		case <-done:
		}
	}()
	_ = os.Setenv("TMPDIR", dir)
	_ = os.Setenv(b753TmpEnv, dir)
	code := m.Run()
	clean()
	if hadReal {
		_ = os.Setenv("TMPDIR", real)
	} else {
		_ = os.Unsetenv("TMPDIR")
	}
	_ = os.Unsetenv(b753TmpEnv)
	return code
}

func TestB1265B753SweepsStaleDirs(t *testing.T) {
	base := t.TempDir()
	owner := b1265Owner(t)
	deadA := b1265DeadDir(t, base, owner.Process.Pid)
	deadB := b1265DeadDir(t, base, owner.Process.Pid)
	live := b1265DeadDir(t, base, os.Getpid())
	bin := b553Binary(t)
	var fixturePIDs []int
	for i, dir := range []string{deadA, deadB, live} {
		f := b553Fixture(t, "approve")
		f.home = filepath.Join(dir, "home")
		f.tmp = filepath.Join(dir, "tmp")
		if err := os.MkdirAll(f.home, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(f.tmp, 0700); err != nil {
			t.Fatal(err)
		}
		pid := owner.Process.Pid
		if i == 2 {
			pid = os.Getpid()
		}
		// A distinct binary path makes the helper pick this fixture exactly.
		if i > 0 {
			bin = b553Binary(t)
		}
		fixturePIDs = append(fixturePIDs, b1265KeptWorker(t, bin, f, pid, "30s"))
	}
	_ = owner.Process.Kill()
	_ = owner.Wait()
	// A top-level child exercises b753Main's startup sweep, not a manual call.
	b1265Child(t, base, "sweep", "")
	removed := 0
	for _, dir := range []string{deadA, deadB} {
		if _, e := os.Stat(dir); os.IsNotExist(e) {
			removed++
		}
	}
	if removed != 2 {
		t.Fatalf("removed=%d want exactly 2", removed)
	}
	if _, e := os.Stat(live); e != nil {
		t.Fatalf("live-owner directory removed: %v", e)
	}
	for _, pid := range fixturePIDs[:2] {
		if _, gone := testslot.ProcessStart(pid); !gone {
			t.Fatalf("dead-owner worker %d survived sweep", pid)
		}
	}
	if _, gone := testslot.ProcessStart(fixturePIDs[2]); gone {
		t.Fatal("sweep stopped live-owner worker")
	}
	t.Logf("stale_dirs=3 removed=%d stopped_dead_owner_workers=2 protected_workers=1", removed)
	manifest := filepath.Join(base, "b1265-signal.json")
	c := b1265StartChild(t, base, "signal", manifest, "")
	dir := b1265ReadManifest(t, manifest)["dir"]
	_ = c.Process.Signal(syscall.SIGTERM)
	if err := c.Wait(); err == nil {
		t.Fatal("SIGTERM child exited zero")
	}
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("SIGTERM left TMPDIR %s: %v", dir, e)
	}
}
