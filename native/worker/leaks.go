package worker

// B1265: conservative process and directory ownership for doctor and test TMPDIRs.
import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/testslot"
)

const LeakOwnerFile = ".code-forge-temp-owner.json"

type TempOwner struct {
	PID   int
	Start string
	UID   int
}

// MarkTemp records who may still be using a staged snapshot or test directory.
func MarkTemp(dir string) error {
	start, _ := testslot.ProcessStart(os.Getpid())
	b, err := json.Marshal(TempOwner{os.Getpid(), start, os.Getuid()})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, LeakOwnerFile), b, 0600)
}

func tempOwnerDead(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, LeakOwnerFile))
	if err != nil {
		return false
	}
	var owner TempOwner
	if json.Unmarshal(b, &owner) != nil || owner.UID != os.Getuid() || owner.PID <= 1 {
		return false
	}
	return OwnerDead(map[string]string{"CODE_FORGE_OWNER_PID": strconv.Itoa(owner.PID), "CODE_FORGE_OWNER_TOKEN": owner.Start})
}

func insideTemp(path, dir string) bool {
	if path == "" {
		return false
	}
	a, err := filepath.EvalSymlinks(path)
	if err != nil {
		a = filepath.Clean(path)
	}
	b, err := filepath.EvalSymlinks(dir)
	if err != nil {
		b = filepath.Clean(dir)
	}
	return a == b || strings.HasPrefix(a, b+string(os.PathSeparator))
}

// LeakProcessEnv adds TMPDIR and the precise owner token to the shared reader.
func LeakProcessEnv(p ProcInfo) map[string]string {
	env := ReadProcessEnv(p)
	if env == nil {
		return nil
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", p.PID)); err == nil {
		for _, kv := range strings.Split(string(data), "\x00") {
			k, v, _ := strings.Cut(kv, "=")
			if k == "TMPDIR" || k == "CODE_FORGE_OWNER_TOKEN" {
				env[k] = v
			}
		}
	} else if out, err := psEnvOutput(p.PID); err == nil {
		// ReadProcessEnv verified this row's identity. Verify the second read too.
		if EnvFromPs(p.PID, p.PPID, p.Start, p.Command, out) == nil {
			return nil
		}
		for _, k := range []string{"TMPDIR", "CODE_FORGE_OWNER_TOKEN"} {
			if v, ok := EnvMarker(strings.TrimSuffix(out, "\n"), k); ok {
				env[k] = v
			}
		}
	}
	return env
}

func codeForgeWorker(p ProcInfo) (string, bool) {
	args := strings.Fields(p.Command)
	if len(args) < 3 {
		return "", false
	}
	base := filepath.Base(args[0])
	if base != "code-forge" && base != "code-forge-native" {
		return "", false
	}
	if args[1] != "worker" {
		return "", false
	}
	for i, a := range args[2:] {
		if a == "--run" && i+3 < len(args) {
			return args[i+3], true
		}
		if strings.HasPrefix(a, "--run=") {
			return strings.TrimPrefix(a, "--run="), true
		}
	}
	return "", false
}

type LeakWorker struct {
	Process ProcInfo
	Env     map[string]string
	Run     string
	Age     time.Duration
	Dead    bool
}

// LeakScan seams keep tests scoped to processes and directories they created.
type LeakScan struct {
	Processes func() []ProcInfo
	ReadEnv   func(ProcInfo) map[string]string
	Signal    func(int, syscall.Signal) error
}

func (s LeakScan) processes() []ProcInfo {
	if s.Processes != nil {
		return s.Processes()
	}
	return readProcessesPS()
}
func (s LeakScan) env(p ProcInfo) map[string]string {
	if s.ReadEnv != nil {
		return s.ReadEnv(p)
	}
	return LeakProcessEnv(p)
}

// Workers lists this user's code-forge workers. HOME includes directories below it.
func (s LeakScan) Workers(home string) []LeakWorker {
	var out []LeakWorker
	for _, p := range s.processes() {
		if p.UID != os.Getuid() || p.PID <= 1 || p.PID == os.Getpid() || strings.HasPrefix(p.State, "Z") {
			continue
		}
		run, ok := codeForgeWorker(p)
		if !ok {
			continue
		}
		env := s.env(p)
		if env == nil || (home != "" && !insideTemp(env["HOME"], home)) {
			continue
		}
		at, _ := time.ParseInLocation("Mon Jan 2 15:04:05 2006", p.Start, time.Local)
		age := time.Duration(0)
		if !at.IsZero() {
			age = time.Since(at)
		}
		out = append(out, LeakWorker{p, env, run, age, OwnerDead(env)})
	}
	return out
}

// Stop rechecks both identities and ownership immediately before each signal.
// A live owner, changed pid, or missing identity is always protected.
func (s LeakScan) Stop(w LeakWorker) error {
	return s.stop(w, false)
}

func (s LeakScan) stop(w LeakWorker, own bool) error {
	signal := s.Signal
	if signal == nil {
		signal = procguard.Kill
	}
	check := func() (bool, error) {
		rows := s.processes()
		if rows == nil {
			return false, fmt.Errorf("cannot inspect processes")
		}
		for _, p := range rows {
			if p.PID != w.Process.PID {
				continue
			}
			if strings.HasPrefix(p.State, "Z") {
				return false, nil
			}
			if p.Start != w.Process.Start || p.UID != os.Getuid() {
				return false, fmt.Errorf("worker pid identity changed")
			}
			run, ok := codeForgeWorker(p)
			env := s.env(p)
			if !ok || run != w.Run || env == nil || env["HOME"] != w.Env["HOME"] {
				// Darwin can expose a dying process as `(code-forge-nativ)`
				// before ps marks it Z; Linux can expose an empty environment.
				// Never signal an uncertain identity;
				// allow its kernel identity to confirm exit first.
				for deadline := time.Now().Add(100 * time.Millisecond); ; {
					if _, gone := testslot.ProcessStart(p.PID); gone {
						return false, nil
					}
					if !time.Now().Before(deadline) {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
				return false, fmt.Errorf("worker %d is no longer a proven owned worker", p.PID)
			}
			if !(OwnerDead(env) || (own && env["CODE_FORGE_OWNER_PID"] == strconv.Itoa(os.Getpid()))) {
				return false, fmt.Errorf("worker %d is no longer a proven owned worker", p.PID)
			}
			return true, nil
		}
		return false, nil
	}
	if w.Process.Start == "" {
		return fmt.Errorf("unknown worker identity")
	}
	live, err := check()
	if err != nil || !live {
		return err
	}
	if err := signal(w.Process.PID, syscall.SIGTERM); err != nil {
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		live, err := check()
		if err != nil || !live {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	live, err = check()
	if err != nil || !live {
		return err
	}
	if err := signal(w.Process.PID, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		return err
	}
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		live, err := check()
		if err != nil || !live {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("worker %d survived cleanup", w.Process.PID)
}

// StaleDirs never removes a live owner's directory, regardless of age. Legacy
// unmarked test directories qualify only after an hour; staged dirs need a marker.
func (s LeakScan) StaleDirs(base string) []string {
	entries, _ := os.ReadDir(base)
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() || (!strings.HasPrefix(e.Name(), "cf-b753-test-") && !strings.HasPrefix(e.Name(), "code-forge-staged-")) {
			continue
		}
		dir := filepath.Join(base, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() {
			continue
		}
		_, err = os.Lstat(filepath.Join(dir, LeakOwnerFile))
		if err == nil {
			if tempOwnerDead(dir) {
				dirs = append(dirs, dir)
			}
			continue
		}
		if errors.Is(err, os.ErrNotExist) && strings.HasPrefix(e.Name(), "cf-b753-test-") && time.Since(info.ModTime()) > time.Hour {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// CleanDir stops only dead-owner workers of dir, then removes it if no protected
// worker remains. Own is used only by the test binary's normal/signal cleanup.
func (s LeakScan) CleanDir(dir string, own bool) error {
	if !own {
		found := false
		for _, p := range s.StaleDirs(filepath.Dir(dir)) {
			if p == dir {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("directory is no longer stale: %s", dir)
		}
	}
	rows := s.processes()
	if rows == nil {
		return fmt.Errorf("cannot inspect processes; directory retained")
	}
	var victims []LeakWorker
	for _, p := range rows {
		if p.UID != os.Getuid() || strings.HasPrefix(p.State, "Z") {
			continue
		}
		run, ok := codeForgeWorker(p)
		if !ok {
			continue
		}
		env := s.env(p)
		if env == nil {
			// The worker may have exited between the process snapshot and
			// the environment read. Confirm that identity is gone before
			// allowing cleanup. A reparented worker keeps its identity but
			// needs a fresh PPID/command for the environment reader.
			gone := false
			for deadline := time.Now().Add(100 * time.Millisecond); ; {
				current := s.processes()
				if current == nil {
					break
				}
				live := false
				for _, q := range current {
					if q.PID == p.PID && q.UID == p.UID && q.Start == p.Start && !strings.HasPrefix(q.State, "Z") {
						live = true
						env = s.env(q)
						break
					}
				}
				if !live {
					gone = true
					break
				}
				if env != nil {
					break
				}
				if !time.Now().Before(deadline) {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if gone {
				continue
			}
			if env == nil {
				return fmt.Errorf("cannot read worker %d environment; directory retained", p.PID)
			}
		}
		if !insideTemp(env["HOME"], dir) && !insideTemp(env["TMPDIR"], dir) {
			continue
		}
		dead := OwnerDead(env)
		if !dead && !(own && env["CODE_FORGE_OWNER_PID"] == strconv.Itoa(os.Getpid())) {
			return fmt.Errorf("directory has a live-owner worker: %s", dir)
		}
		victims = append(victims, LeakWorker{Process: p, Env: env, Run: run, Dead: dead})
	}
	for _, w := range victims {
		if err := s.stop(w, own); err != nil {
			return err
		}
	}
	return os.RemoveAll(dir)
}
