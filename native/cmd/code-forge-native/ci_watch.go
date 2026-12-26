package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/healq"
)

// B430: `code-forge ci watch` follows the GitHub Actions runs of one commit
// through the gh CLI on PATH. Success exits 0; a failure names the failing
// jobs and tests, queues a heal item of kind ci and exits 1; no run after
// ciNoRunAfter exits 2; still running at --timeout exits 3.
//
// B448: a GitHub API rate-limit reply is never a CI result. The watch waits
// until the limit resets (read from `gh api rate_limit`, which does not count
// against the limit) or backs off 60s doubling to 15m, prints one wait line
// each time, and gives up with status rate_limited (exit 4) only when the next
// retry falls past --timeout. Polling makes one `gh run list` call per 30s.
// One watch per repo and commit: a second start finds the first one's lock
// (the shared code-forge lock files) and exits 0 without watching.

func init() { routes["ci"] = runCI }

const ciUsage = "usage: code-forge ci watch --sha <sha> [--run <r>] [--timeout 30m] [--cwd <dir>] [--json]"

// Test seams: the poll interval, the no-run limit, the rate-limit backoff and the clock.
var (
	ciPollInterval = 30 * time.Second
	ciNoRunAfter   = 5 * time.Minute
	ciBackoffStart = 60 * time.Second
	ciBackoffMax   = 15 * time.Minute
	ciSleep        = time.Sleep
	ciNow          = time.Now
)

type ciRun struct {
	DatabaseID int64  `json:"databaseId"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Name       string `json:"name"`
	// Event is the run's trigger (push, pull_request); only the land CI
	// gate asks gh for it (B956).
	Event string `json:"event,omitempty"`
}

type ciOptions struct {
	sha, run, cwd string
	timeout       time.Duration
	json          bool
}

func ciParse(args []string) (ciOptions, string) {
	o := ciOptions{timeout: 30 * time.Minute}
	if len(args) == 0 || args[0] != "watch" {
		return o, ciUsage
	}
	seen := map[string]bool{}
	for i := 1; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if seen[name] {
			return o, name + " given more than once"
		}
		seen[name] = true
		if name == "--json" {
			if inline {
				return o, "--json takes no value"
			}
			o.json = true
			continue
		}
		if name != "--sha" && name != "--run" && name != "--timeout" && name != "--cwd" {
			return o, ciUsage
		}
		if !inline {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return o, name + " needs a value"
			}
			i++
			value = args[i]
		}
		switch name {
		case "--sha":
			if !regexp.MustCompile(`^[0-9a-f]{7,64}$`).MatchString(value) {
				return o, "--sha must be a hex commit id"
			}
			o.sha = value
		case "--run":
			if !healq.ValidRun(value) {
				return o, "--run must be a run id"
			}
			o.run = value
		case "--timeout":
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return o, "--timeout must look like 30m or 90s"
			}
			o.timeout = d
		case "--cwd":
			o.cwd = value
		}
	}
	if o.sha == "" {
		return o, "--sha is required"
	}
	return o, ""
}

func runCI(args []string) int {
	if len(args) > 0 && args[0] == "mac-proof" {
		for _, arg := range args[1:] {
			if arg == "--help" || arg == "-h" {
				fmt.Fprintln(safeStdout, ciMacProofUsage)
				return 0
			}
		}
		return ciMacProofCommand(args[1:])
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			fmt.Fprintln(safeStdout, ciUsage)
			return 0
		}
	}
	o, message := ciParse(args)
	if message != "" {
		if message != ciUsage {
			fmt.Fprintln(safeStderr, "ci watch: "+message)
		}
		fmt.Fprintln(safeStderr, ciUsage)
		return 2
	}
	return ciWatch(o)
}

// ciGh runs gh from PATH in cwd and returns stdout.
func ciGh(cwd string, args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	cmd.Dir = cwd
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		text := strings.TrimSpace(errOut.String())
		if text == "" {
			text = err.Error()
		}
		return out.String(), fmt.Errorf("gh %s: %s", strings.Join(args[:2], " "), text)
	}
	return out.String(), nil
}

// ciRateLimited reports a GitHub API rate-limit reply (HTTP 403 or 429 with
// "rate limit" in the text, or gh's bare "API rate limit exceeded").
func ciRateLimited(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "rate limit")
}

// ciLimiter runs gh and sits out rate-limit replies until a deadline.
type ciLimiter struct {
	cwd      string
	deadline time.Time
	backoff  time.Duration
	// gaveUp is set when a rate-limit wait would pass the deadline.
	gaveUp  bool
	retryAt time.Time
}

// gh runs one gh call; on a rate-limit reply it waits and retries the same call.
func (l *ciLimiter) gh(args ...string) (string, error) {
	for {
		out, err := ciGh(l.cwd, args...)
		if !ciRateLimited(err) {
			if err == nil {
				l.backoff = 0
			}
			return out, err
		}
		retry := l.next()
		if retry.After(l.deadline) {
			l.gaveUp, l.retryAt = true, retry
			return out, err
		}
		fmt.Fprintf(safeStderr, "ci watch: GitHub API rate limit; retry at %s UTC\n", retry.UTC().Format("15:04"))
		ciSleep(retry.Sub(ciNow()))
	}
}

// next is the reset time from `gh api rate_limit` when the core limit is used
// up, else now plus a backoff of 60s doubling to 15m.
func (l *ciLimiter) next() time.Time {
	now := ciNow()
	if out, err := ciGh(l.cwd, "api", "rate_limit"); err == nil {
		var limits struct {
			Resources struct {
				Core struct {
					Remaining *int  `json:"remaining"`
					Reset     int64 `json:"reset"`
				} `json:"core"`
			} `json:"resources"`
		}
		if json.Unmarshal([]byte(out), &limits) == nil {
			core := limits.Resources.Core
			reset := time.Unix(core.Reset, 0).Add(5 * time.Second)
			if core.Remaining != nil && *core.Remaining == 0 && reset.After(now) {
				return reset
			}
		}
	}
	if l.backoff == 0 {
		l.backoff = ciBackoffStart
	} else if l.backoff *= 2; l.backoff > ciBackoffMax {
		l.backoff = ciBackoffMax
	}
	return now.Add(l.backoff)
}

// ciLock takes the one-watch-per-repo-and-commit lock. ok false means another
// live ci watch holds it; a lock that cannot be taken for another reason only
// warns, so the watch still runs.
func ciLock(cwd, sha string) (release func(), ok bool) {
	repo, err := gitx.RepoTop(cwd)
	if err != nil {
		repo = cwd
	}
	full := sha
	if out, err := gitx.Run(cwd, "rev-parse", "--verify", "--quiet", sha+"^{commit}"); err == nil && strings.TrimSpace(out) != "" {
		full = strings.TrimSpace(out)
	}
	lock, err := filelock.TryLock("ci-watch "+repo+" "+full, filelock.Options{})
	if err != nil {
		fmt.Fprintln(safeStderr, "ci watch: watch lock not taken: "+err.Error())
		return func() {}, true
	}
	if !lock.OK {
		return func() {}, false
	}
	return lock.Release, true
}

type ciReport struct {
	SHA              string            `json:"sha"`
	Status           string            `json:"status"`
	Runs             []ciRun           `json:"runs"`
	FailedJobs       []string          `json:"failed_jobs,omitempty"`
	FailedTests      []string          `json:"failed_tests,omitempty"`
	Blocks           []string          `json:"blocks,omitempty"`
	Heal             string            `json:"heal,omitempty"`
	Message          string            `json:"message,omitempty"`
	NoRunnerReruns   []ciNoRunnerRerun `json:"no_runner_reruns,omitempty"`
	noRunnerJobs     map[int64][]ciNoRunnerJob
	macProofEligible map[int64]bool
}

func ciWatch(o ciOptions) int {
	report := ciReport{SHA: o.sha, Runs: []ciRun{}}
	finish := func(status, message string, code int) int {
		report.Status, report.Message = status, message
		if o.json {
			_ = json.NewEncoder(safeStdout).Encode(report)
		} else {
			fmt.Fprintln(safeStdout, "ci watch: "+message)
		}
		if code != 0 && o.json {
			fmt.Fprintln(safeStderr, "ci watch: "+message)
		}
		return code
	}
	cwd := o.cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	release, ok := ciLock(cwd, o.sha)
	if !ok {
		return finish("already_running", "another ci watch is already watching "+o.sha+"; not starting a second one", 0)
	}
	defer release()
	started := ciNow()
	limiter := &ciLimiter{cwd: cwd, deadline: started.Add(o.timeout)}
	rateLimited := func() int {
		return finish("rate_limited", fmt.Sprintf("GitHub API rate limit, gave up watching %s: the next retry (%s UTC) is past the %s timeout; CI result unknown, not a CI failure", o.sha, limiter.retryAt.UTC().Format("15:04"), o.timeout), 4)
	}
	// GitHub may serve the old completed attempt for a while after a rerun.
	rerunAttempt := map[int64]int{}
	inspectFailures := map[int64]int{}
	lastError := ""
	for {
		out, err := limiter.gh("run", "list", "--commit", o.sha, "--json", "databaseId,status,conclusion,name")
		if limiter.gaveUp {
			return rateLimited()
		}
		runs := []ciRun{}
		if err == nil {
			if jerr := json.Unmarshal([]byte(out), &runs); jerr != nil {
				err = fmt.Errorf("gh run list: unreadable JSON: %v", jerr)
			}
		}
		if err != nil {
			// A gh hiccup is transient; it only ends the watch at the timeout.
			lastError = err.Error()
			fmt.Fprintln(safeStderr, "ci watch: "+lastError)
		} else {
			report.Runs = runs
			if len(runs) == 0 && ciNow().Sub(started) >= ciNoRunAfter {
				return finish("no_run", "no CI run for "+o.sha, 2)
			}
			if len(runs) > 0 && ciAllDone(runs) {
				failed := []ciRun{}
				for _, r := range runs {
					if !ciGreen(r.Conclusion) {
						failed = append(failed, r)
					}
				}
				if len(failed) == 0 {
					return finish("success", fmt.Sprintf("CI passed for %s (%d runs)", o.sha, len(runs)), 0)
				}
				terminal := []ciRun{}
				freshGreen := 0
				report.noRunnerJobs = map[int64][]ciNoRunnerJob{}
				report.macProofEligible = map[int64]bool{}
				proofJobs := 0
				for _, r := range failed {
					check, err := ciNoRunnerInspect(limiter.gh, r)
					if limiter.gaveUp {
						if len(terminal) > 0 {
							return ciFailure(o, cwd, limiter, terminal, &report, finish)
						}
						return rateLimited()
					}
					// Before a rerun, retry short network errors for at most three
					// reads. An accepted rerun stays pending until the watch timeout.
					if err != nil && (rerunAttempt[r.DatabaseID] > 0 || landCIGhNetwork(err) && inspectFailures[r.DatabaseID] < 2) {
						inspectFailures[r.DatabaseID]++
						fmt.Fprintln(safeStderr, "ci watch: "+err.Error())
						continue
					}
					if err == nil {
						inspectFailures[r.DatabaseID] = 0
					}
					if err == nil && check.Status != "" {
						if check.Status != "completed" {
							continue
						}
						if ciGreen(check.Conclusion) {
							freshGreen++
							for i := range report.Runs {
								if report.Runs[i].DatabaseID == r.DatabaseID {
									report.Runs[i].Status, report.Runs[i].Conclusion = check.Status, check.Conclusion
								}
							}
							continue
						}
					}
					report.noRunnerJobs[r.DatabaseID] = check.Jobs
					eligible, coveredJobs := false, 0
					if err == nil {
						eligible, coveredJobs, _ = ciMacProofCoverage(cwd, o.sha, check, limiter.gh, r)
					}
					if limiter.gaveUp {
						if len(terminal) > 0 {
							return ciFailure(o, cwd, limiter, terminal, &report, finish)
						}
						return rateLimited()
					}
					if eligible {
						report.macProofEligible[r.DatabaseID] = true
						if coveredJobs > 0 {
							proofJobs += coveredJobs
							freshGreen++
							continue
						}
					}
					if err == nil && check.Attempt > 0 && rerunAttempt[r.DatabaseID] == check.Attempt {
						continue
					}
					if err == nil && check.Retry {
						_, err = limiter.gh(ciNoRunnerRerunArgs(r.DatabaseID, check.Jobs)...)
						if limiter.gaveUp {
							if len(terminal) > 0 {
								return ciFailure(o, cwd, limiter, terminal, &report, finish)
							}
							return rateLimited()
						}
						if err == nil {
							for _, job := range check.Jobs {
								line := ciNoRunnerLine("ci watch", r.DatabaseID, job, check.Attempt)
								if o.json {
									fmt.Fprintln(safeStderr, line)
								} else {
									fmt.Fprintln(safeStdout, line)
								}
								report.NoRunnerReruns = append(report.NoRunnerReruns, ciNoRunnerRerun{r.DatabaseID, job.DatabaseID, check.Attempt})
							}
							rerunAttempt[r.DatabaseID] = check.Attempt
							continue
						}
					}
					if err != nil {
						fmt.Fprintln(safeStderr, "ci watch: "+err.Error())
					}
					terminal = append(terminal, r)
				}
				if len(terminal) > 0 {
					return ciFailure(o, cwd, limiter, terminal, &report, finish)
				}
				if freshGreen == len(failed) {
					if proofJobs > 0 {
						writer := safeStdout
						if o.json {
							writer = safeStderr
						}
						fmt.Fprintln(writer, ciMacProofLine(cwd, o.sha, proofJobs))
					}
					return finish("success", fmt.Sprintf("CI passed for %s (%d runs)", o.sha, len(runs)), 0)
				}
			} else if len(runs) > 0 {
				// B1418: macOS jobs that only wait for a machine need no wait with a valid local proof.
				open := slices.DeleteFunc(slices.Clone(runs), func(r ciRun) bool { return r.Status == "completed" && ciGreen(r.Conclusion) })
				line, _ := ciMacProofWaiting(cwd, o.sha, limiter.gh, open)
				if limiter.gaveUp {
					return rateLimited()
				}
				if line != "" {
					writer := safeStdout
					if o.json {
						writer = safeStderr
					}
					fmt.Fprintln(writer, line)
					return finish("success", fmt.Sprintf("CI accepted for %s (%d runs)", o.sha, len(runs)), 0)
				}
			}
		}
		remaining := limiter.deadline.Sub(ciNow())
		if remaining <= 0 {
			message := "CI still running for " + o.sha + " after " + o.timeout.String()
			if lastError != "" && len(report.Runs) == 0 {
				message += " (last gh error: " + lastError + ")"
			}
			return finish("timeout", message, 3)
		}
		ciSleep(min(ciPollInterval, remaining))
	}
}

func ciAllDone(runs []ciRun) bool {
	for _, r := range runs {
		if r.Status != "completed" {
			return false
		}
	}
	return true
}

func ciGreen(conclusion string) bool {
	return conclusion == "success" || conclusion == "skipped" || conclusion == "neutral"
}

var (
	ciTestPatterns = []*regexp.Regexp{
		regexp.MustCompile(`--- FAIL: (\S+)`),
		regexp.MustCompile(`not ok \d+ - (.+?)\s*(?:#.*)?$`),
		regexp.MustCompile(`✖ (.+?)\s*(?:\([\d.]+m?s\))?$`),
	}
	ciBlockID = regexp.MustCompile(`\bB\d+[A-Za-z]?\b`)
)

// ciFailure reads the failed logs, names jobs and tests, queues one heal item.
func ciFailure(o ciOptions, cwd string, limiter *ciLimiter, failed []ciRun, report *ciReport, finish func(string, string, int) int) int {
	jobs, tests := []string{}, []string{}
	seenJob, seenTest := map[string]bool{}, map[string]bool{}
	for _, r := range failed {
		noRunner := map[string]bool{}
		for _, job := range report.noRunnerJobs[r.DatabaseID] {
			noRunner[job.Name] = true
			name := r.Name + " / " + job.Name + " (no runner)"
			if !seenJob[name] {
				seenJob[name] = true
				jobs = append(jobs, name)
			}
		}
		log, err := limiter.gh("run", "view", fmt.Sprint(r.DatabaseID), "--log-failed")
		lines := strings.Split(log, "\n")
		if len(lines) > 200 {
			lines = lines[:200]
		}
		if err != nil {
			fmt.Fprintln(safeStderr, "ci watch: "+err.Error())
		}
		for _, line := range lines {
			fields := strings.SplitN(line, "\t", 3)
			if len(fields) == 3 && fields[0] != "" {
				job := r.Name + " / " + fields[0]
				if noRunner[fields[0]] {
					continue
				}
				if !seenJob[job] {
					seenJob[job] = true
					jobs = append(jobs, job)
				}
			}
			text := line
			if len(fields) == 3 {
				text = fields[2]
			}
			for _, pattern := range ciTestPatterns {
				if m := pattern.FindStringSubmatch(text); m != nil {
					name := strings.TrimSpace(m[1])
					if name != "" && !seenTest[name] {
						seenTest[name] = true
						tests = append(tests, name)
					}
				}
			}
		}
		// A run whose log names no job is still named by its workflow.
		if !seenJobFor(seenJob, r.Name) {
			seenJob[r.Name] = true
			jobs = append(jobs, r.Name)
		}
	}
	report.FailedJobs, report.FailedTests = jobs, tests
	report.Blocks = ciBlocks(cwd, o.sha)
	detail := "CI failed for " + o.sha + "; jobs: " + strings.Join(jobs, ", ")
	onlyNoRunner := len(failed) > 0
	for _, r := range failed {
		if !report.macProofEligible[r.DatabaseID] {
			onlyNoRunner = false
		}
	}
	if onlyNoRunner {
		detail += "; local macOS proof: " + ciMacProofHint(cwd, o.sha)
	}
	if len(tests) > 0 {
		detail += "; tests: " + strings.Join(tests, ", ")
	}
	argv := []string{"ci", "watch", "--sha", o.sha, "--cwd", cwd}
	if o.run != "" {
		argv = append(argv, "--run", o.run)
	}
	home, err := os.UserHomeDir()
	if err == nil {
		report.Heal, err = healQueue(home, o.run, strings.Join(report.Blocks, ","), healq.KindCI, argv, cwd, detail)
	}
	if err != nil {
		return finish("failure", detail+"; heal item not written: "+err.Error(), 1)
	}
	return finish("failure", detail+"\nheal: queued "+report.Heal, 1)
}

func seenJobFor(seen map[string]bool, run string) bool {
	for job := range seen {
		if job == run || strings.HasPrefix(job, run+" / ") {
			return true
		}
	}
	return false
}

// ciBlocks names the block ids in the subjects of sha and the commits it
// merged (sha^..sha); a root commit uses its own subject.
func ciBlocks(cwd, sha string) []string {
	out, err := gitx.Run(cwd, "log", "--format=%s", sha+"^.."+sha)
	if err != nil {
		out, _ = gitx.Run(cwd, "log", "-1", "--format=%s", sha)
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range ciBlockID.FindAllString(out, -1) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
