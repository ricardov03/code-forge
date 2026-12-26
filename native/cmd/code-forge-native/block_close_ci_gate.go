package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// CI proves committed bytes only. Check again after gh and immediately before
// publishing the close, since neither HEAD nor the worktree is locked by gh.
func closeCIIdentity(top, sha string) string {
	head, err := gitx.Run(top, "rev-parse", "--verify", "HEAD")
	if err != nil || strings.TrimSpace(head) != sha {
		return "HEAD moved or cannot be read; CI must prove the exact tip"
	}
	status, err := gitx.Run(top, "status", "--porcelain", "--untracked-files=all")
	if err != nil || strings.TrimSpace(status) != "" {
		return "CI requires a clean worktree for the exact tip"
	}
	return ""
}

// Reuse land's read path and B1345 proof decision. Close additionally requires
// literal success for every job outside that proof coverage, and never reruns.
// The signed receipt is published with the other close rows, never by previews.
func closeCITestGate(home, top, run, id string, cfg map[string]any, out io.Writer) (ledger.Object, string) {
	provider, bad := landCIRequired(cfg)
	if bad != "" || provider == "" {
		return nil, bad
	}
	head, err := gitx.Run(top, "rev-parse", "--verify", "HEAD")
	sha := strings.TrimSpace(head)
	if err != nil || sha == "" {
		return nil, "cannot read HEAD for CI"
	}
	if why := closeCIIdentity(top, sha); why != "" {
		return nil, why
	}
	runs, _, _, why := landCIPoll(blockMap(cfg["land"]), top, sha)
	if why != "" {
		return nil, "cannot read GitHub CI: " + why
	}
	if len(runs) == 0 || len(runs) >= 100 {
		return nil, "missing CI runs or incomplete CI run list for exact tip " + sha
	}
	// A newer pending/red attempt must not be hidden by historical green runs.
	order, latest := []string{}, map[string]ciRun{}
	for _, r := range runs {
		if r.DatabaseID <= 0 || r.Name == "" {
			return nil, "CI run is missing its ID or workflow name"
		}
		key := r.Name + "\x00" + r.Event
		if _, ok := latest[key]; !ok {
			order = append(order, key)
		}
		if r.DatabaseID > latest[key].DatabaseID {
			latest[key] = r
		}
	}
	ids, sawMac, notes := []any{}, false, []string{}
	for _, key := range order {
		r := latest[key]
		if r.Status != "completed" {
			// B1418: macOS jobs that only wait for a machine need no wait with a valid local proof.
			open := []ciRun{}
			for _, x := range runs {
				if x.Name+"\x00"+x.Event == key && !(x.Status == "completed" && ciGreen(x.Conclusion)) {
					open = append(open, x)
				}
			}
			gh := func(args ...string) (string, error) { return landCIGh(top, args...) }
			if note, _ := ciMacProofWaiting(top, sha, gh, open); note != "" {
				ids, sawMac, notes = append(ids, r.DatabaseID), true, append(notes, note)
				continue
			}
			return nil, fmt.Sprintf("CI run %d (%s) is %s/%s; completed success required", r.DatabaseID, r.Name, r.Status, r.Conclusion)
		}
		out, err := landCIGh(top, "run", "view", fmt.Sprint(r.DatabaseID), "--json", "headSha,event,headBranch,status,conclusion,jobs,attempt")
		if err != nil {
			return nil, fmt.Sprintf("cannot read CI jobs for run %d: %s", r.DatabaseID, err)
		}
		var view releaseGhRun
		if json.Unmarshal([]byte(out), &view) != nil {
			return nil, fmt.Sprintf("CI run %d has unreadable job JSON", r.DatabaseID)
		}
		if view.HeadSha != sha || view.Status != "completed" || view.Conclusion != r.Conclusion || len(view.Jobs) == 0 {
			return nil, fmt.Sprintf("CI run %d must match the completed run for exact tip %s with jobs present", r.DatabaseID, sha)
		}
		var approved map[int64]bool
		if r.Conclusion != "success" {
			// Inspect the same SHA-checked snapshot whose jobs close validates.
			gh := func(args ...string) (string, error) {
				if len(args) == 5 && args[0] == "run" && args[1] == "view" && args[2] == fmt.Sprint(r.DatabaseID) && args[3] == "--json" {
					return out, nil
				}
				return landCIGh(top, args...)
			}
			check, err := ciNoRunnerInspect(gh, r)
			if err != nil {
				return nil, fmt.Sprintf("cannot inspect CI run %d for local macOS proof: %s", r.DatabaseID, err)
			}
			_, coveredJobs, approvedJobs := ciMacProofCoverage(top, sha, check, gh, r)
			if coveredJobs == 0 {
				return nil, fmt.Sprintf("CI run %d is %s; not covered by valid local macOS proof: %s", r.DatabaseID, r.Conclusion, ciMacProofHint(top, sha))
			}
			approved = approvedJobs
		}
		// B1407: ci.yml skips its reuse job on a ci-* push by design; one such job may pass.
		// B1416: a red run that the local macOS proof covered counts as green here.
		reuseSkipped, skipRun := false, view
		if approved != nil {
			skipRun.Conclusion = "success"
		}
		for _, job := range view.Jobs {
			if !reuseSkipped && releaseDesignedReuseSkip(skipRun, job, sha) {
				reuseSkipped = true
				continue
			}
			if job.Name == "" || job.Status != "completed" || job.Conclusion != "success" && !approved[job.ID] {
				return nil, fmt.Sprintf("CI run %d job %q is %s/%s; every job outside local macOS proof coverage must complete successfully", r.DatabaseID, job.Name, job.Status, job.Conclusion)
			}
			if ciMacProofJob.MatchString(job.Name) {
				sawMac = true
			}
		}
		ids = append(ids, r.DatabaseID)
	}
	if !sawMac {
		return nil, "missing macOS CI jobs for exact tip " + sha
	}

	if why := closeCIIdentity(top, sha); why != "" {
		return nil, why
	}
	row, err := state.SignRow(home, run, ledger.Object{
		{Key: "event", Value: "gate.done"}, {Key: "block", Value: id},
		{Key: "source", Value: "ci"}, {Key: "sha", Value: sha},
		{Key: "ci_run_id", Value: ids[0]}, {Key: "ci_run_ids", Value: ids},
		{Key: "all_ok", Value: true},
		{Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}}}},
	})
	if err != nil {
		return nil, "cannot sign CI gate receipt: " + err.Error()
	}
	for _, note := range notes {
		fmt.Fprintln(out, note)
	}
	return row, ""
}
