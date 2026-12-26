package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"gopkg.in/yaml.v3"
)

// B1418: a CI run that still goes only because macOS jobs wait for a machine is covered by the
// signed local macOS proof before GitHub gives those jobs up. Land, block close, block open,
// release check and ci watch share this decision. It only reads: it never cancels or reruns a job.

// ciMacProofWaiting takes the decision for the runs of sha that are not green, at least one of
// which still goes. It returns the line to print and the jobs the proof covers, or "" to wait as
// before. The proof is checked first, so a caller without one asks gh nothing.
func ciMacProofWaiting(cwd, sha string, gh func(...string) (string, error), open []ciRun) (string, map[int64]bool) {
	if !ciMacProofValid(cwd, sha) {
		return "", nil
	}
	waiting, noRunner := 0, 0
	red := []ciRun{}
	for _, run := range open {
		if run.Status == "completed" {
			red = append(red, run)
			continue
		}
		w, n, ok := ciMacProofGoing(cwd, sha, gh, run)
		if !ok {
			return "", nil
		}
		waiting, noRunner = waiting+w, noRunner+n
	}
	if len(red) == len(open) {
		return "", nil
	}
	var approved map[int64]bool
	if len(red) > 0 {
		// An older red run of the same sha needs land's decision for ended runs (B1345).
		_, jobs, ids := ciMacProofRuns(cwd, sha, gh, red)
		if jobs == 0 {
			return "", nil
		}
		noRunner, approved = noRunner+jobs, ids
	}
	line := fmt.Sprintf("ci: %d macOS job(s) still wait for a machine", waiting)
	if noRunner > 0 {
		line += fmt.Sprintf(", %d got no runner", noRunner)
	}
	return line + fmt.Sprintf("; accepted local macOS proof %s for %s; test-times did not run yet (B1418)", ciMacProofPath(cwd, sha), landCIShort(sha)), approved
}

// ciNotGreenRuns are the runs of every group without a green run: those that still go and those
// that ended red.
func ciNotGreenRuns(runs []ciRun, group func(ciRun) string) []ciRun {
	green := map[string]bool{}
	for _, r := range runs {
		if r.Status == "completed" && ciGreen(r.Conclusion) {
			green[group(r)] = true
		}
	}
	open := []ciRun{}
	for _, r := range runs {
		if !green[group(r)] {
			open = append(open, r)
		}
	}
	return open
}

// ciMacProofGoing says if only macOS jobs without a machine hold up one run that still goes, and
// counts the jobs that wait and those GitHub gave up. A job's startedAt says nothing: GitHub sets
// it on jobs that still wait.
func ciMacProofGoing(cwd, sha string, gh func(...string) (string, error), run ciRun) (waiting, noRunner int, ok bool) {
	out, err := gh("run", "view", fmt.Sprint(run.DatabaseID), "--json", "headSha,event,headBranch,status,conclusion,workflowName,jobs")
	if err != nil {
		return 0, 0, false
	}
	var view struct {
		HeadSha, Event, HeadBranch, Status, Conclusion, WorkflowName string
		Jobs                                                         []ciNoRunnerJob
	}
	// Only the workflow file of a push is known to be the one at sha.
	if json.Unmarshal([]byte(out), &view) != nil || view.HeadSha != sha || view.Event != "push" ||
		view.Status != "queued" && view.Status != "in_progress" || view.Conclusion != "" {
		return 0, 0, false
	}
	missing, ok := ciWorkflowJobs(cwd, sha, view.WorkflowName)
	if !ok {
		return 0, 0, false
	}
	asEnded := releaseGhRun{HeadSha: view.HeadSha, Event: view.Event, HeadBranch: view.HeadBranch, Status: "completed", Conclusion: "success"}
	shards := map[string]bool{}
	for _, job := range view.Jobs {
		green := job.Status == "completed" && job.Conclusion == "success"
		m := ciMacProofJob.FindStringSubmatch(job.Name)
		if m == nil {
			// Every other job has ended well and is one the workflow file names. A listed
			// test-times is not: it means that the macOS jobs have ended.
			skip := releaseDesignedReuseSkip(asEnded, releaseGhJob{Name: job.Name, Status: job.Status, Conclusion: job.Conclusion}, sha)
			if missing[job.Name]--; !green && !skip {
				return 0, 0, false
			}
			continue
		}
		if shard := m[1] + m[2]; shards[shard] {
			return 0, 0, false
		} else {
			shards[shard] = true
		}
		switch {
		case green:
		case job.Status == "queued" && job.Conclusion == "" && len(job.Steps) == 0:
			waiting++
		case ciNoRunnerJobProven(gh, job):
			noRunner++
		default: // It runs now, or it ran and failed.
			return 0, 0, false
		}
	}
	for _, n := range missing { // Below 0: listed, but not in the file or listed twice.
		if n != 0 {
			return 0, 0, false
		}
	}
	return waiting, noRunner, len(shards) == 5 && waiting+noRunner > 0
}

// ciNoRunnerJobProven needs the same facts as ciNoRunnerInspect: an ended job without steps and
// GitHub's own note that no runner took it.
func ciNoRunnerJobProven(gh func(...string) (string, error), job ciNoRunnerJob) bool {
	if job.Status != "completed" || ciGreen(job.Conclusion) || len(job.Steps) != 0 || job.DatabaseID <= 0 {
		return false
	}
	out, err := gh("api", fmt.Sprintf("repos/{owner}/{repo}/check-runs/%d/annotations", job.DatabaseID))
	var notes []struct{ Message string }
	if err != nil || json.Unmarshal([]byte(out), &notes) != nil {
		return false
	}
	for _, note := range notes {
		if strings.Contains(strings.ToLower(note.Message), "not acquired by runner") {
			return true
		}
	}
	return false
}

var ciWorkflowExpr = regexp.MustCompile(`\$\{\{[^}]*\}\}`)
var ciWorkflowMatrixExpr = regexp.MustCompile(`\$\{\{\s*matrix\.([A-Za-z0-9_-]+)\s*\}\}`)

type ciWorkflow struct {
	Name string
	Jobs map[string]struct {
		Name     string
		Uses     string
		Needs    any
		Strategy struct{ Matrix any }
	}
}

// ciWorkflowJobs reads the workflow file of sha from git and returns how often each job name must
// be listed while the macOS jobs wait: every job but the macOS shards and test-times. GitHub lists
// a job only when the jobs it needs have ended, so a job list alone never shows that it is
// complete. Anything this reader does not understand is not ok.
func ciWorkflowJobs(cwd, sha, workflow string) (map[string]int, bool) {
	out, err := gitx.Run(cwd, "ls-tree", "--full-tree", "--name-only", sha, ".github/workflows/")
	if err != nil || workflow == "" {
		return nil, false
	}
	var file *ciWorkflow
	for _, path := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasSuffix(path, ".yml") && !strings.HasSuffix(path, ".yaml") {
			continue
		}
		text, err := gitx.Run(cwd, "show", sha+":"+path)
		var w ciWorkflow
		if err != nil || yaml.Unmarshal([]byte(text), &w) != nil {
			return nil, false
		}
		if w.Name == workflow {
			if file != nil {
				return nil, false
			}
			file = &w
		}
	}
	if file == nil {
		return nil, false
	}
	mac := ""
	for id, job := range file.Jobs {
		if ciMacProofJob.MatchString(ciWorkflowExpr.ReplaceAllString(job.Name, "1")) {
			if mac != "" {
				return nil, false
			}
			mac = id
		}
	}
	if mac == "" {
		return nil, false
	}
	after := map[string]bool{mac: true}
	for grew := true; grew; {
		grew = false
		for id, job := range file.Jobs {
			needs, ok := ciWorkflowNeeds(job.Needs)
			if !ok {
				return nil, false
			}
			for _, need := range needs {
				if after[need] && !after[id] {
					after[id], grew = true, true
				}
			}
		}
	}
	expected := map[string]int{}
	for id, job := range file.Jobs {
		if id == mac {
			continue
		}
		if after[id] {
			if id != "test-times" || job.Name != "" && job.Name != "test-times" {
				return nil, false
			}
			continue
		}
		names, ok := ciWorkflowNames(id, job.Name, job.Strategy.Matrix)
		if !ok || job.Uses != "" {
			return nil, false
		}
		for _, name := range names {
			if name == "test-times" || ciMacProofJob.MatchString(name) {
				return nil, false
			}
			expected[name]++
		}
	}
	return expected, true
}

func ciWorkflowNeeds(value any) ([]string, bool) {
	switch v := value.(type) {
	case nil:
		return nil, true
	case string:
		return []string{v}, true
	case []any:
		needs := []string{}
		for _, x := range v {
			id, ok := x.(string)
			if !ok {
				return nil, false
			}
			needs = append(needs, id)
		}
		return needs, true
	}
	return nil, false
}

// ciWorkflowNames expands a job name over a matrix of plain lists.
func ciWorkflowNames(id, name string, matrix any) ([]string, bool) {
	if matrix == nil {
		if name == "" {
			name = id
		}
		return []string{name}, !strings.Contains(name, "${{")
	}
	axes, ok := matrix.(map[string]any)
	if !ok || len(axes) == 0 || name == "" {
		return nil, false
	}
	names := []string{ciWorkflowMatrixExpr.ReplaceAllString(name, "$${{$1}}")}
	for axis, value := range axes {
		list, ok := value.([]any)
		if !ok || len(list) == 0 || axis == "include" || axis == "exclude" {
			return nil, false
		}
		next := []string{}
		for _, x := range list {
			switch x.(type) {
			case string, int:
			default:
				return nil, false
			}
			for _, n := range names {
				next = append(next, strings.ReplaceAll(n, "${{"+axis+"}}", fmt.Sprint(x)))
			}
		}
		names = next
	}
	for _, n := range names {
		if strings.Contains(n, "${{") {
			return nil, false
		}
	}
	return names, true
}
