package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

// B468: a plain `run start` (record, key, signed rows, worker launch and pin),
// `run start --add-worker` and the refusals of `run reload` in Go
// (src/cli/run.mjs, src/state/run.mjs startRun, src/worker/loop.mjs
// launchWorker/repinWorker). B511/B512: the worker they launch is this
// binary's `worker --run <id>` (the Go worker, B489), so neither needs node.

// Seams for tests: how long a launched worker has to announce itself, and the clock.
var (
	runLaunchTimeout = 15 * time.Second
	runNow           = time.Now
)

var (
	runIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	runSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	runSlugStrip   = regexp.MustCompile(`[^a-z0-9-]+`)
)

// runRealCwd is process.cwd(): the kernel's path, never $PWD.
func runRealCwd() (string, error) { return syscall.Getwd() }

// runResolve is path.resolve(cwd, p).
func runResolve(cwd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(cwd, p)
}

// runApplyTmpRoot is bin/code-forge.mjs applyTmpRoot: the process cwd's
// tmp.root names the temp base for this process and the worker it launches.
func runApplyTmpRoot() {
	if os.Getenv("CODE_FORGE_TMP_ROOT") != "" {
		return
	}
	cwd, err := runRealCwd()
	if err != nil {
		return
	}
	snap, err := config.LoadSnapshot(cwd)
	if err != nil {
		return
	}
	tmp, _ := snap.Ordered.Get("tmp").(ledger.Object)
	if root, ok := tmp.Get("root").(string); ok && root != "" {
		_ = os.Setenv("CODE_FORGE_TMP_ROOT", runResolve(cwd, root))
	}
}

// runTmpBase is tmp.mjs tmpBase(root).
func runTmpBase(root any, set bool) (string, error) {
	if !set {
		if env := os.Getenv("CODE_FORGE_TMP_ROOT"); env != "" && filepath.IsAbs(env) {
			return env, nil
		}
		return filepath.Join(os.TempDir(), "code-forge"), nil
	}
	s, ok := root.(string)
	if !ok || !filepath.IsAbs(s) {
		return "", &runFail{"tmp: tmp.root must be an absolute path", false}
	}
	return s, nil
}

// runJSString is String(value) for decoded JSON values.
func runJSString(v any) string {
	switch x := v.(type) {
	case ledger.Object, map[string]any:
		return "[object Object]"
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if item != nil {
				parts[i] = runJSString(item)
			}
		}
		return strings.Join(parts, ",")
	}
	return runString(v)
}

// runJSTrim is String.prototype.trim.
func runJSTrim(s string) string { return strings.TrimFunc(s, runJSSpace) }

// runSlug is slugFor(cfg, workspace).
func runSlug(cfg ledger.Object, workspace string) string {
	project, _ := cfg.Get("project").(ledger.Object)
	if slug, ok := project.Get("slug").(string); ok && slug != "" {
		return slug
	}
	derived := runSlugStrip.ReplaceAllString(strings.ToLower(filepath.Base(config.ProjectRootFor(workspace))), "-")
	derived = strings.Trim(derived, "-")
	if derived == "" {
		return "project"
	}
	return derived
}

// runDeepMap turns an ordered value into the plain JSON form configHash hashes.
func runDeepMap(v any) any {
	switch x := v.(type) {
	case ledger.Object:
		m := make(map[string]any, len(x))
		for _, field := range x {
			m[field.Key] = runDeepMap(field.Value)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = runDeepMap(item)
		}
		return out
	}
	return v
}

// runWorkerBinary is the binary `run start` launches as the worker (B511):
// this one, symlinks resolved. Its `worker --run <id>` serves the queue in Go
// and, for a run Go does not serve (B489's split rule), becomes the Node
// worker in place (exec: same pid and start time), so the announce wait and
// the pin below see one process either way. A test points it at a stand-in.
var runWorkerBinary = func() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(executable)
}

// --- the worker registry (src/worker/queue.mjs) ---

type runRegEntry struct {
	file   string
	worker ledger.Object
	live   bool
}

func runHeartbeatFresh(w ledger.Object) bool {
	at, ok := reviewWaitDate(w.Get("heartbeat_at"))
	if !ok {
		return false
	}
	age := time.Since(at)
	return age <= 60*time.Second && age >= -5*time.Second
}

// runWorkerLiveAtBoot is workerLiveAtBoot (the orchestrator trusts ps).
func runWorkerLiveAtBoot(w ledger.Object) bool {
	pid, _ := w.Get("pid").(float64)
	if !runAlive(pid) {
		return false
	}
	start, _ := w.Get("start_time").(string)
	if live := runStartTime(pid); live != nil && start != "unknown" {
		return *live == start
	}
	return runHeartbeatFresh(w) || start == "unknown"
}

// runWorkerRegistry is workerRegistry(repoRoot, {prune}); false means a shape
// only Node can judge (the caller hands over).
func runWorkerRegistry(root string, prune bool) ([]runRegEntry, bool) {
	dir := filepath.Join(root, ".code-forge", "workers")
	names, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, false
	}
	ctx, deadline := context.Background(), time.Now().Add(5*time.Second)
	out := []runRegEntry{}
	for _, name := range names {
		if !strings.HasSuffix(name.Name(), ".json") {
			continue
		}
		file := filepath.Join(dir, name.Name())
		w, matched := reviewWaitWorkerJSON(file)
		if !matched {
			return nil, false
		}
		for _, key := range []string{"started_at", "heartbeat_at"} {
			if _, isString := w.Get(key).(string); isString {
				if _, ok := reviewWaitDate(w.Get(key)); !ok {
					return nil, false
				}
			}
		}
		var worker ledger.Object
		if pid, start, shape := reviewWaitWorkerShape(w); shape && name.Name() == fmt.Sprintf("%d-%s.json", pid, start) {
			worker = w
		}
		live := true
		if worker != nil {
			if prune {
				live = runWorkerLiveAtBoot(worker)
			} else {
				var ok bool
				if live, ok = reviewWaitWorkerLive(ctx, worker, deadline); !ok {
					return nil, false
				}
			}
		}
		if !live && prune {
			_ = os.Remove(file)
			continue
		}
		out = append(out, runRegEntry{file, worker, live})
	}
	return out, true
}

// runLiveWorker is liveWorker(repoRoot, {pid, registeredOnly}); pid 0 is any.
func runLiveWorker(root string, pid float64, registeredOnly bool) (ledger.Object, bool) {
	entries, ok := runWorkerRegistry(root, false)
	if !ok {
		return nil, false
	}
	for _, e := range entries {
		if e.live && e.worker != nil && (pid == 0 || e.worker.Get("pid") == pid) {
			return e.worker, true
		}
	}
	if registeredOnly {
		return nil, true
	}
	w, matched := reviewWaitWorkerJSON(filepath.Join(root, ".code-forge", "queue", "worker.json"))
	if !matched {
		return nil, false
	}
	wpid, _ := w.Get("pid").(float64)
	if _, run := w.Get("run").(string); wpid <= 1 || wpid != math.Trunc(wpid) || !run || (pid != 0 && wpid != pid) {
		return nil, true
	}
	live, ok := reviewWaitWorkerLive(context.Background(), w, time.Now().Add(5*time.Second))
	if !ok {
		return nil, false
	}
	if !live {
		return nil, true
	}
	return w, true
}

// runLaunchWorker is launchWorker with this binary as the worker:
// `<binary> worker --run <id>` detached in the repository (the caller's env,
// no stdio), until the queue announces that pid.
func runLaunchWorker(runID, workspace, binary string) (int, string, error) {
	return runLaunchWorkerEnv(runID, workspace, binary, nil)
}

// runLaunchWorkerEnv is launchWorker({env}): the worker gets env (nil: this
// process's environment).
func runLaunchWorkerEnv(runID, workspace, binary string, env []string) (int, string, error) {
	return runLaunchWorkerJudged(runID, workspace, binary, env, false)
}

// errRunLaunchUndecided: strict launch met a worker registry runLiveWorker
// cannot judge (B532); the child is killed and the caller hands over.
var errRunLaunchUndecided = errors.New("worker registry undecided at launch")

// runLaunchKillWait bounds the wait for a killed strict-launch child to be
// reaped (B593), the 2 s stopWorker gives a SIGKILL in Node.
var runLaunchKillWait = 2 * time.Second

// runLaunchReaped waits (bounded) until the killed child is reaped: before
// that its pid still answers signal 0, so a caller that hands over at once
// would leave a live (or zombie) worker pid behind (B593).
func runLaunchReaped(exited <-chan struct{}) {
	select {
	case <-exited:
	case <-time.After(runLaunchKillWait):
	}
}

// runWorkerLaunchEnv is the worker's environment (nil: this process's)
// without the caller's owner variables (B736). The worker outlives its
// caller (its parent is init), and an inherited CODE_FORGE_OWNER_PID names
// that dead caller: every owner-based sweep then read the live worker of an
// open run as a proven orphan. Node's sweepProcesses (Node `run start`)
// knows only `node code-forge.mjs worker` as a worker and stopped the Go
// worker with SIGTERM, 2 s, SIGKILL, which left its lazy root. A worker is
// judged by its run record; its own children get it as owner (childreg).
func runWorkerLaunchEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "CODE_FORGE_OWNER_PID=") || strings.HasPrefix(kv, "CODE_FORGE_OWNER_START_TIME=") || strings.HasPrefix(kv, "CODE_FORGE_OWNER_TOKEN=") {
			continue
		}
		out = append(out, kv)
	}
	// Only a review-flow launcher (or a fixture using that contract) supplies
	// this separate pair; ordinary coder workers retain their B736 policy.
	markers := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		markers[k] = v
	}
	if markers["CODE_FORGE_REVIEW_OWNER_PID"] != "" {
		out = append(out, "CODE_FORGE_OWNER_PID="+markers["CODE_FORGE_REVIEW_OWNER_PID"],
			"CODE_FORGE_OWNER_START_TIME="+markers["CODE_FORGE_REVIEW_OWNER_START_TIME"],
			"CODE_FORGE_OWNER_TOKEN="+markers["CODE_FORGE_REVIEW_OWNER_TOKEN"])
	}
	return out
}

// runLaunchWorkerJudged is runLaunchWorkerEnv; strict stops at a worker
// registry Go cannot judge (errRunLaunchUndecided) instead of reading it as
// "not announced yet".
func runLaunchWorkerJudged(runID, workspace, binary string, env []string, strict bool) (int, string, error) {
	repoRoot, err := gitx.RepoTop(workspace)
	if err != nil {
		return 0, "", &runFail{"not inside a git repository", false}
	}
	cmd := exec.Command(binary, "worker", "--run", runID)
	cmd.Dir = repoRoot
	// B882: under the test signal guard the detached worker carries the
	// test root, so the run end of the same test may stop it after init
	// adopts it; a product build passes the environment unchanged.
	cmd.Env = procguard.LaunchEnv(runWorkerLaunchEnv(env))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// B884: the worker's stderr goes to .code-forge/logs/worker-<pid>.log
	// (it was /dev/null, and why a worker stopped was lost).
	stderrLog := wexitLaunchLog(repoRoot)
	if stderrLog != nil {
		cmd.Stderr = stderrLog
	}
	pid := 0
	exited := make(chan struct{})
	if cmd.Start() == nil {
		pid = cmd.Process.Pid
		go func() { _ = cmd.Wait(); close(exited) }()
	}
	wexitLaunched(stderrLog, repoRoot, pid)
	deadline := time.Now().Add(runLaunchTimeout)
	for time.Now().Before(deadline) {
		if pid != 0 {
			w, judged := runLiveWorker(repoRoot, float64(pid), true)
			if w != nil {
				return pid, repoRoot, nil
			}
			if strict && !judged {
				_ = procguard.Kill(-pid, syscall.SIGKILL)
				runLaunchReaped(exited)
				return 0, "", errRunLaunchUndecided
			}
			select {
			case <-exited:
				deadline = time.Now()
				continue
			default:
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if pid != 0 {
		_ = procguard.Kill(-pid, syscall.SIGKILL)
	}
	other, judged := runLiveWorker(repoRoot, 0, false)
	if strict && !judged {
		if pid != 0 {
			runLaunchReaped(exited)
		}
		return 0, "", errRunLaunchUndecided
	}
	if other != nil {
		if run, _ := other.Get("run").(string); run != runID {
			return 0, "", &runFail{fmt.Sprintf("the worker did not start: run %s still has a live worker (pid %s); end it with: code-forge run end --run %s", run, runNumber(other.Get("pid")), run), false}
		}
	}
	return 0, "", &runFail{"the worker did not start (run `code-forge worker --run <id>` by hand to see why)", false}
}

// runStartWorkerBlocked is the refusal a plain `run start` gives before it
// writes anything (B871): the workspace is not in a git repository, or the
// repository already has a live worker of another run (the worker a launch
// starts would refuse to serve this one). "" when the launch may go ahead; a
// registry Go cannot judge is left to the launch, as before.
func runStartWorkerBlocked(workspace, runID string) string {
	repoRoot, err := gitx.RepoTop(workspace)
	if err != nil {
		return "not inside a git repository"
	}
	other, judged := runLiveWorker(repoRoot, 0, false)
	if !judged || other == nil {
		return ""
	}
	run, _ := other.Get("run").(string)
	if run == runID {
		return ""
	}
	return fmt.Sprintf("the worker did not start: run %s still has a live worker (pid %s); end it with: code-forge run end --run %s; nothing was recorded", run, runNumber(other.Get("pid")), run)
}

// runPinLocked is reattachWorker under the run lock (add: worker.add, the pin
// joins the list and history is kept).
func runPinLocked(home, runID string, pid float64, add bool) (ledger.Object, error) {
	return runPinAnnounced(home, runID, pid, add, "")
}

// runProbeWorkerPin retains a known announcement or retries once when ps
// fails for a live pid. A failed start-time probe is not proof of death.
func runProbeWorkerPin(pid float64, announced string) (*string, error) {
	if started := runProbe(pid); started != nil {
		return started, nil
	}
	if runAlive(pid) {
		if announced != "" && announced != "unknown" {
			return &announced, nil
		}
		if started := runProbe(pid); started != nil {
			return started, nil
		}
		if runAlive(pid) {
			return nil, &runFail{fmt.Sprintf("could not read start time for live worker pid %s; retry run start", runNumber(pid)), false}
		}
	}
	return nil, &runFail{fmt.Sprintf("worker pid %s is not running", runNumber(pid)), false}
}

// runPinAnnounced is runPinLocked for a worker whose announcement names its
// start time (announced, "" when none). B1194: under load one `ps` probe can
// fail for a live process (fork failure or the probe timeout); the pin of a
// worker this call just launched read that as "not running" and stopped the
// healthy worker, and the next caller started a second one. A pid that is
// alive keeps the start time it announced (the worker probed itself).
func runPinAnnounced(home, runID string, pid float64, add bool, announced string) (ledger.Object, error) {
	if _, ok := runSignalable(pid); !ok {
		return nil, &runFail{"worker pid must be an integer > 1", false}
	}
	var saved ledger.Object
	err := state.WithRunLock(home, runID, func() error {
		current, err := state.ReadRun(home, runID)
		if err != nil {
			return err
		}
		if current.Get("status") != "active" {
			return &runFail{fmt.Sprintf("run %s has ended", runID), false}
		}
		started, err := runProbeWorkerPin(pid, announced)
		if err != nil {
			return err
		}
		pin := ledger.Object{{Key: "pid", Value: pid}, {Key: "started_at", Value: *started}}
		pins := []any{}
		if workers := current.Get("workers"); workers != nil {
			list, isList := workers.([]any)
			if !isList {
				return errRunHandover
			}
			pins = list
		} else if runTruthy(current.Get("worker")) {
			pins = []any{current.Get("worker")}
		}
		// B905: a launched worker that found every pin dead has already
		// re-pinned the run to itself at boot; its pin is not added twice.
		already, others := runSplitPin(pins, pid, *started)
		event := "worker.reattach"
		if add {
			event = "worker.add"
			if !already {
				current.Set("workers", append(append([]any{}, pins...), pin))
			}
		} else {
			history := []any{}
			if old := current.Get("worker_history"); old != nil {
				list, isList := old.([]any)
				if !isList {
					return errRunHandover
				}
				history = append(history, list...)
			}
			current.Set("worker_history", append(history, others...))
			current.Set("workers", []any{pin})
		}
		current.Set("worker", current.Get("workers").([]any)[0])
		if _, err := state.WriteSigned(home, runID, ledger.Object{{Key: "event", Value: event}, {Key: "pid", Value: pid}}); err != nil {
			return err
		}
		if err := state.SaveRun(home, current); err != nil {
			return err
		}
		saved = current
		return nil
	})
	return saved, err
}

// runSplitPin reports whether pins already hold the pin of pid started at
// startedAt (B905), and the pins that are not that one.
func runSplitPin(pins []any, pid float64, startedAt string) (bool, []any) {
	found, others := false, []any{}
	want := runNormalize(startedAt)
	for _, raw := range pins {
		if p, isObject := raw.(ledger.Object); isObject && p.Get("pid") == pid {
			if at, isString := p.Get("started_at").(string); isString && want != nil {
				if got := runNormalize(at); got != nil && *got == *want {
					found = true
					continue
				}
			}
		}
		others = append(others, raw)
	}
	return found, others
}

// runRepin is repinWorker with expectPid: pin only the launched worker.
func runRepin(home, runID, repoRoot string, expect float64, add bool) (ledger.Object, error) {
	live, ok := runLiveWorker(repoRoot, expect, true)
	if ok && live == nil {
		live, ok = runLiveWorker(repoRoot, 0, false)
	}
	if !ok {
		return nil, errRunHandover
	}
	if live == nil {
		return nil, &runFail{"no live worker serves this queue", false}
	}
	if run, _ := live.Get("run").(string); run != runID {
		return nil, &runFail{"the live worker serves run " + runString(live.Get("run")), false}
	}
	if live.Get("pid") != expect {
		return nil, &runFail{fmt.Sprintf("the queue announces worker pid %s, not the launched pid %s", runNumber(live.Get("pid")), runNumber(expect)), false}
	}
	announced, _ := live.Get("start_time").(string)
	return runPinAnnounced(home, runID, expect, add, announced)
}

// runStopLaunched is stopLaunched: stop a launched worker that was not pinned
// (start time re-checked first) and say so on stderr.
func runStopLaunched(o *runOut, pid int, startedAt *string) {
	reason := ""
	stopped := false
	if startedAt == nil {
		reason = "not running"
	} else if now := runProbe(float64(pid)); now == nil {
		reason = "not running"
	} else if want := runNormalize(*startedAt); want == nil || *now != *want {
		reason = "pid reused"
	} else if err := runKill(pid); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			reason = "already exited"
		} else if errno, isErrno := err.(syscall.Errno); isErrno {
			reason = "kill " + blockErrno(errno)
		} else {
			reason = err.Error()
		}
	} else {
		stopped = true
	}
	if stopped {
		o.err(fmt.Sprintf("run start: launched worker pid %d was not pinned; stopped it\n", pid))
	} else {
		o.err(fmt.Sprintf("run start: launched worker pid %d was not pinned; not stopped (%s)\n", pid, reason))
	}
}

// --- run start (plain) ---

func runStartPlan(home string, flags runFlags, workerPid float64) (func(o *runOut) int, handoverReason) {
	runApplyTmpRoot()
	cwd, err := runRealCwd()
	if err != nil {
		return nil, hRunStart
	}
	if dir, ok := flags.values["cwd"]; ok {
		cwd = runResolve(cwd, dir)
	}
	workspace := config.ProjectRootFor(cwd)
	snap, err := config.LoadSnapshot(workspace)
	if err != nil {
		var cfgErr *config.Error
		if !errors.As(err, &cfgErr) {
			return nil, hRunStart
		}
		// B787: every YAML error carries its line and column
		return func(o *runOut) int {
			o.err("run start: " + cfgErr.Message + "\n")
			return 2
		}, 0
	}
	cfg := snap.Ordered
	project := runSlug(cfg, workspace)
	tmp, _ := cfg.Get("tmp").(ledger.Object)
	tmpRoot, tmpSet := tmp.Get("root").(string)
	base, baseErr := runTmpBase(tmpRoot, tmpSet)
	if baseErr != nil {
		return func(o *runOut) int { return runReport(o, "start", baseErr) }, 0
	}
	var binary string
	if workerPid == 0 {
		if binary, err = runWorkerBinary(); err != nil {
			return nil, hRunStart
		}
	}
	if runSweepRootUnreadable(base) {
		return nil, hRunSweep
	}
	engine := any("auto")
	if flag, ok := flags.values["engine"]; ok {
		engine = flag
	} else if v := cfg.Get("engine"); v != nil {
		engine = v
	}
	return func(o *runOut) int {
		var lane ledger.Object
		if flags.laneBase != "" {
			var err error
			lane, err = laneStartPolicy(workspace, flags.laneBase)
			if err == nil {
				limit := blockObject(cfg.Get("lane")).Get("max_blocks")
				if flags.laneMaxBlocks != "" {
					n, _ := strconv.Atoi(flags.laneMaxBlocks)
					limit = float64(n)
				}
				var n int
				n, err = laneBlockLimit(limit)
				if err == nil {
					lane.Set("max_blocks", float64(n))
				}
			}
			if err != nil {
				return runReport(o, "start", &runFail{err.Error(), false})
			}
		}
		runStopItems(runSweepItems(home))
		runSweepRoots(base)
		now := runNow().UTC()
		runID, given := flags.values["run"]
		if !given {
			suffix := make([]byte, 3)
			_, _ = rand.Read(suffix)
			runID = "r-" + now.Format("20060102-150405") + "-" + hex.EncodeToString(suffix)
		}
		fail := func(msg string) int { return runReport(o, "start", &runFail{msg, false}) }
		// B961: no run on a full disk.
		if refusal := diskGuard(snap.Map, workspace, safeStderr); refusal != "" {
			return fail(refusal)
		}
		if !runIDPattern.MatchString(runID) {
			return fail("run id must match /^[a-z0-9][a-z0-9-]{0,63}$/")
		}
		if !runSlugPattern.MatchString(project) {
			return fail("project slug must match /^[a-z0-9][a-z0-9-]*$/ (config key project.slug)")
		}
		ws, err := canonicalPath(workspace)
		if err != nil {
			return runReport(o, "start", err)
		}
		h, err := canonicalPath(home)
		if err != nil {
			return runReport(o, "start", err)
		}
		if rel, err := filepath.Rel(ws, filepath.Join(h, ".code-forge", "runs")); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			return fail(fmt.Sprintf("the workspace %s contains %s — run code-forge from a project directory, not $HOME or above", ws, filepath.Join(home, ".code-forge", "runs")))
		}
		// B828: the proof export (copies of .env) and the run files live in
		// <workspace>/.code-forge/; a run never starts while git sees them.
		if visible, known := gitx.StateVisible(ws); known && visible {
			return fail(gitx.StateIgnoreLine + " is not ignored by git in " + ws + ", so the proof export (copies of .env) and the run files would be visible to git; no run was started. Fix: add the line " + gitx.StateIgnoreLine + " to " + gitx.StateIgnoreFile(ws) + " (code-forge upgrade adds it), then re-run")
		}
		review, _ := cfg.Get("review").(ledger.Object)
		external, _ := review.Get("external").(ledger.Object)
		reviewer := ""
		if external.Get("required") == true {
			name, isString := external.Get("name").(string)
			if !isString || runJSTrim(name) == "" {
				return fail("review.external.required is true but review.external.name is missing or blank")
			}
			reviewer = runJSTrim(name)
		}
		var worker any
		if workerPid != 0 {
			if _, ok := runSignalable(workerPid); !ok {
				return fail("worker pid must be an integer > 1")
			}
			started, err := runProbeWorkerPin(workerPid, "")
			if err != nil {
				return runReport(o, "start", err)
			}
			worker = ledger.Object{{Key: "pid", Value: workerPid}, {Key: "started_at", Value: *started}}
		}
		if worker == nil {
			// B871: a worker the launch would start refuses when the repository
			// already has a live worker of another run; check before the record,
			// key and signed rows are written, so the refusal leaves no run.
			if msg := runStartWorkerBlocked(workspace, runID); msg != "" {
				return fail(msg)
			}
		}
		choice, automatic := runModeChoice(snap.Map, flags, workspace)
		var specs ledger.Object
		if task, ok := flags.values["task"]; ok {
			var err error
			specs, err = runTaskSpecs(snap.Map, workspace, task)
			if err != nil {
				return fail(err.Error())
			}
			if specs != nil {
				choice.Set("specs", specs)
			}
		}
		brief := choice.Get("mode") == "brief"
		record := runNewRecord(cfg, runID, project, ws, engine, worker, brief, now)
		record.Set("mode", choice.Get("mode"))
		if choice.Get("mode") == "mvp" {
			record.Set("mvp_profile", mvp.Freeze(cfg))
		}
		if specs != nil {
			record.Set("specs", specs)
		}
		rows := []ledger.Object{{{Key: "event", Value: "run.start"}, {Key: "engine", Value: engine}, {Key: "worker_pinned", Value: worker != nil}}}
		if lane != nil {
			record.Set("lane", lane)
			rows = append(rows, ledger.Object{{Key: "event", Value: "lane.start"}, {Key: "base", Value: lane.Get("base")}, {Key: "branch", Value: lane.Get("branch")}, {Key: "max_blocks", Value: lane.Get("max_blocks")}})
		}
		if choice.Get("mode") == "mvp" {
			rows = append(rows, ledger.Object{{Key: "event", Value: "run.mode"}, {Key: "mode", Value: "mvp"}, {Key: "profile", Value: record.Get("mvp_profile")}})
		}
		if brief {
			rows = append(rows, ledger.Object{{Key: "event", Value: "run.mode"}, {Key: "mode", Value: "brief"}, {Key: "plan", Value: "none"}})
		}
		if automatic {
			record.Set("mode_auto", choice)
			row := choice.Clone()
			row.Set("event", "run.mode_auto")
			rows = append(rows, row)
		}
		if reviewer != "" {
			rows = append(rows, ledger.Object{{Key: "event", Value: "review.external"}, {Key: "required", Value: true}, {Key: "reviewer", Value: reviewer}})
		}
		err = runCreateLocked(home, runID, record, rows, true)
		if errors.Is(err, errRunHandover) {
			return runHandover(append([]string{"start"}, runStartArgs(flags, workerPid)...), hRunShape)
		}
		if err != nil {
			return runReport(o, "start", err)
		}
		hookRunStartAudit(home, runID, ws, o) // B1077
		if line := proofSkipNotice(ws); line != "" {
			o.err(line + "\n") // B1381
		}
		ensureUnionDriver(ws) // B990b
		pinned := worker
		if worker == nil {
			pid, repoRoot, err := runLaunchWorker(runID, workspace, binary)
			if err != nil {
				return runReport(o, "start", err)
			}
			startedAt := runProbe(float64(pid))
			saved, err := runRepin(home, runID, repoRoot, float64(pid), false)
			if err != nil {
				runStopLaunched(o, pid, startedAt)
				if errors.Is(err, errRunHandover) {
					err = &runFail{"the worker registry could not be read", false}
				}
				return runReport(o, "start", err)
			}
			pinned = saved.Get("worker")
		}
		line := fmt.Sprintf("run %s started · engine %s", runID, runJSString(engine))
		if choice.Get("mode") == "mvp" {
			line += " · mode mvp (frozen strictness profile)"
		}
		if brief {
			line += " · mode brief (no plan)"
		}
		if automatic {
			if !brief {
				line += " · mode plan"
			}
			line += " (auto: " + runString(choice.Get("reason")) + ")"
		}
		if lane != nil {
			line += fmt.Sprintf(" · lane %s (max %v blocks; combine only)", blockString(lane.Get("base"))[:12], lane.Get("max_blocks"))
		}
		if runTruthy(pinned) {
			pin, _ := pinned.(ledger.Object)
			line += " · worker pid " + runString(pin.Get("pid"))
		} else {
			line += " · worker not pinned"
		}
		o.out(line + "\n")
		if !runTruthy(pinned) {
			o.err("run start: no worker pinned — start the worker, then `run start --reattach --run <id> --worker-pid <pid>`\n")
		}
		return 0
	}, 0
}

// runNewRecord is startRun's run record (src/state/run.mjs): worker is the
// pin, or nil when no worker is pinned yet.
func runNewRecord(cfg ledger.Object, runID, project, ws string, engine, worker any, brief bool, now time.Time) ledger.Object {
	workers := []any{}
	if worker != nil {
		workers = []any{worker}
	}
	fallback := any("rules")
	if system1, ok := cfg.Get("system1").(ledger.Object); ok && system1.Get("fallback") != nil {
		fallback = system1.Get("fallback")
	}
	provider, levels := cfg.Get("provider"), cfg.Get("levels")
	hash := config.Hash(runDeepMap(cfg))
	record := ledger.Object{
		{Key: "version", Value: float64(1)},
		{Key: "run_id", Value: runID},
		{Key: "project", Value: project},
		{Key: "workspace", Value: ws},
		{Key: "engine", Value: engine},
		{Key: "provider", Value: provider},
		{Key: "levels", Value: levels},
		{Key: "fallback_mode", Value: fallback},
		{Key: "started_at", Value: now.Format("2006-01-02T15:04:05.000Z")},
		{Key: "orchestrator_pid", Value: float64(os.Getpid())},
		{Key: "solo_pid", Value: nil},
		{Key: "worker", Value: worker},
		{Key: "workers", Value: workers},
		{Key: "status", Value: "active"},
		{Key: "blocks", Value: ledger.Object{}},
		{Key: "orphans", Value: []any{}},
	}
	if brief {
		record.Set("mode", "brief")
	}
	record.Set("config", ledger.Object{
		{Key: "hash", Value: hash},
		{Key: "snapshots", Value: ledger.Object{{Key: hash, Value: cfg}}},
		{Key: "pins", Value: ledger.Object{}},
	})
	return record
}

// runCreateLocked is startRun's part under the run lock: refuse a run that
// exists, then the key, the record and each row signed. write false signs a
// row without appending it (startRun with a writeRow that keeps nothing, as
// doctor's worker probe calls it).
func runCreateLocked(home, runID string, record ledger.Object, rows []ledger.Object, write bool) error {
	return state.WithRunLock(home, runID, func() error {
		if _, err := state.ReadRun(home, runID); err == nil {
			return &runFail{fmt.Sprintf("run %s already exists", runID), false}
		} else {
			var stateErr *state.Error
			if !errors.As(err, &stateErr) {
				return errRunHandover
			}
			if stateErr.Code != "no-run" {
				return err
			}
		}
		if err := runGenerateKey(home, runID); err != nil {
			return err
		}
		if err := state.SaveRun(home, record); err != nil {
			return err
		}
		for _, row := range rows {
			var err error
			if write {
				_, err = state.WriteSigned(home, runID, row)
			} else {
				_, err = state.SignRow(home, runID, row)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func runStartArgs(flags runFlags, workerPid float64) []string {
	args := []string{}
	for _, name := range []string{"cwd", "run", "engine", "mode", "task"} {
		if v, ok := flags.values[name]; ok {
			args = append(args, "--"+name, v)
		}
	}
	if workerPid != 0 {
		args = append(args, "--worker-pid", runNumber(workerPid))
	}
	return args
}

func canonicalPath(p string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Abs(resolved)
	}
	return filepath.Abs(p)
}

// runGenerateKey is signer.mjs generateKey: 32 random bytes, 0600, never overwritten.
func runGenerateKey(home, runID string) error {
	dir := filepath.Join(home, ".code-forge", "runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	file := filepath.Join(dir, runID+".key")
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return &runFail{fmt.Sprintf("run %s already has a key", runID), false}
		}
		return err
	}
	_, writeErr := f.Write(key)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Chmod(file, 0o600); err != nil {
		return err
	}
	sign.KeyLoaded(key) // generateKey registers the key (B710)
	return nil
}

// --- run start --add-worker --run <id> ---

// runConfigInForce is configInForce(record): nil for a record without a usable
// config block; an error when the snapshot in force does not match its hash.
func runConfigInForce(record ledger.Object) (ledger.Object, error) {
	cfgState, ok := record.Get("config").(ledger.Object)
	if !ok {
		return nil, nil
	}
	hash, ok := cfgState.Get("hash").(string)
	if !ok {
		return nil, nil
	}
	snaps, _ := cfgState.Get("snapshots").(ledger.Object)
	cfg, isMapping := snaps.Get(hash).(ledger.Object)
	if !isMapping || !runHas(snaps, hash) || config.Hash(runDeepMap(cfg)) != hash {
		return nil, &runFail{fmt.Sprintf("run %s: the config snapshot in force does not match its hash", runString(record.Get("run_id"))), false}
	}
	return cfg, nil
}

func runAddWorkerPlan(home, runID string) (func(o *runOut) int, handoverReason) {
	runApplyTmpRoot()
	binary, err := runWorkerBinary()
	if err != nil {
		return nil, hRunAddWorker
	}
	return func(o *runOut) int {
		pid, limit, _, err := runStartWorker(o, home, runID, binary, true, false)
		if errors.Is(err, errRunHandover) {
			return runHandover([]string{"start", "--add-worker", "--run", runID}, hRunShape)
		}
		if err != nil {
			return runReport(o, "start", err)
		}
		o.out(fmt.Sprintf("run %s: added worker pid %d (review.workers limit %s)\n", runID, pid, runNumber(limit)))
		return 0
	}, 0
}

// runStartWorker is the body of `run start --add-worker` (B826: also of
// `run start --reattach` and review-file when no live worker serves the run):
// under the worker-add lock of the run, the review.workers limit, the launch
// and the pin of the launched worker (add: worker.add, else worker.reattach).
// onlyIfNone: when a live worker of this run is already registered (another
// caller started it while this one waited for the lock), nothing is launched
// and that worker's pid comes back with started false.
func runStartWorker(o *runOut, home, runID, binary string, add, onlyIfNone bool) (pid int, limit float64, started bool, err error) {
	limit = 1
	err = filelock.WithLock("worker-add:"+runID, func() error {
		record, err := state.ReadRun(home, runID)
		if err != nil {
			var stateErr *state.Error
			if !errors.As(err, &stateErr) {
				return errRunHandover
			}
			return err
		}
		if record.Get("status") != "active" {
			return &runFail{fmt.Sprintf("run %s has ended", runID), false}
		}
		workspace, isString := record.Get("workspace").(string)
		if !isString {
			return errRunHandover
		}
		repoRoot, err := gitx.RepoTop(workspace)
		if err != nil {
			return &runFail{"not inside a git repository", false}
		}
		var cfg ledger.Object
		if runTruthy(record.Get("config")) {
			if cfg, err = runConfigInForce(record); err != nil {
				return err
			}
		} else {
			snap, err := config.LoadSnapshot(workspace)
			if err != nil {
				var cfgErr *config.Error
				if !errors.As(err, &cfgErr) {
					return errRunHandover
				}
				return &runFail{"the project config cannot be loaded", false}
			}
			cfg = snap.Ordered
		}
		review, _ := cfg.Get("review").(ledger.Object)
		if v := review.Get("workers"); v != nil {
			n, isNumber := v.(float64)
			if !isNumber {
				return errRunHandover
			}
			limit = n
		}
		entries, ok := runWorkerRegistry(repoRoot, true)
		if !ok {
			return errRunHandover
		}
		legacy, ok := runLiveWorker(repoRoot, 0, false)
		if !ok {
			return errRunHandover
		}
		if onlyIfNone {
			for _, e := range entries {
				if e.live && e.worker != nil && e.worker.Get("run") == runID {
					n, _ := e.worker.Get("pid").(float64)
					pid = int(n)
					return nil
				}
			}
		}
		count := 0.0
		for _, e := range entries {
			if e.live {
				count++
			}
		}
		if legacy != nil {
			counted := false
			for _, e := range entries {
				if e.worker != nil && e.worker.Get("pid") == legacy.Get("pid") && e.worker.Get("start_time") == legacy.Get("start_time") {
					counted = true
				}
			}
			if !counted {
				count++
			}
		}
		if count >= limit {
			return &runFail{fmt.Sprintf("review.workers limit %s reached", runNumber(limit)), false}
		}
		launched, launchedRoot, err := runLaunchWorker(runID, workspace, binary)
		if err != nil {
			return err
		}
		startedAt := runProbe(float64(launched))
		if _, err := runRepin(home, runID, launchedRoot, float64(launched), add); err != nil {
			runStopLaunched(o, launched, startedAt)
			if errors.Is(err, errRunHandover) {
				return &runFail{"the worker registry could not be read", false}
			}
			return err
		}
		pid, started = launched, true
		return nil
	}, filelock.Options{})
	return pid, limit, started, err
}

// --- run reload --run <id>: the refusals before a valid config ---

var (
	runReloadErrno = regexp.MustCompile(`could not read .*: (E[A-Z]+)$`)
)

// runYAMLSyntax is a YAML syntax error Node's parser words (and counts its
// line) its own way, so that report stays with Node. A document that parses
// to something other than a mapping, a duplicate key and a tag that does not
// resolve are worded the same by both (B472: compared on broken fixtures).
func runYAMLSyntax(e *config.Error) bool {
	if e.Kind != "parse-error" {
		return false
	}
	for _, same := range []string{"config root must be a mapping", "DUPLICATE_KEY: ", "TAG_RESOLVE_FAILED: "} {
		if strings.HasPrefix(e.Message, same) {
			return false
		}
	}
	return true
}

// runYAMLLine is Node's reload line: the line of "(line N, column M)" at the
// end of the parser's message, never the message itself.
var runYAMLLine = regexp.MustCompile(`\(line (\d+), column \d+\)$`)

func runReloadPlan(home, runID string) (func(o *runOut) int, handoverReason) {
	record, readErr, ok := runReadRecord(home, runID)
	if !ok {
		return nil, hRunRecord
	}
	if readErr != nil {
		return func(o *runOut) int { return runReport(o, "reload", readErr) }, 0
	}
	if record.Get("status") != "active" {
		fail := &runFail{fmt.Sprintf("run %s has ended", runID), false}
		return func(o *runOut) int { return runReport(o, "reload", fail) }, 0
	}
	workspace, isString := record.Get("workspace").(string)
	if !isString {
		return nil, hRunShape
	}
	_, err := config.LoadSnapshot(workspace)
	if err == nil {
		// B473: a config that loads is validated, diffed and guarded in Go
		return runReloadLoadedPlan(home, runID, record, workspace)
	}
	var cfgErr *config.Error
	if !errors.As(err, &cfgErr) {
		return nil, hRunReload
	}
	// B787: every YAML error carries its line; the reload names it
	var text string
	switch cfgErr.Kind {
	case "not-found":
		text = "no .code-forge.yml in the workspace"
	case "parse-error":
		text = "the config could not be parsed (.code-forge.yml)" // a root that is not a mapping has no line
		if runYAMLLine.MatchString(cfgErr.Message) {
			text = "the config could not be parsed (" + cpLoadErrorText(config.Filename, cfgErr) + ")"
		}
	case "migrate-error":
		text = ".code-forge.yml could not be migrated to the current format"
	default:
		text = ".code-forge.yml could not be read"
		if m := runReloadErrno.FindStringSubmatch(cfgErr.Message); m != nil {
			text += " (" + m[1] + ")"
		}
	}
	return func(o *runOut) int {
		o.err("run reload: " + text + " — nothing changed\n")
		return 1
	}, 0
}
