package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/releasecheck"
)

// B799: `code-forge release check` answers "is this project ready to release?" in one command:
// clean tree, HEAD pushed, GitHub CI green for the HEAD sha (or covered by the local macOS proof), CHANGELOG [Unreleased] shape and a
// clean `npm ls` (own platform packages at the previous version ignored; npm prune named when
// only extraneous packages fail). It suggests the bump and prints the release steps in order.
// Exit 0 ready, 1 not ready, 2 usage. It only reads; it never releases.

func init() { routes["release"] = runRelease }

const releaseUsage = "usage: code-forge release check [--cwd <dir>] [--json]"

// releaseRunner is the command seam (tests use fake gh/npm on PATH through the default runner).
var releaseRunner releasecheck.Runner = releasecheck.DefaultRunner

func runRelease(args []string) int { return releaseMain(args, safeStdout, safeStderr) }

func releaseMain(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, releaseUsage)
		return 0
	}
	if len(args) == 0 || args[0] != "check" {
		fmt.Fprintln(stderr, releaseUsage)
		return 2
	}
	if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Fprintln(stdout, releaseUsage)
		return 0
	}
	cwd, asJSON := "", false
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--json" && !asJSON:
			asJSON = true
		case a == "--cwd" && cwd == "" && i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "-"):
			cwd = args[i+1]
			i++
		case strings.HasPrefix(a, "--cwd=") && cwd == "" && len(a) > len("--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
		default:
			fmt.Fprintln(stderr, "release check: unknown or repeated option "+a)
			fmt.Fprintln(stderr, releaseUsage)
			return 2
		}
	}
	root, err := releaseRoot(cwd)
	if err != nil {
		fmt.Fprintln(stderr, "release check: "+err.Error())
		return 2
	}
	report := releaseCheck(root)
	if asJSON {
		fmt.Fprint(stdout, report.JSON())
	} else {
		fmt.Fprint(stdout, report.Text())
	}
	if report.Ready {
		return 0
	}
	return 1
}

// releaseRoot is the git top level of dir (or of the current folder), else dir itself.
func releaseRoot(dir string) (string, error) {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = wd
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder", abs)
	}
	top := releaseRunner(abs, 0, "git", "rev-parse", "--show-toplevel")
	if t := strings.TrimSpace(top.Stdout); top.Code == 0 && t != "" {
		return t, nil
	}
	return abs, nil
}

// autopilotReleaseReport is the release check the autopilot prints as its final report when the
// grant stops (B799): the run's workspace, or the current folder. It never changes the exit code.
func autopilotReleaseReport(workspace string) string {
	root, err := releaseRoot(workspace)
	if err != nil {
		return "release check: skipped (" + err.Error() + ")\n"
	}
	return releaseCheck(root).Text()
}

// autopilotStopReleaseCheck is the release check `autopilot stop` prints (B799) when the run's
// workspace is a project a release applies to: the top of a git work tree with a CHANGELOG.md or
// a package.json. Any other workspace prints nothing.
func autopilotStopReleaseCheck(workspace string) string {
	if !releaseApplies(workspace) {
		return ""
	}
	return autopilotReleaseReport(workspace)
}

// releaseApplies: the workspace is the top of a git work tree with a
// CHANGELOG.md or a package.json, a project a release applies to.
func releaseApplies(workspace string) bool {
	if workspace == "" || !filepath.IsAbs(workspace) {
		return false
	}
	_, clErr := os.Stat(filepath.Join(workspace, "CHANGELOG.md"))
	_, pkgErr := os.Stat(filepath.Join(workspace, "package.json"))
	if clErr != nil && pkgErr != nil {
		return false
	}
	top := releaseRunner(workspace, 0, "git", "rev-parse", "--show-toplevel")
	return top.Code == 0 && releaseSameDir(strings.TrimSpace(top.Stdout), workspace)
}

// releaseSizeLine is the release size of the run's workspace (B951): the
// RELEASE NOW or near line, or "" when it does not apply.
func releaseSizeLine(workspace any) string {
	ws, _ := workspace.(string)
	if !releaseApplies(ws) {
		return ""
	}
	return releasecheck.SizeOf(ws, releaseRunner).Line()
}

func releaseSameDir(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// releaseCheck is releasecheck.Run plus the local macOS proof (B1416) and then the B1382 reuse
// guard, which must not count the jobs the proof covers as skipped.
func releaseCheck(root string) releasecheck.Report {
	r, approved := releaseMacProof(releasecheck.Run(root, releaseRunner), root, releaseRunner)
	return releaseReuseGuard(r, root, releaseRunner, approved)
}

// releaseMacProof passes a failed ci check when land's decision (B1345) covers every red run of
// HEAD with the signed local macOS proof. A run that still goes counts only when its macOS jobs
// just wait for a machine (B1418). It returns the covered jobs.
func releaseMacProof(r releasecheck.Report, root string, run releasecheck.Runner) (releasecheck.Report, map[int64]bool) {
	idx := slices.IndexFunc(r.Checks, func(c releasecheck.Check) bool { return c.Name == "ci" && c.Status == releasecheck.Fail })
	if idx < 0 || r.Head == "" {
		return r, nil
	}
	gh := func(args ...string) (string, error) {
		x := run(root, 60*time.Second, append([]string{"gh"}, args...)...)
		if x.Code != 0 {
			return "", fmt.Errorf("gh failed (exit %d)", x.Code)
		}
		return x.Stdout, nil
	}
	out, err := gh("run", "list", "--commit", r.Head, "--limit", "50", "--json", "databaseId,headSha,status,conclusion")
	var runs []releaseGhRun
	if err != nil || json.Unmarshal([]byte(out), &runs) != nil {
		return r, nil
	}
	var open []ciRun
	going := false
	for _, x := range runs {
		if x.HeadSha == r.Head && !(x.Status == "completed" && ciGreen(x.Conclusion)) {
			open = append(open, ciRun{DatabaseID: x.ID, Status: x.Status, Conclusion: x.Conclusion})
			going = going || x.Status != "completed"
		}
	}
	line, approved := "", map[int64]bool(nil)
	if going {
		line, approved = ciMacProofWaiting(root, r.Head, gh, open)
	} else if _, jobs, ids := ciMacProofRuns(root, r.Head, gh, open); jobs > 0 {
		line, approved = ciMacProofLine(root, r.Head, jobs), ids
	}
	if line == "" {
		return r, nil
	}
	r.Checks[idx] = releasecheck.Check{Name: "ci", Status: releasecheck.OK, Detail: line}
	r.Failed = slices.DeleteFunc(r.Failed, func(name string) bool { return name == "ci" })
	r.Ready = len(r.Failed) == 0
	return r, approved
}

// B1382: a push to main may skip every suite job because its reuse job found a green full ci-*
// run of the same sha. GitHub then calls the main run green, so the ci check passes on run
// conclusions alone. The guard counts such a main run only through a verified reuse: the reuse
// job succeeded, its ci-reuse notice names the reused run, and that run is for the exact HEAD sha,
// completed with success, and every job but its own skipped reuse job succeeded. Otherwise the ci
// check fails and the report is not ready.

type releaseGhJob struct {
	ID         int64  `json:"databaseId"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

type releaseGhRun struct {
	ID         int64          `json:"databaseId"`
	HeadSha    string         `json:"headSha"`
	Event      string         `json:"event"`
	HeadBranch string         `json:"headBranch"`
	Status     string         `json:"status"`
	Conclusion string         `json:"conclusion"`
	Jobs       []releaseGhJob `json:"jobs"`
}

// releaseDesignedReuseSkip says if job is the reuse job that ci.yml skips by design: it runs only
// on a push to main, so a green push run on a ci-* branch for sha reports it completed/skipped.
// release check and block close (B1407) share this rule. A missing field means false.
func releaseDesignedReuseSkip(run releaseGhRun, job releaseGhJob, sha string) bool {
	return job.Name == "reuse" && job.Status == "completed" && job.Conclusion == "skipped" &&
		run.Event == "push" && strings.HasPrefix(run.HeadBranch, "ci-") && run.HeadSha == sha &&
		run.Status == "completed" && run.Conclusion == "success"
}

var releaseReusedRun = regexp.MustCompile(`\breused run ([0-9]+)\b`)

func releaseReuseGuard(r releasecheck.Report, root string, run releasecheck.Runner, approved map[int64]bool) releasecheck.Report {
	idx := -1
	for i, c := range r.Checks {
		if c.Name == "ci" && c.Status == releasecheck.OK {
			idx = i
		}
	}
	if idx < 0 || r.Head == "" {
		return r
	}
	gh := func(v any, args ...string) error {
		x := run(root, 60*time.Second, append([]string{"gh"}, args...)...)
		if x.Code != 0 {
			text := strings.TrimSpace(x.Stderr + " " + x.Err)
			if i := strings.IndexByte(text, '\n'); i >= 0 {
				text = text[:i]
			}
			return fmt.Errorf("gh %s %s failed (exit %d): %s", args[0], args[1], x.Code, text)
		}
		if err := json.Unmarshal([]byte(x.Stdout), v); err != nil {
			return fmt.Errorf("gh %s %s printed no JSON", args[0], args[1])
		}
		return nil
	}
	notes, problem := releaseReuseVerify(gh, r.Head, approved)
	if problem == "" {
		if len(notes) > 0 {
			r.Checks[idx].Detail += "; " + strings.Join(notes, "; ")
		}
		return r
	}
	r.Checks[idx] = releasecheck.Check{Name: "ci", Status: releasecheck.Fail, Detail: problem,
		Fix: "run the full suite on main (gh workflow run ci.yml --ref main), then check again (code-forge ci watch --sha " + r.Head + ")"}
	r.Failed = append(r.Failed, "ci")
	r.Ready = false
	return r
}

// releaseReuseVerify checks every completed main push run of head that skipped suite jobs; a job
// approved by the local macOS proof is not a skipped one (B1416). It returns one note per verified
// reuse, or the first problem.
func releaseReuseVerify(gh func(any, ...string) error, head string, approved map[int64]bool) ([]string, string) {
	short := func(sha string) string { return sha[:min(12, len(sha))] }
	var runs []releaseGhRun
	if err := gh(&runs, "run", "list", "--commit", head, "--limit", "50", "--json", "databaseId,headSha,event,headBranch,status,conclusion"); err != nil {
		return nil, "could not check HEAD " + short(head) + " for a reused CI run: " + err.Error()
	}
	var notes []string
	for _, m := range runs {
		if m.HeadSha != head || m.Event != "push" || m.HeadBranch != "main" || m.Status != "completed" {
			continue
		}
		id := strconv.FormatInt(m.ID, 10)
		var view releaseGhRun
		if err := gh(&view, "run", "view", id, "--json", "jobs"); err != nil {
			return nil, "could not read the jobs of main run " + id + ": " + err.Error()
		}
		var skipped []string
		var reuse *releaseGhJob
		for i, j := range view.Jobs {
			if j.Name == "reuse" {
				reuse = &view.Jobs[i]
			} else if j.Conclusion != "success" && !approved[j.ID] {
				skipped = append(skipped, j.Name)
			}
		}
		if len(skipped) == 0 {
			continue
		}
		what := fmt.Sprintf("main run %s did not run %d suite job(s) (%s)", id, len(skipped), strings.Join(skipped, ", "))
		if reuse == nil || reuse.Conclusion != "success" {
			return nil, what + " and has no successful reuse job"
		}
		var annotations []struct {
			Title   string `json:"title"`
			Message string `json:"message"`
		}
		if err := gh(&annotations, "api", "repos/{owner}/{repo}/check-runs/"+strconv.FormatInt(reuse.ID, 10)+"/annotations"); err != nil {
			return nil, what + "; its reuse notice could not be read: " + err.Error()
		}
		rid := ""
		for _, a := range annotations {
			if m := releaseReusedRun.FindStringSubmatch(a.Message); a.Title == "ci-reuse" && m != nil {
				rid = m[1]
			}
		}
		if rid == "" {
			return nil, what + " and its reuse job names no reused run"
		}
		var reused releaseGhRun
		if err := gh(&reused, "run", "view", rid, "--json", "databaseId,headSha,event,headBranch,status,conclusion,jobs"); err != nil {
			return nil, what + "; reused run " + rid + " could not be read: " + err.Error()
		}
		switch {
		case reused.Event != "push" || !strings.HasPrefix(reused.HeadBranch, "ci-"):
			return nil, what + "; reused run " + rid + " is a " + releaseOr(reused.Event, "unknown") + " run on " + releaseOr(reused.HeadBranch, "no branch") + ", not a push to a ci-* branch"
		case reused.HeadSha != head:
			return nil, what + "; reused run " + rid + " is for " + short(reused.HeadSha) + ", not HEAD " + short(head)
		case reused.Status != "completed" || reused.Conclusion != "success":
			return nil, what + "; reused run " + rid + " is " + reused.Status + "/" + reused.Conclusion + ", not completed/success"
		case len(reused.Jobs) == 0:
			return nil, what + "; reused run " + rid + " has no jobs"
		}
		for _, j := range reused.Jobs {
			if j.Name == "reuse" {
				if !releaseDesignedReuseSkip(reused, j, head) {
					return nil, what + "; reused run " + rid + " ran its reuse job (" + releaseOr(j.Conclusion, j.Status, "no conclusion") + "), so it reused another run"
				}
				continue
			}
			if j.Conclusion != "success" {
				return nil, what + "; reused run " + rid + " job " + j.Name + " " + releaseOr(j.Conclusion, j.Status, "has no conclusion")
			}
		}
		notes = append(notes, "main run "+id+" reused run "+rid+" (same sha, every job green)")
	}
	return notes, ""
}

func releaseOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
