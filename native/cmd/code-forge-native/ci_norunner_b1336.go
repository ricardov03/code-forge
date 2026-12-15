package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const ciNoRunnerMaxReruns = 2

type ciNoRunnerJob struct {
	DatabaseID                                       int64 `json:"databaseId"`
	Name, Status, Conclusion, StartedAt, CompletedAt string
	Steps                                            []json.RawMessage
}

type ciNoRunnerCheck struct {
	Jobs               []ciNoRunnerJob
	AllJobs            []ciNoRunnerJob
	Attempt            int
	Retry              bool
	Status, Conclusion string
}

type ciNoRunnerRerun struct {
	Run     int64 `json:"run"`
	Job     int64 `json:"job"`
	Attempt int   `json:"attempt"`
}

// Only an explicit annotation plus zero steps proves GitHub never started a
// job. Timestamp gaps or unreadable data must never hide an independent red.
func ciNoRunnerInspect(gh func(...string) (string, error), run ciRun) (ciNoRunnerCheck, error) {
	check := ciNoRunnerCheck{}
	if run.Status != "completed" || ciGreen(run.Conclusion) {
		return check, nil
	}
	out, err := gh("run", "view", fmt.Sprint(run.DatabaseID), "--json", "jobs,attempt,status,conclusion")
	if err != nil {
		return check, err
	}
	var view struct {
		Jobs               []ciNoRunnerJob
		Attempt            int
		Status, Conclusion string
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return check, err
	}
	check.AllJobs = view.Jobs
	check.Attempt = view.Attempt
	check.Status, check.Conclusion = view.Status, view.Conclusion
	// run list may still describe the previous attempt. The view is fresher.
	if view.Status != "" && (view.Status != "completed" || ciGreen(view.Conclusion)) {
		return check, nil
	}
	missing := map[int64]bool{}
	latest := time.Time{}
	valid := true
	for _, job := range view.Jobs {
		if ciGreen(job.Conclusion) || len(job.Steps) != 0 || job.Status != "completed" || job.DatabaseID <= 0 {
			continue
		}
		out, err := gh("api", fmt.Sprintf("repos/{owner}/{repo}/check-runs/%d/annotations", job.DatabaseID))
		if err != nil {
			return check, err
		}
		var annotations []struct{ Message string }
		if err := json.Unmarshal([]byte(out), &annotations); err != nil {
			return check, err
		}
		for _, annotation := range annotations {
			if strings.Contains(strings.ToLower(annotation.Message), "not acquired by runner") {
				check.Jobs = append(check.Jobs, job)
				missing[job.DatabaseID] = true
				ended, err := time.Parse(time.RFC3339, job.CompletedAt)
				if err != nil || ended.IsZero() {
					valid = false
				}
				if ended.After(latest) {
					latest = ended
				}
				break
			}
		}
	}
	for _, job := range view.Jobs {
		if ciGreen(job.Conclusion) || missing[job.DatabaseID] {
			continue
		}
		// --failed reruns every red job. Start order cannot prove that
		// another failure depends on the runnerless jobs.
		if len(check.Jobs) > 1 {
			valid = false
			continue
		}
		start, err := time.Parse(time.RFC3339, job.StartedAt)
		if job.Status != "completed" || err != nil || start.IsZero() || start.Before(latest) {
			valid = false
		}
	}
	check.Retry = valid && len(check.Jobs) > 0 && check.Attempt >= 1 && check.Attempt <= ciNoRunnerMaxReruns
	return check, nil
}

func ciNoRunnerLine(prefix string, run int64, job ciNoRunnerJob, attempt int) string {
	return fmt.Sprintf("%s: run %d job %q got no runner (not acquired by Runner); started it again (rerun %d of %d)", prefix, run, job.Name, attempt, ciNoRunnerMaxReruns)
}

// One request per run avoids conflicting reruns when several jobs lacked a
// runner. Inspect has checked every non-green job before --failed is allowed.
func ciNoRunnerRerunArgs(run int64, jobs []ciNoRunnerJob) []string {
	args := []string{"run", "rerun", fmt.Sprint(run)}
	if len(jobs) == 1 {
		return append(args, "--job", fmt.Sprint(jobs[0].DatabaseID))
	}
	return append(args, "--failed")
}
