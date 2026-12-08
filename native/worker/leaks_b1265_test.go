package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

func TestB1265StaleDirsStopOnlyDeadOwnerWorkers(t *testing.T) {
	base := t.TempDir()
	var rows []ProcInfo
	envs := map[int]map[string]string{}
	for i := 0; i < 3; i++ {
		dir := filepath.Join(base, "cf-b753-test-b1265-"+strconv.Itoa(i))
		if err := os.MkdirAll(filepath.Join(dir, "home"), 0700); err != nil {
			t.Fatal(err)
		}
		pid := 2147483600 + i
		owner := 2147483647
		token := "gone"
		if i == 2 {
			owner = os.Getpid()
			token, _ = testslot.ProcessStart(owner)
		}
		b, _ := json.Marshal(TempOwner{owner, token, os.Getuid()})
		if err := os.WriteFile(filepath.Join(dir, LeakOwnerFile), b, 0600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * time.Hour)
		_ = os.Chtimes(dir, old, old)
		rows = append(rows, ProcInfo{UID: os.Getuid(), PID: pid, PPID: 1, State: "S", Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run r-b1265"})
		envs[pid] = map[string]string{"HOME": filepath.Join(dir, "home"), "CODE_FORGE_OWNER_PID": strconv.Itoa(owner), "CODE_FORGE_OWNER_TOKEN": token}
	}
	// A non-code-forge process with the same dead-owner markers is protected.
	rows = append(rows, ProcInfo{UID: os.Getuid(), PID: 2147483599, Start: "Mon Dec 7 10:00:00 2026", Command: "/bin/sleep 30"})
	envs[2147483599] = envs[2147483600]
	var stopped []int
	scan := LeakScan{Processes: func() []ProcInfo { return rows }, ReadEnv: func(p ProcInfo) map[string]string { return envs[p.PID] }, Signal: func(pid int, sig syscall.Signal) error {
		stopped = append(stopped, pid)
		for i, p := range rows {
			if p.PID == pid {
				rows = append(rows[:i], rows[i+1:]...)
				break
			}
		}
		return nil
	}}
	dirs := scan.StaleDirs(base)
	if len(dirs) != 2 {
		t.Fatalf("stale dirs=%v want 2", dirs)
	}
	for _, dir := range dirs {
		if err := scan.CleanDir(dir, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(stopped) != 2 || stopped[0] != 2147483600 || stopped[1] != 2147483601 {
		t.Fatalf("stopped=%v", stopped)
	}
	left, _ := os.ReadDir(base)
	if len(left) != 1 || left[0].Name() != "cf-b753-test-b1265-2" {
		t.Fatalf("remaining=%v", left)
	}
	t.Logf("stale_dirs=3 removed=2 stopped_dead_owner_workers=%d live_owner_workers=1 non_code_forge=1", len(stopped))
}

func TestB1265ReapRechecksIdentity(t *testing.T) {
	p := ProcInfo{UID: os.Getuid(), PID: 2147483600, Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run r-b1265"}
	env := map[string]string{"HOME": "/fixture", "CODE_FORGE_OWNER_PID": "2147483647"}
	w := LeakWorker{Process: p, Env: env, Run: "r-b1265", Dead: true}
	signals := 0
	scan := LeakScan{Processes: func() []ProcInfo { q := p; q.Start = "reused"; return []ProcInfo{q} }, ReadEnv: func(ProcInfo) map[string]string { return env }, Signal: func(int, syscall.Signal) error { signals++; return nil }}
	if err := scan.Stop(w); err == nil || signals != 0 {
		t.Fatalf("reused pid err=%v signals=%d", err, signals)
	}
	scan.Processes = func() []ProcInfo { return []ProcInfo{p} }
	env["CODE_FORGE_OWNER_PID"] = strconv.Itoa(os.Getpid())
	env["CODE_FORGE_OWNER_TOKEN"], _ = testslot.ProcessStart(os.Getpid())
	if err := scan.Stop(w); err == nil || signals != 0 {
		t.Fatalf("live owner err=%v signals=%d", err, signals)
	}
}

func TestB1265ReapAlreadyExitedIsSuccess(t *testing.T) {
	p := ProcInfo{UID: os.Getuid(), PID: 2147483600, Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run r-b1265"}
	env := map[string]string{"HOME": "/fixture", "CODE_FORGE_OWNER_PID": "2147483647"}
	w := LeakWorker{Process: p, Env: env, Run: "r-b1265", Dead: true}
	signals := 0
	scan := LeakScan{Processes: func() []ProcInfo { return []ProcInfo{} }, ReadEnv: func(ProcInfo) map[string]string { return env }, Signal: func(int, syscall.Signal) error { signals++; return syscall.ESRCH }}
	if err := scan.Stop(w); err != nil || signals != 0 {
		t.Fatalf("already gone err=%v signals=%d", err, signals)
	}
	scan.Processes = func() []ProcInfo { return []ProcInfo{p} }
	if err := scan.Stop(w); err != nil || signals != 1 {
		t.Fatalf("exit during signal err=%v signals=%d", err, signals)
	}
}

func TestB1265CleanupRetainsDirWhenInspectionFails(t *testing.T) {
	dir, err := os.MkdirTemp(t.TempDir(), "cf-b753-test-b1265-")
	if err != nil {
		t.Fatal(err)
	}
	scan := LeakScan{Processes: func() []ProcInfo { return nil }}
	if scan.CleanDir(dir, true) == nil {
		t.Fatal("failed process scan allowed cleanup")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("failed scan deleted directory")
	}
	p := ProcInfo{UID: os.Getuid(), PID: 2147483600, Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run=r-b1265"}
	scan.Processes = func() []ProcInfo { return []ProcInfo{p} }
	scan.ReadEnv = func(ProcInfo) map[string]string { return nil }
	if scan.CleanDir(dir, true) == nil {
		t.Fatal("unreadable worker environment allowed cleanup")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("unreadable environment deleted directory")
	}
}

func TestB1265StaleDirsRetainUnreadableMarkers(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read a directory without permission bits")
	}
	base := t.TempDir()
	dir := filepath.Join(base, "cf-b753-test-b1265-unreadable")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := MarkTemp(dir); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(base, "cf-b753-test-b1265-legacy")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(legacy, old, old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	if err := os.Chmod(dir, 0000); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, LeakOwnerFile)); !os.IsPermission(err) {
		t.Fatalf("marker lookup err=%v, want permission denied", err)
	}
	if got := (LeakScan{}).StaleDirs(base); len(got) != 1 || got[0] != legacy {
		t.Fatalf("stale directories=%v, want only legacy directory %s", got, legacy)
	}
}

func TestB1265ReapConfirmsExitAfterEnvironmentChanges(t *testing.T) {
	for _, name := range []string{"nil", "empty", "missing-home", "changed-home", "changed-run"} {
		t.Run(name, func(t *testing.T) {
			p := ProcInfo{UID: os.Getuid(), PID: 2147483600, Start: "Mon Dec 7 10:00:00 2026", Command: "/fixture/code-forge worker --run r-b1265"}
			env := map[string]string{"HOME": "/fixture", "CODE_FORGE_OWNER_PID": "2147483647"}
			w := LeakWorker{Process: p, Env: env, Run: "r-b1265", Dead: true}
			signals := 0
			scan := LeakScan{Processes: func() []ProcInfo { return []ProcInfo{p} }, ReadEnv: func(ProcInfo) map[string]string { return env }, Signal: func(_ int, sig syscall.Signal) error {
				signals++
				if sig != syscall.SIGTERM {
					t.Fatalf("signal=%v, want only SIGTERM", sig)
				}
				switch name {
				case "nil":
					env = nil
				case "empty":
					env = map[string]string{}
				case "missing-home":
					env = map[string]string{"CODE_FORGE_OWNER_PID": "2147483647"}
				case "changed-home":
					env = map[string]string{"HOME": "/changed", "CODE_FORGE_OWNER_PID": "2147483647"}
				case "changed-run":
					p.Command = "/fixture/code-forge worker --run changed"
				}
				return nil
			}}
			if err := scan.Stop(w); err != nil || signals != 1 {
				t.Fatalf("exit after %s environment: err=%v signals=%d, want nil and 1", name, err, signals)
			}
		})
	}
}
