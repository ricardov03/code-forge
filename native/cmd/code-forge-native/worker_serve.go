package main

// B489: `code-forge worker --run <id>` serves the queue in Go (src/cli/
// worker.mjs runWorker + src/worker/loop.mjs bootWorker). Go serves a run
// only when every part it reaches is ported; the rest goes to Node as a whole
// worker, before anything is written:
//   - the System 1 (Jev) key comes from a source Go does not read like
//     Node (B533: the OS keychain, a ref Node throws on, a store entry Go
//     cannot judge); an env, file-store or 1Password key (B788: `op read`,
//     else the worker starts without Jev and warns) is resolved here and
//     the review round asks Jev in Go;
//   - the run has no config snapshot (loadProjectConfig is not ported here);
//   - a read Go cannot judge like Node (record shape, key, registry).
// While serving, the first ticket RunTicket leaves to Node (or an autopilot
// approval / grant Go does not decide) stops the Go worker: running tickets
// finish, no new one starts, the announcement is withdrawn and this process
// becomes the Node worker (same pid and start time), which then serves every
// ticket still pending. See native/worker/serve.go for the split rule.
// B534: the commit watch (review.file_loop: watch) runs in Go
// (native/worker/watch.go); a watch shape Go does not reproduce stops the
// worker the same way (worker-watch-shape), before that tick writes.

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/cpuguard"
	"github.com/ricardov03/code-forge/native/daemonclient"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/jev"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

// Seams for tests: the daemon start, the Jev probe and the signals.
var (
	workerStartDaemon = startNativeDaemon
	workerJevProbe    = worker.JevProbe{}
	workerSignals     = func(c chan<- os.Signal) func() {
		signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
		return func() { signal.Stop(c) }
	}
	// workerServing runs once the Go loop serves (tests stop it from here).
	workerServing = func(*worker.Loop) {}
	// workerOrphans is the orphan clean-up after a drain (reaper sweep); it
	// ends early once stopping reports the worker's stop (B734).
	workerOrphans = func(run string, stopping func() bool) func() {
		return (&worker.OrphanSweep{RunID: run, Stopping: stopping}).Sweep
	}
	// workerNow is the key resolver's clock; workerJevOpts are askJev's
	// options other than the key (B533 tests point URL at a fake Jev).
	workerNow     = time.Now
	workerJevOpts = jev.Opts{}
)

type workerServeArgs struct {
	runID, cwd string
	hasCwd     bool
	pollMs     int
	once       bool
}

// workerServePlan is bootWorker up to createWorker: refusals Node makes print
// as Node prints them; a case Go does not serve returns its hand-over reason.
// The last result is the Jev key resolver (B533): it runs resolveJevKey's
// side effects (an expired entry deleted, an entry cut to the cache hours)
// and gives the key ("" none) and every value Node registers for redaction.
func workerServePlan(home string, a workerServeArgs) (*worker.TicketRunner, map[string]any, func(o *runOut) int, handoverReason, func() (string, []string, string)) {
	fail := func(message string) func(o *runOut) int {
		return func(o *runOut) int { o.err("worker: " + message + "\n"); return 1 }
	}
	record, err := state.ReadRun(home, a.runID)
	if err != nil {
		return nil, nil, nil, hWorkerRecord, nil
	}
	if status, _ := record.Get("status").(string); status != "active" {
		return nil, nil, fail("run " + a.runID + " has ended"), 0, nil
	}
	dir := a.cwd
	if !a.hasCwd {
		workspace, isString := record.Get("workspace").(string)
		if !isString {
			return nil, nil, nil, hWorkerShape, nil
		}
		dir = workspace
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, nil, nil, hWorkerShape, nil
	}
	root, err := gitx.RepoTop(dir)
	if err != nil {
		return nil, nil, fail("not inside a git repository"), 0, nil
	}
	slug, isString := record.Get("project").(string)
	if !isString {
		return nil, nil, nil, hWorkerShape, nil
	}
	runner := &worker.TicketRunner{Home: home, RunID: a.runID, RepoRoot: root, Slug: slug}
	runner.ResolveWarnings = func(t worker.FixLoopTicket, r worker.FixLoopRequest, outcome ledger.Object) (ledger.Object, error) {
		return apfResolveWarnings(home, a.runID, t, r, outcome)
	}
	runner.Found = func(block string, entries []ledger.Object) {
		apfFoundReview(safeStderr, home, a.runID, block, entries)
	}
	cfg, bad, err := runner.ConfigInForce()
	if err != nil {
		return nil, nil, nil, hWorkerRecord, nil
	}
	if bad {
		return nil, nil, fail("run " + a.runID + ": the config snapshot in the run record is missing or altered"), 0, nil
	}
	if cfg == nil {
		return nil, nil, nil, hWorkerConfig, nil
	}
	jevKey, reason := workerJevResolver(cfg, home)
	if reason != 0 {
		return nil, nil, nil, reason, nil
	}
	runner.Cfg = cfg
	return runner, cfg, nil, 0, jevKey
}

// workerJevResolver is loop.mjs resolveJevKey decided before any write: the
// env variable, the macOS keychain through `security` (B610) and the file
// store run in Go (doctor's jevKeyChain); where Go cannot open the keychain
// (not macOS, `security` failing) a key Go proves absent is none, any other
// goes to Node.
//
// B788: a 1Password `op://` reference with no unexpired cached key is read
// with `op read` and cached as doctor does (each attempt capped by
// workerOpBudget, so the worker announces inside run start's wait). When op
// fails, or the key store index cannot be rewritten, the worker starts
// without Jev and the third result is one warning line naming the fix.
func workerJevResolver(cfg map[string]any, home string) (func() (string, []string, string), handoverReason) {
	chain, plan, reason := jevKeyChain(cfg, home, float64(workerNow().UnixMilli()), true)
	opRef := workerJevOpRef(cfg)
	switch {
	case plan.badRef:
		return nil, hWorkerJevRef
	case chain != nil:
		return func() (string, []string, string) {
			restore := workerCapOpTimeout()
			r := chain()
			restore()
			warning := ""
			if !r.hasKey && opRef != "" {
				why := strings.TrimSuffix(strings.TrimPrefix(r.row.detail, "jev key not resolved"), "; System 1 falls back to rules")
				warning = "worker: warning: jev key not read from 1Password" + why +
					"; reviews run without Jev (System 1 falls back to rules). Fix: sign in to 1Password (op signin, or unlock the app) and run code-forge keys test jev; the next worker start uses the cached key\n"
			}
			return r.key, r.secrets, warning
		}, 0
	case reason == hDoctorKeyRefresh:
		return func() (string, []string, string) {
			return "", nil, "worker: warning: jev key not resolved (the key store index " +
				filepath.Join(home, ".code-forge", "store", "index.json") +
				" cannot be updated); reviews run without Jev (System 1 falls back to rules). Fix: run code-forge keys test jev\n"
		}, 0
	case reason == hDoctorKeyStore && os.Getenv("CODE_FORGE_KEY_BACKEND") != "file":
		if worker.JevKeyAbsent(cfg, workerJevProbe) {
			return func() (string, []string, string) { return "", nil, "" }, 0
		}
		return nil, hWorkerJevKeychain
	}
	return nil, hWorkerJevStore
}

// workerOpBudget caps each `op read` attempt the worker makes (B788): run
// start waits runLaunchTimeout (15 s) for the announce, and op retries once.
var workerOpBudget = 6 * time.Second

// workerCapOpTimeout caps opAttemptTimeout at workerOpBudget until the
// returned restore runs.
func workerCapOpTimeout() func() {
	prev := opAttemptTimeout
	opAttemptTimeout = func(attempt int) time.Duration {
		if d := prev(attempt); d < workerOpBudget {
			return d
		}
		return workerOpBudget
	}
	return func() { opAttemptTimeout = prev }
}

// workerJevOpRef is the config's Jev reference (system1.key, else keys.jev)
// when it is an op:// reference, else "".
func workerJevOpRef(cfg map[string]any) string {
	var value any
	if sys, ok := cfg["system1"].(map[string]any); ok {
		value = sys["key"]
	}
	if value == nil {
		if keys, ok := cfg["keys"].(map[string]any); ok {
			value = keys["jev"]
		}
	}
	if ref, ok := value.(string); ok && strings.HasPrefix(ref, "op://") {
		return ref
	}
	return ""
}

// workerRunRoot is tmp.mjs runRoot: the run's root, made if missing, with
// this process recorded in owner.json (never reused as found).
func workerRunRoot(run string, cfg map[string]any) (string, error) {
	var root *string
	if tmp, ok := cfg["tmp"].(map[string]any); ok {
		if s, ok := tmp["root"].(string); ok {
			root = &s
		}
	}
	return contextMakeRunRoot(run, root)
}

// Seams for tests of startNativeDaemon (B737): the daemon binary, one ping
// (timeout 0: the client's default), the pause between pings and the clock.
var (
	daemonStartBinary = os.Executable
	daemonStartPing   = func(run string, timeout time.Duration) bool {
		answer, _ := daemonclient.Request(run, map[string]any{"method": "ping"}, timeout)
		return answer != nil
	}
	daemonStartSleep = time.Sleep
	daemonStartNow   = time.Now
	// daemonStartBudget is the nominal length of Node's wait (100 tries,
	// 20 ms apart) as a wall-time limit (B737).
	daemonStartBudget = 2 * time.Second
)

// startNativeDaemon is native.mjs startNativeDaemon: a daemon already
// answering is left alone; else this binary serves one until stop.
func startNativeDaemon(run string, cfg map[string]any) (func(), error) {
	noop := func() {}
	if !daemonclient.Enabled(cfg) {
		return noop, nil
	}
	if daemonStartPing(run, 0) {
		return noop, nil
	}
	binary, err := daemonStartBinary()
	if err != nil {
		return noop, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return noop, nil
	}
	child := exec.Command(binary, "internal", "serve", "--home", home, "--run", run)
	if err := child.Start(); err != nil {
		return noop, nil
	}
	exited := make(chan struct{})
	go func() { _ = child.Wait(); close(exited) }()
	// B737: Node's 100 tries 20 ms apart, and also at most daemonStartBudget
	// of wall time: under load each try stretched (84 tries took 14.4 s) and
	// the worker missed run start's 15 s launch window. A daemon that is not
	// up yet keeps starting; the worker goes on without it, as after 100 tries.
	began := daemonStartNow()
	for i := 0; i < 100; i++ {
		select {
		case <-exited:
			return noop, nil
		default:
		}
		if daemonStartPing(run, 100*time.Millisecond) {
			break
		}
		if daemonStartNow().Sub(began) >= daemonStartBudget {
			break
		}
		daemonStartSleep(20 * time.Millisecond)
	}
	return func() {
		select {
		case <-exited:
			return
		default:
		}
		_ = child.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
			_ = child.Process.Kill()
			<-exited
		}
	}, nil
}

// workerHandOverUndo withdraws the hand-over announcement a worker left
// (B561); runWorkerVerb runs it after the B690a refusal.
var workerHandOverUndo func()

// workerHandOverDetail is the hand-over text for the handovers.jsonl row and
// workerLogFile the worker's stderr log to trim at exit (B884).
var workerHandOverDetail, workerLogFile string

// workerSetRunRoot is tmp.mjs setRunRoot (loop.mjs, right after runRoot):
// the worker's later children are recorded in <run root>/pids (B573).
func workerSetRunRoot(dir string) {
	lrMu.Lock()
	lrRoot = dir
	lrMu.Unlock()
}

// workerServe boots and serves; handover is the reason to give the worker to
// Node instead ("" none: the code is final).
func workerServe(home string, args []string, a workerServeArgs, o *runOut) (int, handoverReason) {
	processBackground(safeStderr)
	runner, cfg, refuse, reason, jevKey := workerServePlan(home, a)
	if refuse != nil {
		return refuse(o), 0
	}
	if runner == nil {
		return 0, reason
	}
	cpuguard.Apply(cfg)
	contextApplyTmpRoot()
	runRootDir, err := workerRunRoot(a.runID, cfg)
	if err != nil {
		o.err("worker: " + err.Error() + "\n")
		return 1, 0
	}
	workerSetRunRoot(runRootDir)
	key, err := blockclose.ReadKey(home, a.runID)
	if err != nil {
		var stateErr *state.Error
		if errors.As(err, &stateErr) {
			o.err("worker: " + stateErr.Message + "\n")
			return 1, 0
		}
		return 0, hWorkerBoot
	}
	pid := os.Getpid()
	var started any
	if t := filelock.ProcessStartTime(pid); t != nil {
		started = *t
	}
	identity := ledger.Object{{Key: "pid", Value: float64(pid)}, {Key: "started_at", Value: started}}
	runner.Key = key
	runner.Worker = identity
	runner.RunRootDir = runRootDir
	runner.Secrets = []string{hex.EncodeToString(key)}
	// loop.mjs createWorker: resolveJevKey before the boot lock (B533)
	jevValue, jevSecrets, jevWarning := jevKey()
	if jevWarning != "" {
		o.err(jevWarning)
	}
	runner.JevKey = jevValue
	runner.JevOpts = workerJevOpts
	runner.Secrets = append(runner.Secrets, jevSecrets...)
	// B489 step 3: Node's worker sets its process root to the run root
	// (setRunRoot), so a session's child pid entry lands in <run root>/pids.
	jobContext, cancelJobs := context.WithCancel(context.Background())
	defer cancelJobs()
	// Reuse session's TERM → KILL process-group teardown when shutdown cancels
	// the active job. Its ordinary hard timeout remains in force as well.
	runner.SessionDeps = session.Deps{Stderr: safeStderr, PidsRoot: func() (string, error) { return runRootDir, nil },
		HardTimer: workerJobTimer(jobContext)}
	runner.Sleep = func(d time.Duration) {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-jobContext.Done():
		case <-timer.C:
		}
	}
	// SessionDeps.Sleep is only the rate-limit retry backoff (session/session.go),
	// not process teardown. session/exec.go uses its own real time.After and
	// KillGraceMs for TERM → KILL, so cancellation preserves the two-second grace.
	runner.SessionDeps.Sleep = func(ms float64) { runner.Sleep(time.Duration(ms * float64(time.Millisecond))) }
	spawnWarnVerb = "worker"
	runner.Warn = spawnLogWarning

	wk := worker.New(worker.Opts{Home: home, RunID: a.runID, Root: runner.RepoRoot, Cfg: cfg,
		StartDaemon: func() (func(), error) { return workerStartDaemon(a.runID, cfg) }})
	if err := wk.Boot(); err != nil {
		var werr *worker.Error
		if errors.As(err, &werr) {
			o.err("worker: " + werr.Message + "\n" + workerRefusalNext(werr))
			return 1, 0
		}
		return 0, hWorkerBoot
	}
	if r := wk.Repinned; r != nil {
		from := ""
		for i, p := range r.From {
			if i > 0 {
				from += ","
			}
			from += strconv.FormatFloat(p, 'f', -1, 64)
		}
		o.err(fmt.Sprintf("worker: re-pinned run %s from dead pid %s to %d\n", a.runID, from, r.To))
	}
	runner.Stopping = wk.Stopping
	pool := &worker.Pool{Root: runner.RepoRoot, Run: a.runID, PollMs: a.pollMs, BootCfg: cfg,
		Settings: runner.Settings, FileKey: runner.FileKey, ProviderHint: runner.ProviderHint,
		Warn: runner.Warn, Stderr: safeStderr, Stopping: wk.Stopping,
		GuardPath: filepath.Join(home, ".code-forge", "runs", a.runID+".json")}
	runner.Pool = pool
	loop := &worker.Loop{Worker: wk, Pool: pool, Runner: runner, PollMs: a.pollMs}
	lifetime := worker.NewLaneLifetime()
	// A background-priority orphan sweep can span many pool ticks. Check
	// lifetime at its existing stop checkpoints too, so a dead review owner
	// need not wait for every process environment to be inspected.
	loop.CleanOrphans = workerOrphans(a.runID, func() bool {
		lifetime.Check(loop)
		return wk.Stopping()
	})
	pool.RunOne = loop.RunOne
	pool.Stop = func() {
		loop.StopWith("run-record-missing", "the run record is gone (the run was ended or its record removed)")
	}
	loop.ApprovalsServed = workerApprovalsServed(home, a.runID)
	loop.CheckApprovals = workerCheckApprovals(home, a.runID)
	loop.PublishClock = func(now time.Time) error {
		_, _, err := bnRefresh(home, a.runID, now)
		return err
	}
	pool.ExpiryCheck = func() error {
		lifetime.Check(loop)
		return loop.ExpiryCheck()
	}
	pool.WatchTick = (&worker.Watch{Runner: runner, HandOff: loop.HandOff}).Tick
	workerLogFile = wexitLogPath(runner.RepoRoot, pid)
	if a.once {
		done, err := loop.Once()
		if reason := loop.Handoff(); reason != "" {
			_ = runner.ExitRow("handover", reason, identity)
			workerHandOverUndo = wk.RetractHandOver
			workerHandOverDetail = reason
			return 0, workerHandoffReason(reason)
		}
		if err != nil {
			o.err("worker: " + err.Error() + "\n")
			return 1, 0
		}
		o.err(fmt.Sprintf("worker: drained %d ticket(s)\n", done))
		return 0, 0
	}
	loop.Idle = worker.NewLaneIdle(runner)
	signals := make(chan os.Signal, 2)
	stopSignals := workerSignals(signals)
	signalDone := make(chan struct{})
	defer close(signalDone)
	defer stopSignals()
	go func() {
		select {
		case sig := <-signals:
			loop.StopWith("signal", "stopped by signal "+sig.String())
			cancelJobs()
		case <-signalDone:
		}
	}()
	jevState := "absent (fallback)"
	if jevValue != "" {
		jevState = "resolved"
	}
	o.err(fmt.Sprintf("worker: pid %d serving run %s · jev key %s\n", pid, a.runID, jevState))
	workerServing(loop)
	loop.Run()
	// B884: one signed worker.exit row says why the serving worker stopped.
	exitReason, exitDetail := loop.ExitReason()
	if exitReason == "" {
		exitReason, exitDetail = "stopped", "the worker was asked to stop"
	}
	_ = runner.ExitRow(exitReason, exitDetail, identity)
	if reason := loop.Handoff(); reason != "" {
		workerHandOverUndo = wk.RetractHandOver
		workerHandOverDetail = reason
		return 0, workerHandoffReason(reason)
	}
	o.err("worker: stopped\n")
	return 0, 0
}

// workerHandoffReason names why the loop gave the worker to Node: a commit
// watch shape Go does not reproduce (B534), else a ticket shape.
func workerHandoffReason(reason string) handoverReason {
	if strings.HasPrefix(reason, worker.WatchHandOff) {
		return hWorkerWatchShape
	}
	return hWorkerTicket
}

// workerJobTimer combines the job cancellation with the session hard deadline.
// Each stopped session joins its timer goroutine, including ordinary exits.
func workerJobTimer(ctx context.Context) session.HardTimer {
	return func(d time.Duration) (<-chan time.Time, func()) {
		fire := make(chan time.Time, 1)
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case at := <-timer.C:
				fire <- at
			case <-ctx.Done():
				fire <- time.Now()
			case <-stop:
			}
		}()
		return fire, func() { close(stop); <-done }
	}
}
