package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testexec"
	"github.com/ricardov03/code-forge/native/testslot"
	"github.com/ricardov03/code-forge/native/worker"
)

func b1265Owner(t *testing.T) *exec.Cmd {
	t.Helper()
	c := testexec.Command(t, "/bin/sleep", "40")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	return c
}

func b1265OwnerEnv(pid int) []string {
	token, _ := testslot.ProcessStart(pid)
	start := ""
	if p := filelock.ProcessStartTime(pid); p != nil {
		start = *p
	}
	return []string{"CODE_FORGE_REVIEW_OWNER_PID=" + strconv.Itoa(pid), "CODE_FORGE_REVIEW_OWNER_TOKEN=" + token, "CODE_FORGE_REVIEW_OWNER_START_TIME=" + start}
}

func b1265KeptWorker(t *testing.T, bin string, f b553Fix, owner int, grace string) int {
	t.Helper()
	c := testexec.Command(t, bin, "review", "--files", "src/a.txt", "--max", "30", "--keep-run")
	c.Dir = f.repo
	c.Env = b553Env(f, append(b1265OwnerEnv(owner), "CODE_FORGE_OWNER_GRACE="+grace, "CODE_FORGE_NODE="+filepath.Join(f.dir, "missing-node"))...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("review: %v\n%s", err, out)
	}
	for _, p := range b736Processes(t) {
		if strings.HasPrefix(p.Command, bin+" worker ") {
			env := worker.ReadProcessEnv(p)
			if env["HOME"] == f.home {
				return p.PID
			}
		}
	}
	t.Fatalf("review left no worker: %s", out)
	return 0
}

func b1265WaitNoWorkers(t *testing.T, home string, limit time.Duration) time.Duration {
	t.Helper()
	began := time.Now()
	for {
		// One ps snapshot counts every code-forge process of this private HOME.
		// Reading per-pid environments would add one ps child per other lane.
		var left []string
		if runtime.GOOS == "darwin" {
			c := exec.Command("/bin/ps", "-E", "-A", "-ww", "-o", "pid=,command=")
			b, err := c.Output()
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(string(b), "\n") {
				actual, _ := worker.EnvMarker(line, "HOME")
				if strings.Contains(line, "code-forge") && actual == home {
					left = append(left, strings.Fields(line)[0])
				}
			}
		} else {
			for _, pid := range b1113FixtureProcesses(t, home, "") {
				left = append(left, strconv.Itoa(pid))
			}
		}
		if len(left) == 0 {
			elapsed := time.Since(began)
			if elapsed > limit {
				t.Fatalf("exit took %s, bound %s", elapsed, limit)
			}
			t.Logf("elapsed=%s home_process_count=0", elapsed)
			return elapsed
		}
		if time.Since(began) > limit {
			for _, text := range left {
				pid, _ := strconv.Atoi(text)
				t.Logf("survivor pid=%d command=%s", pid, b511Command(pid))
			}
			t.Fatalf("after %s HOME still has code-forge processes %v", time.Since(began), left)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func TestB1265OwnerDeadReviewOnlyExits(t *testing.T) {
	bin := b553Binary(t)
	f := b553Fixture(t, "approve")
	owner := b1265Owner(t)
	_ = b1265KeptWorker(t, bin, f, owner.Process.Pid, "1s")
	defer b553Reap(t, f)
	keys, _ := filepath.Glob(filepath.Join(f.home, ".code-forge", "runs", "*.key"))
	if len(keys) != 1 {
		t.Fatalf("run keys=%v", keys)
	}
	run := strings.TrimSuffix(filepath.Base(keys[0]), ".key")
	if err := state.UpdateRun(f.home, run, func(rec *ledger.Object) error {
		blocks := blockObject(rec.Get("blocks"))
		for _, f := range blocks {
			b := blockObject(f.Value)
			b.Set("status", "open")
			b.Set("review_only", true)
			blocks.Set(f.Key, b)
		}
		rec.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_ = owner.Process.Kill()
	_ = owner.Wait()
	// Hang guard leaves five times the 1s owner grace plus 2s child-kill grace.
	b1265WaitNoWorkers(t, f.home, 15*time.Second)
	// The existing exit path signs its reason and withdraws the registry.
	runs, err := filepath.Glob(filepath.Join(f.home, ".code-forge", "runs", "*.key"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("run keys=%v err=%v", runs, err)
	}
	key, err := os.ReadFile(runs[0])
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge", "ledger"), "rvb553")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, raw := range rows {
		r, ok := raw.(map[string]any)
		if ok && r["event"] == "worker.exit" && r["reason"] == "owner-dead" {
			v, e := sign.VerifyRow(r, key)
			if e != nil || !v.OK {
				t.Fatal("unsigned owner-dead exit")
			}
			n++
		}
	}
	if n != 1 {
		t.Fatalf("signed owner-dead exit rows=%d", n)
	}
}

func b1265DeadDir(t *testing.T, base string, pid int) string {
	t.Helper()
	dir, err := os.MkdirTemp(base, "cf-b753-test-b1265-")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := testslot.ProcessStart(pid)
	b, _ := json.Marshal(worker.TempOwner{PID: pid, Start: token, UID: os.Getuid()})
	if err := os.WriteFile(filepath.Join(dir, worker.LeakOwnerFile), b, 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(dir, old, old)
	return dir
}

func b1265Child(t *testing.T, base, mode, manifest string) {
	t.Helper()
	c := b1265StartChild(t, base, mode, manifest, "")
	if err := c.Wait(); err != nil {
		t.Fatal(err)
	}
}

func b1265StartChild(t *testing.T, base, mode, manifest, bin string) *exec.Cmd {
	t.Helper()
	c := testexec.Command(t, os.Args[0], "-test.run=^TestB1265Child$", "-test.count=1")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TMPDIR=") && !strings.HasPrefix(kv, b753TmpEnv+"=") {
			c.Env = append(c.Env, kv)
		}
	}
	c.Env = append(c.Env, "TMPDIR="+base, "B1265_CHILD="+mode, "B1265_MANIFEST="+manifest, "B1265_BINARY="+bin)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	return c
}

func b1265ReadManifest(t *testing.T, path string) map[string]string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); {
		b, e := os.ReadFile(path)
		var m map[string]string
		if e == nil && json.Unmarshal(b, &m) == nil {
			return m
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("child did not write manifest")
	return nil
}

func TestB1265Child(t *testing.T) {
	mode := os.Getenv("B1265_CHILD")
	if mode == "" {
		t.Skip("child fixture")
	}
	if mode == "sweep" {
		return
	}
	m := map[string]string{"dir": os.Getenv("TMPDIR")}
	if mode == "killed" {
		f := b553Fixture(t, "approve")
		pid := b1265KeptWorker(t, os.Getenv("B1265_BINARY"), f, os.Getpid(), "1s")
		m["home"], m["repo"], m["pid"] = f.home, f.repo, strconv.Itoa(pid)
	}
	b, _ := json.Marshal(m)
	if e := os.WriteFile(os.Getenv("B1265_MANIFEST"), b, 0600); e != nil {
		t.Fatal(e)
	}
	time.Sleep(25 * time.Second)
}
