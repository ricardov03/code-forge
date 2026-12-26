package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// B765: opt-in land gate. With `land.require_ci: github` in the run-start
// config, `block land --merge` (and a batch land) merges a block only when
// GitHub CI is green for the block branch's own tip sha, read with the gh CLI
// on PATH (`gh run list --commit <sha>`). No run, a run still going, or a red
// run refuses the land before anything is merged or written.
//
// Known-red allowance (as plans/tools/forge/p4/block-ci.sh B769): a red run
// passes only when every top-level failing test name in its failed log
// matches a line of the known-red list (land.ci_red_list) of a block named in
// CODE_FORGE_CI_RED_BLOCKS. The landing block is always dropped from that
// list: a block never covers its own red.

// landCIRedBlocksEnv names the blocks whose known-red lines may cover a red run.
const landCIRedBlocksEnv = "CODE_FORGE_CI_RED_BLOCKS"

var (
	landCIStamp    = regexp.MustCompile(`^[0-9]{4}-[0-9-]+T[0-9:.]+Z ?`)
	landCIFailures = []*regexp.Regexp{
		regexp.MustCompile(`^--- FAIL: (\S+)`),
		regexp.MustCompile(`^✖ (.*\S) \([0-9.]+m?s\)$`),
		regexp.MustCompile(`^not ok [0-9]+ - (.*)$`),
		regexp.MustCompile(`^panic: (test timed out) after `),
	}
)

// landCIRequired reads land.require_ci: "" when the gate is off.
func landCIRequired(cfg map[string]any) (string, string) {
	switch value := blockMap(cfg["land"])["require_ci"]; value {
	case nil, "", "off", false:
		return "", ""
	case "github":
		return "github", ""
	default:
		return "", fmt.Sprintf("land.require_ci must be off or github, got %v", value)
	}
}

// landCIFailedTests names the top-level failing tests of a `gh run view
// --log-failed` text: Go `--- FAIL: TestX`, node:test `✖ name (12ms)` and
// `not ok N - name`, and a Go test binary timeout. Indented subtests are dropped.
func landCIFailedTests(log string) []string {
	seen, names := map[string]bool{}, []string{}
	for _, line := range strings.Split(log, "\n") {
		line = strings.TrimRight(line, "\r")
		if i := strings.LastIndex(line, "\t"); i >= 0 {
			line = line[i+1:]
		}
		line = landCIStamp.ReplaceAllString(line, "")
		for _, pattern := range landCIFailures {
			if m := pattern.FindStringSubmatch(line); m != nil && !seen[m[1]] {
				seen[m[1]] = true
				names = append(names, m[1])
				break
			}
		}
	}
	sort.Strings(names)
	return names
}

type landCIRedLine struct {
	block string
	re    *regexp.Regexp
}

// landCIRedList reads the known-red list: one "Bnnn <regexp>" per line (Go
// regexp syntax, matched against the failing test name); blank lines and
// lines starting with # are skipped.
func landCIRedList(path string) ([]landCIRedLine, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := []landCIRedLine{}
	for n, raw := range strings.Split(string(data), "\n") {
		text := strings.TrimSpace(raw)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		block, expr, _ := strings.Cut(text, " ")
		expr = strings.TrimSpace(expr)
		if expr == "" {
			return nil, fmt.Errorf("%s line %d: want \"<block> <regexp>\"", path, n+1)
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %v", path, n+1, err)
		}
		lines = append(lines, landCIRedLine{block: block, re: re})
	}
	return lines, nil
}

// landCIPoll reads the CI runs of sha once: the runs, the workflows still
// running and the red ones. err is "" when gh answered.
func landCIPoll(land map[string]any, main, sha string) (runs []ciRun, running []string, red []ciRun, err string) {
	args := []string{"run", "list", "--commit", sha}
	if workflow, _ := land["ci_workflow"].(string); workflow != "" {
		args = append(args, "--workflow", workflow)
	}
	args = append(args, "--limit", "100", "--json", "databaseId,status,conclusion,name,event")
	out, gherr := landCIGh(main, args...)
	if gherr != nil {
		return nil, nil, nil, strings.SplitN(gherr.Error(), "\n", 2)[0]
	}
	runs = []ciRun{}
	if json.Unmarshal([]byte(out), &runs) != nil {
		return nil, nil, nil, "gh run list: unreadable JSON"
	}
	// One workflow run kind is green when any of its completed runs (a rerun
	// too) concluded green; the land needs every workflow green for every
	// event that ran it (B956: a red push run is not covered by a green
	// pull_request run of the same sha, B948).
	order, byName := []string{}, map[string][]ciRun{}
	for _, r := range runs {
		key := r.Name
		if r.Event != "" {
			key += " (" + r.Event + ")"
		}
		if _, ok := byName[key]; !ok {
			order = append(order, key)
		}
		r.Name = key
		byName[key] = append(byName[key], r)
	}
	running, red = []string{}, []ciRun{}
	for _, name := range order {
		green, going := false, false
		var failed *ciRun
		for i, r := range byName[name] {
			if r.Status != "completed" {
				going = true
			} else if ciGreen(r.Conclusion) {
				green = true
			} else if failed == nil || r.DatabaseID > failed.DatabaseID {
				failed = &byName[name][i]
			}
		}
		switch {
		case green:
		case going:
			running = append(running, name)
		case failed != nil:
			red = append(red, *failed)
		}
	}
	return runs, running, red, ""
}

// landCIFailedJobs names the jobs of red runs that did not pass (B796).
func landCIFailedJobs(main string, red []ciRun) string {
	names := []string{}
	for _, r := range red {
		out, err := landCIGh(main, "run", "view", fmt.Sprint(r.DatabaseID), "--json", "jobs")
		if err != nil {
			continue
		}
		var view struct {
			Jobs []struct {
				Name       string `json:"name"`
				Conclusion string `json:"conclusion"`
			} `json:"jobs"`
		}
		if json.Unmarshal([]byte(out), &view) != nil {
			continue
		}
		for _, job := range view.Jobs {
			if job.Conclusion != "" && !ciGreen(job.Conclusion) {
				names = append(names, job.Name)
			}
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "; failed jobs: " + strings.Join(names, ", ")
}

// landCIGate checks the CI of one block tip. It returns the lines to print
// when the land may go on, or a refusal ("" = pass) and its next command.
// B796: a tip with no CI run is pushed to a CI branch with a draft PR, and
// pending CI is waited for up to land.ci_wait (progress lines go to out);
// resume is the land command that picks a timed-out wait up again.
func landCIGate(cfg map[string]any, main, id, sha, base, resume string, out io.Writer) (notes []string, refusal, next string) {
	provider, bad := landCIRequired(cfg)
	if bad != "" {
		return nil, bad, ""
	}
	if provider == "" {
		return nil, "", ""
	}
	settings, bad := landCIConfig(cfg)
	if bad != "" {
		return nil, bad, ""
	}
	short := landCIShort(sha)
	next = closeCommand([]string{"code-forge", "ci", "watch", "--sha", sha, "--cwd", main})
	if resume == "" {
		resume = next
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, "land.require_ci: github reads CI runs with the gh CLI, and gh is not on PATH; install gh and run gh auth login (B765)", "gh auth status"
	}
	land := blockMap(cfg["land"])
	if base == "" {
		base = "main"
	}
	// B962: the base branch's newest push run first (land.require_main_ci).
	mainNotes, mainRefusal, mainNext := landCIMainGate(land, main, base)
	if mainRefusal != "" {
		return nil, mainRefusal, mainNext
	}
	defer func() {
		if refusal == "" {
			notes = append(mainNotes, notes...)
		}
	}()
	started := landCINow()
	deadline, line, interval, pushed := started.Add(settings.wait), started, landCIPollStart, false
	var runs []ciRun
	var running []string
	var red []ciRun
	docsChecked := false
	rerunAttempt := map[int64]int{}
	macProofOnly := false
	defer func() {
		if refusal != "" && macProofOnly {
			refusal += "; local macOS proof: " + ciMacProofHint(main, sha)
		}
	}()
	for {
		macProofOnly = false
		var gherr string
		runs, running, red, gherr = landCIPoll(land, main, sha)
		// B1190: a docs-only tip on a green ancestor lands with no CI wait.
		if gherr == "" && !docsChecked && len(red) == 0 && (len(runs) == 0 || len(running) > 0) {
			docsChecked = true
			if note, ok := landCIDocsOnly(land, main, sha, "tip"); ok {
				return []string{note}, "", ""
			}
		}
		// B1418: macOS jobs that only wait for a machine need no wait with a valid local proof.
		// A workflow that ended red waits for the decision below. notGreen still holds an older red run
		// of a workflow that goes again, and the proof must cover that run too.
		if gherr == "" && len(running) > 0 && len(red) == 0 {
			notGreen := ciNotGreenRuns(runs, func(r ciRun) string { return r.Name + " (" + r.Event + ")" })
			gh := func(args ...string) (string, error) { return landCIGh(main, args...) }
			if note, _ := ciMacProofWaiting(main, sha, gh, notGreen); note != "" {
				return []string{note}, "", ""
			}
		}
		waiting := ""
		rerunPending := false
		if gherr == "" {
			checks := map[int64]ciNoRunnerCheck{}
			remaining := []ciRun{}
			terminal := false
			eligibleReds := 0
			proofJobs := 0
			for _, r := range red {
				check, err := ciNoRunnerInspect(func(args ...string) (string, error) { return landCIGh(main, args...) }, r)
				if err == nil && check.Status != "" {
					if check.Status != "completed" {
						rerunPending = true
						continue
					}
					if ciGreen(check.Conclusion) {
						continue
					}
				}
				if err != nil && rerunAttempt[r.DatabaseID] > 0 {
					rerunPending = true
					continue
				}
				if err == nil && check.Attempt > 0 && rerunAttempt[r.DatabaseID] == check.Attempt {
					rerunPending = true
					continue
				}
				eligible, coveredJobs := false, 0
				if err == nil {
					eligible, coveredJobs, _ = ciMacProofCoverage(main, sha, check, func(args ...string) (string, error) { return landCIGh(main, args...) }, r)
				}
				if eligible {
					eligibleReds++
				}
				if coveredJobs > 0 {
					proofJobs += coveredJobs
					continue
				}
				checks[r.DatabaseID] = check
				remaining = append(remaining, r)
				if err != nil || !check.Retry {
					terminal = true
				}
			}
			macProofOnly = len(red) > 0 && eligibleReds == len(red)
			if proofJobs > 0 && len(remaining) == 0 && len(running) == 0 && !rerunPending {
				return []string{ciMacProofLine(main, sha, proofJobs)}, "", ""
			}
			red = remaining
			// Read every red workflow before making any change to GitHub.
			if !terminal {
				for _, r := range red {
					check := checks[r.DatabaseID]
					// A rerun changes GitHub; an ambiguous error must not resend it.
					if _, err := ciGh(main, ciNoRunnerRerunArgs(r.DatabaseID, check.Jobs)...); err != nil {
						return nil, fmt.Sprintf("tip %s CI is red (%s: no runner); cannot start jobs again: %s", short, r.Name, err), next
					}
					for _, job := range check.Jobs {
						fmt.Fprintln(out, ciNoRunnerLine("ci", r.DatabaseID, job, check.Attempt))
					}
					rerunAttempt[r.DatabaseID] = check.Attempt
					rerunPending = true
				}
				red = nil
			} else {
				for i, r := range red {
					for _, job := range checks[r.DatabaseID].Jobs {
						red[i].Name += " / " + job.Name + " (no runner)"
					}
				}
			}
		}
		switch {
		case gherr != "":
			return nil, "cannot read CI runs for tip " + short + ": " + gherr, next
		case len(runs) == 0 && !pushed:
			pushed = true
			if refusal := landCIEnsureBranch(main, id, sha, base, settings, out); refusal != "" {
				return nil, refusal, next
			}
			waiting = "no CI run yet"
		case len(runs) == 0:
			waiting = "no CI run yet"
		case len(red) == 0 && rerunPending:
			waiting = "waiting for no runner rerun"
		case len(red) == 0 && len(running) > 0:
			waiting = "running: " + strings.Join(running, ", ")
		}
		if waiting == "" {
			break
		}
		if settings.wait == 0 {
			if rerunPending {
				return nil, "tip " + short + " waiting for no runner rerun; wait for green CI (land.require_ci: github)", next
			}
			if len(runs) == 0 {
				return nil, "tip " + short + " has no CI run yet; wait for green CI (land.require_ci: github)", next
			}
			return nil, fmt.Sprintf("tip %s has no green CI run yet (running: %s); wait for green CI (land.require_ci: github)", short, strings.Join(running, ", ")), next
		}
		now := landCINow()
		if !now.Before(deadline) {
			return nil, fmt.Sprintf("tip %s CI not green after %s (%s); nothing was merged, land again to keep waiting (land.ci_wait)", short, settings.wait, waiting), resume
		}
		if now.Sub(line) >= time.Minute {
			fmt.Fprintf(out, "ci: waiting for tip %s (%s), %s of %s\n", short, waiting, now.Sub(started).Truncate(time.Second), settings.wait)
			line = now
		}
		pause := interval
		if left := deadline.Sub(now); left < pause {
			pause = left
		}
		landCISleep(pause)
		if interval *= 2; interval > landCIPollMax {
			interval = landCIPollMax
		}
	}
	if len(red) == 0 && len(running) == 0 {
		return []string{fmt.Sprintf("ci: tip %s green (%d runs)", short, len(runs))}, "", ""
	}
	if len(red) == 0 {
		return nil, fmt.Sprintf("tip %s has no green CI run yet (running: %s); wait for green CI (land.require_ci: github)", short, strings.Join(running, ", ")), next
	}
	redText := []string{}
	for _, r := range red {
		redText = append(redText, fmt.Sprintf("%s: %s, run %d", r.Name, r.Conclusion, r.DatabaseID))
	}
	what := fmt.Sprintf("tip %s CI is red (%s)", short, strings.Join(redText, "; "))
	// B796: a red refusal names the failed jobs and points at the failed log.
	next = closeCommand([]string{"gh", "run", "view", fmt.Sprint(red[0].DatabaseID), "--log-failed"})
	failedJobs := landCIFailedJobs(main, red)
	if len(running) > 0 {
		what += fmt.Sprintf(" and still running (%s)", strings.Join(running, ", "))
		return nil, what + failedJobs + "; fix it and wait for green CI (land.require_ci: github)", next
	}
	named, allowed := false, []string{}
	for _, b := range strings.FieldsFunc(os.Getenv(landCIRedBlocksEnv), func(r rune) bool { return r == ',' || r == ' ' }) {
		named = true
		if !strings.EqualFold(b, id) && !strings.EqualFold(b, "B"+id) {
			allowed = append(allowed, b)
		}
	}
	if len(allowed) == 0 {
		if named {
			return nil, what + failedJobs + "; a block never covers its own red (" + id + " dropped from " + landCIRedBlocksEnv + ")", next
		}
		return nil, what + failedJobs + "; fix it, or name the fix blocks of known reds in " + landCIRedBlocksEnv + " with lines in land.ci_red_list", next
	}
	listPath, _ := land["ci_red_list"].(string)
	if listPath == "" {
		return nil, what + "; " + landCIRedBlocksEnv + " is set but land.ci_red_list names no known-red list", next
	}
	if !filepath.IsAbs(listPath) {
		listPath = filepath.Join(main, listPath)
	}
	list, err := landCIRedList(listPath)
	if err != nil {
		return nil, what + "; cannot read the known-red list: " + err.Error(), next
	}
	report, uncovered := []string{}, false
	for _, r := range red {
		log, err := landCIGh(main, "run", "view", fmt.Sprint(r.DatabaseID), "--log-failed")
		if err != nil {
			return nil, what + fmt.Sprintf("; cannot read the failed log of run %d: %s", r.DatabaseID, strings.SplitN(err.Error(), "\n", 2)[0]), next
		}
		names := landCIFailedTests(log)
		if len(names) == 0 {
			return nil, what + fmt.Sprintf("; no failing test name in the failed log of run %d (a setup or build step red?); fix it first", r.DatabaseID), next
		}
		for _, name := range names {
			hit := ""
			for _, b := range allowed {
				for _, line := range list {
					if line.block == b && line.re.MatchString(name) {
						hit = b
						break
					}
				}
				if hit != "" {
					break
				}
			}
			if hit == "" {
				hit, uncovered = "NO BLOCK", true
			}
			report = append(report, "  "+name+" -> "+hit)
		}
	}
	if uncovered {
		return nil, what + "; failing tests:\n" + strings.Join(report, "\n") + "\na failing test has no block in " + landCIRedBlocksEnv + "=" + strings.Join(allowed, ",") + " (add \"<block> <regexp>\" to " + listPath + ")", next
	}
	notes = append([]string{"ci: " + what + "; failing tests:"}, report...)
	return append(notes, "ci: tip "+short+" red only on known reds ("+strings.Join(allowed, ",")+"), landing allowed"), "", ""
}
