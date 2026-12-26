package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
)

const ciMacProofUsage = "usage: code-forge ci mac-proof --sha <sha> --cwd <dir>"

func ciMacProofPath(cwd, sha string) string {
	return filepath.Join(review.MainCheckout(cwd), ".code-forge", "ci-proofs", sha+".json")
}

func ciMacProofTree(cwd, sha string) error {
	head, err := gitx.Run(cwd, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(head) != sha {
		return fmt.Errorf("HEAD must equal --sha %s", sha)
	}
	status, err := gitx.Run(cwd, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) != "" {
		return fmt.Errorf("worktree must be clean")
	}
	return nil
}

func ciMacProofCommand(args []string) int {
	f := flag.NewFlagSet("ci mac-proof", flag.ContinueOnError)
	f.SetOutput(safeStderr)
	sha, cwd := f.String("sha", "", "Exact HEAD commit"), f.String("cwd", "", "Clean worktree")
	if err := f.Parse(args); err != nil {
		fmt.Fprintln(safeStderr, ciMacProofUsage)
		return 2
	}
	if f.NArg() != 0 || !regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`).MatchString(*sha) || *cwd == "" {
		fmt.Fprintln(safeStderr, ciMacProofUsage)
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(safeStderr, "ci mac-proof: "+err.Error()); return 1 }
	if runtime.GOOS != "darwin" {
		return fail(fmt.Errorf("macOS proof must run on macOS"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	root, err := gitx.RepoTop(*cwd)
	if err != nil {
		return fail(err)
	}
	if err = ciMacProofTree(root, *sha); err != nil {
		return fail(err)
	}
	path := ciMacProofPath(root, *sha)
	// Invalidate an older receipt before attempting another proof for this SHA.
	if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fail(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fail(err)
	}
	records, err := os.MkdirTemp(filepath.Dir(path), "mac-proof-records-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(records)
	logsRoot := filepath.Join(review.MainCheckout(root), ".code-forge", "tmp", "mac-proof")
	if err = os.MkdirAll(logsRoot, 0700); err != nil {
		return fail(err)
	}
	logs, err := os.MkdirTemp(logsRoot, (*sha)[:12]+"-")
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type stepResult struct {
		n       int
		log     string
		seconds float64
		exit    int
		err     error
	}
	runStep := func(n int) stepResult {
		name := fmt.Sprintf("shard%d", n)
		argv := []string{"scripts/ci-local.sh", "shard", strconv.Itoa(n)}
		if n == 6 {
			name = "check"
			argv = []string{"scripts/ci-local.sh", "check", records}
		}
		r := stepResult{n: n, log: filepath.Join(logs, name+".log"), exit: -1}
		log, err := os.Create(r.log)
		if err != nil {
			r.err = err
			return r
		}
		cmd := exec.CommandContext(ctx, "sh", argv...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		killGroup := func() error {
			if cmd.Process == nil {
				return os.ErrProcessDone
			}
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			// Darwin can return EPERM for a group that has already exited.
			if err == syscall.ESRCH || (runtime.GOOS == "darwin" && err == syscall.EPERM) {
				return os.ErrProcessDone
			}
			return err
		}
		cmd.Cancel = killGroup
		cmd.WaitDelay = time.Second
		cmd.Dir = root
		cmd.Env = append(gitx.ChildEnv(), "CI_LOCAL_RECORDS="+records)
		if os.Getenv("GOMAXPROCS") == "" {
			cmd.Env = append(cmd.Env, "GOMAXPROCS=2")
		}
		cmd.Stdout, cmd.Stderr = log, log
		start := time.Now()
		r.err = cmd.Run()
		// Also stop descendants left behind by a step that exited on its own.
		_ = killGroup()
		r.seconds = time.Since(start).Seconds()
		if cmd.ProcessState != nil {
			r.exit = cmd.ProcessState.ExitCode()
		}
		if closeErr := log.Close(); r.err == nil {
			r.err = closeErr
		}
		return r
	}
	results := make(chan stepResult, 5)
	var lanes sync.WaitGroup
	for _, first := range []int{1, 2} {
		lanes.Add(1)
		go func(first int) {
			defer lanes.Done()
			for n := first; n <= 5 && ctx.Err() == nil; n += 2 {
				r := runStep(n)
				results <- r
				if r.err != nil {
					cancel()
					return
				}
			}
		}(first)
	}
	go func() { lanes.Wait(); close(results) }()
	shards := make([]any, 5)
	var shardErr error
	for r := range results {
		fmt.Fprintf(safeStdout, "shard %d exit=%d seconds=%.3f log=%s\n", r.n, r.exit, r.seconds, r.log)
		if r.err != nil && shardErr == nil {
			shardErr = fmt.Errorf("shard %d failed: %w; log=%s", r.n, r.err, r.log)
		}
		shards[r.n-1] = map[string]any{"shard": r.n, "exit_code": r.exit, "seconds": r.seconds}
	}
	if shardErr != nil {
		return fail(shardErr)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	r := runStep(6)
	fmt.Fprintf(safeStdout, "check exit=%d seconds=%.3f log=%s\n", r.exit, r.seconds, r.log)
	if r.err != nil {
		return fail(fmt.Errorf("check failed: %w; log=%s", r.err, r.log))
	}
	check, err := os.ReadFile(r.log)
	if err != nil {
		return fail(err)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	// A moving or edited checkout cannot attest to the requested commit.
	if err = ciMacProofTree(root, *sha); err != nil {
		return fail(err)
	}
	summary := ""
	for _, line := range strings.Split(string(check), "\n") {
		if strings.HasPrefix(line, "macos: listed=") {
			summary = line
		}
	}
	if summary == "" {
		return fail(fmt.Errorf("check returned no macos summary"))
	}
	fmt.Fprintln(safeStdout, summary)
	host, err := os.Hostname()
	if err != nil {
		return fail(err)
	}
	key, err := hookReceiptKey(true)
	if err != nil {
		return fail(err)
	}
	sign.KeyLoaded(key)
	row, err := sign.SignRow(map[string]any{"kind": "ci.mac-proof", "sha": *sha, "shards": shards, "check": map[string]any{"exit_code": 0, "summary": summary}, "host": host, "os": runtime.GOOS}, key)
	if err != nil {
		return fail(err)
	}
	data, err := json.MarshalIndent(row, "", "  ")
	if err != nil {
		return fail(err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mac-proof-")
	if err != nil {
		return fail(err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fail(err)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fail(err)
	}
	fmt.Fprintln(safeStdout, path)
	return 0
}

func ciMacProofValid(cwd, sha string) bool {
	if !regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`).MatchString(sha) {
		return false
	}
	data, err := os.ReadFile(ciMacProofPath(cwd, sha))
	if err != nil {
		return false
	}
	var row map[string]any
	if json.Unmarshal(data, &row) != nil || row["kind"] != "ci.mac-proof" || row["sha"] != sha || row["os"] != "darwin" {
		return false
	}
	key, err := hookReceiptKey(false)
	if err != nil {
		return false
	}
	sign.KeyLoaded(key)
	valid, err := sign.VerifyRow(row, key)
	if err != nil || !valid.OK {
		return false
	}
	shards, ok := row["shards"].([]any)
	if !ok || len(shards) != 5 {
		return false
	}
	for i, value := range shards {
		shard, ok := value.(map[string]any)
		if !ok || shard["shard"] != float64(i+1) || shard["exit_code"] != float64(0) {
			return false
		}
		seconds, ok := shard["seconds"].(float64)
		if !ok || seconds < 0 {
			return false
		}
	}
	check, ok := row["check"].(map[string]any)
	return ok && check["exit_code"] == float64(0) && strings.HasPrefix(fmt.Sprint(check["summary"]), "macos: listed=")
}

var ciMacProofJob = regexp.MustCompile(`(?i)^(?:macOS shard ([1-5])|go native \(macOS stable, shard ([1-5])\))$`)
var ciMacProofMissing = regexp.MustCompile(`^macos: missing shard ([1-5]) (?:in test-time-records|(?:race|plain) part)$`)
var ciMacProofNotRun = regexp.MustCompile(`^macos: [0-9]+ tests not run \(missing shard ([1-5](?:,[1-5])*)\)$`)

// ciMacProofCoverage is the shared per-red-run proof decision after
// ciNoRunnerInspect. Callers keep their pending/rerun handling before this
// decision. A positive count reports runnerless macOS jobs covered by the
// exact SHA's proof; approved IDs also include verified test-times fallout.
// No IDs are approved without a valid proof.
func ciMacProofCoverage(cwd, sha string, check ciNoRunnerCheck, gh func(...string) (string, error), run ciRun) (eligible bool, jobs int, approved map[int64]bool) {
	eligible, ids := ciMacProofEligible(check, gh, run)
	if eligible && ciMacProofValid(cwd, sha) {
		return eligible, len(check.Jobs), ids
	}
	return eligible, 0, nil
}

// ciMacProofRuns takes the shared decision for every red run of sha (B1416: release check and the
// base check of block open). It is eligible only when every run is; jobs and approved are set only
// when the proof covers them all.
func ciMacProofRuns(cwd, sha string, gh func(...string) (string, error), red []ciRun) (eligible bool, jobs int, approved map[int64]bool) {
	covered := true
	ids := map[int64]bool{}
	for _, run := range red {
		check, err := ciNoRunnerInspect(gh, run)
		if err != nil {
			return false, 0, nil
		}
		ok, n, runIDs := ciMacProofCoverage(cwd, sha, check, gh, run)
		if !ok {
			return false, 0, nil
		}
		covered = covered && n > 0
		jobs += n
		for id := range runIDs {
			ids[id] = true
		}
	}
	if len(red) == 0 || !covered {
		return len(red) > 0, 0, nil
	}
	return true, jobs, ids
}

// Eligibility is independent of retry count and proof validity. Every red job
// must be identified; timestamps alone never establish test-times causality.
func ciMacProofEligible(check ciNoRunnerCheck, gh func(...string) (string, error), run ciRun) (bool, map[int64]bool) {
	if len(check.Jobs) == 0 || check.Status != "completed" {
		return false, nil
	}
	missing, ids := map[string]bool{}, map[int64]bool{}
	for _, job := range check.Jobs {
		m := ciMacProofJob.FindStringSubmatch(job.Name)
		if m == nil {
			return false, nil
		}
		shard := m[1] + m[2]
		missing[shard] = true
		ids[job.DatabaseID] = true
	}
	allMissing := true
	for _, job := range check.AllJobs {
		if ciMacProofJob.MatchString(job.Name) && !ids[job.DatabaseID] {
			allMissing = false
		}
	}
	approved := map[int64]bool{}
	for id := range ids {
		approved[id] = true
	}
	for _, job := range check.AllJobs {
		if ciGreen(job.Conclusion) || ids[job.DatabaseID] {
			continue
		}
		if job.Name != "test-times" || job.Status != "completed" || job.Conclusion != "failure" {
			return false, nil
		}
		log, err := gh("run", "view", fmt.Sprint(run.DatabaseID), "--job", fmt.Sprint(job.DatabaseID), "--log-failed")
		if err != nil || !ciMacProofFallout(log, missing, allMissing) {
			return false, nil
		}
		approved[job.DatabaseID] = true
	}
	return true, approved
}

func ciMacProofFallout(log string, missing map[string]bool, allMissing bool) bool {
	found, group := false, false
	for i, line := range strings.Split(log, "\n") {
		if fields := strings.SplitN(line, "\t", 3); len(fields) == 3 {
			if fields[0] != "test-times" {
				return false
			}
			line = fields[2]
		}
		if i == 0 {
			// B1416: GitHub's log text starts with a byte order mark.
			line = strings.TrimPrefix(line, "\ufeff")
		}
		line = strings.TrimSpace(landCIStamp.ReplaceAllString(line, ""))
		line = regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(line, "")
		if strings.HasPrefix(line, "##[group]") {
			group = true
			continue
		}
		if line == "##[endgroup]" {
			group = false
			continue
		}
		if group {
			continue
		}
		if strings.HasPrefix(line, "go: downloading ") {
			continue
		}
		line = strings.TrimPrefix(line, "test-times: ")
		if line == "macos: missing lane in test-time-records" {
			if !allMissing {
				return false
			}
			found = true
			continue
		}
		if m := ciMacProofMissing.FindStringSubmatch(line); m != nil {
			if !missing[m[1]] {
				return false
			}
			found = true
			continue
		}
		if m := ciMacProofNotRun.FindStringSubmatch(line); m != nil {
			for _, shard := range strings.Split(m[1], ",") {
				if !missing[shard] {
					return false
				}
			}
			found = true
			continue
		}
		// The table, summaries and Actions shell wrapper are not failure lines.
		if line == "" || line == "exit status 1" || line == "##[error]Process completed with exit code 1." || strings.HasPrefix(line, "shell:") || strings.HasPrefix(line, "env:") || strings.HasPrefix(line, "go run ./cmd/cf-testtimes check ") || strings.HasPrefix(line, "test\tlane\tseconds\tresult") {
			continue
		}
		if regexp.MustCompile(`^(?:linux-race|linux-go1\.22|macos): listed=[0-9]+ run=[0-9]+ skipped=[0-9]+ seconds=[0-9.]+$`).MatchString(line) {
			continue
		}
		if regexp.MustCompile(`^\S+\t(?:linux-race|linux-go1\.22|macos)\t[0-9.]+\t(?:pass|skip)$`).MatchString(line) {
			continue
		}
		return false
	}
	return found
}

func ciMacProofLine(cwd, sha string, n int) string {
	return fmt.Sprintf("ci: %d macOS job(s) got no runner; accepted local macOS proof %s for %s (B1345)", n, ciMacProofPath(cwd, sha), landCIShort(sha))
}
func ciMacProofHint(cwd, sha string) string {
	return closeCommand([]string{"code-forge", "ci", "mac-proof", "--sha", sha, "--cwd", cwd})
}
