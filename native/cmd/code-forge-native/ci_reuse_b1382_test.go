package main

// B1382: the reuse job's decision (scripts/ci-reuse.sh decide) on fixture GitHub API replies:
// main reuses only an earlier completed push run of the same workflow on a ci-* branch for the
// exact same sha, where every job succeeded and the macOS lane ran 5 shards.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

const b1382Sha = "1111111111111111111111111111111111111111"

type b1382Job struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// b1382FullJobs is every job of a full ci-* run: reuse skipped, the rest green, 5 macOS shards.
func b1382FullJobs(macShards int) []b1382Job {
	jobs := []b1382Job{{"reuse", "completed", "skipped"}, {"package", "completed", "success"},
		{"go lint (stable)", "completed", "success"}, {"build-native (stable)", "completed", "success"}}
	for _, g := range []string{"stable", "1.22.x"} {
		for s := 1; s <= 6; s++ {
			jobs = append(jobs, b1382Job{fmt.Sprintf("go native (%s, shard %d)", g, s), "completed", "success"})
		}
		jobs = append(jobs, b1382Job{"go other packages (" + g + ")", "completed", "success"})
	}
	for s := 1; s <= macShards; s++ {
		jobs = append(jobs, b1382Job{fmt.Sprintf("go native (macOS stable, shard %d)", s), "completed", "success"})
	}
	return append(jobs, b1382Job{"test-times", "completed", "success"})
}

func b1382Run(id int, sha, event, branch, conclusion string) map[string]any {
	return map[string]any{"id": id, "run_number": id, "head_sha": sha, "event": event, "head_branch": branch,
		"status": "completed", "conclusion": conclusion, "path": ".github/workflows/ci.yml"}
}

func b1382Decide(t *testing.T, runs []map[string]any, jobs map[int][]b1382Job, self string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("runs.json", map[string]any{"total_count": len(runs), "workflow_runs": runs})
	for id, list := range jobs {
		write(fmt.Sprintf("%d.json", id), map[string]any{"total_count": len(list), "jobs": list})
	}
	script, err := filepath.Abs("../../../scripts/ci-reuse.sh")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{script, "decide", b1382Sha, filepath.Join(dir, "runs.json"), dir}
	if self != "" {
		args = append(args, self)
	}
	out, err := testexec.Command(t, "sh", args...).CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok {
		t.Fatalf("decide exit %d: %s", exit.ExitCode(), out)
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestB1382CIReuseDecision(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is not on PATH")
	}
	other := "2222222222222222222222222222222222222222"
	with := func(change func([]b1382Job) []b1382Job) []b1382Job { return change(b1382FullJobs(5)) }
	set := func(name, conclusion string) func([]b1382Job) []b1382Job {
		return func(j []b1382Job) []b1382Job {
			for i := range j {
				if j[i].Name == name {
					j[i].Conclusion = conclusion
				}
			}
			return j
		}
	}
	for _, tc := range []struct {
		name string
		runs []map[string]any
		jobs map[int][]b1382Job
		self string
		want string
	}{
		{"found green full run", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=true\nrun=101\n"},
		{"newest qualifying run wins, own run ignored", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success"),
			b1382Run(105, b1382Sha, "push", "ci-lane2", "success"), b1382Run(109, b1382Sha, "push", "ci-x", "success")},
			map[int][]b1382Job{101: b1382FullJobs(5), 105: b1382FullJobs(5), 109: b1382FullJobs(5)}, "109", "skip=true\nrun=105\n"},
		{"one job failed", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: with(set("go native (stable, shard 3)", "failure"))}, "",
			"skip=false\nreason=run 101: job go native (stable, shard 3) failure\n"},
		{"one job cancelled", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: with(set("test-times", "cancelled"))}, "",
			"skip=false\nreason=run 101: job test-times cancelled\n"},
		{"one job skipped", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: with(set("go native (macOS stable, shard 4)", "skipped"))}, "",
			"skip=false\nreason=run 101: job go native (macOS stable, shard 4) skipped\n"},
		{"run is itself a reuse run", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: with(set("reuse", "success"))}, "",
			"skip=false\nreason=run 101: its reuse job ran (a reuse run)\n"},
		{"reduced 2-shard macOS run", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: b1382FullJobs(2)}, "",
			"skip=false\nreason=run 101: go native (macOS stable, shard * has 2 jobs, want 5\n"},
		{"missing job", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: b1382FullJobs(5)[:len(b1382FullJobs(5))-1]}, "",
			"skip=false\nreason=run 101: test-times* has 0 jobs, want 1\n"},
		{"different sha", []map[string]any{b1382Run(101, other, "push", "ci-b1382", "success")},
			map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
		{"pull_request event", []map[string]any{b1382Run(101, b1382Sha, "pull_request", "ci-b1382", "success")},
			map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
		{"main branch run", []map[string]any{b1382Run(101, b1382Sha, "push", "main", "success")},
			map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
		{"run concluded failure", []map[string]any{b1382Run(101, b1382Sha, "push", "ci-b1382", "failure")},
			map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
		{"other workflow", []map[string]any{func() map[string]any {
			r := b1382Run(101, b1382Sha, "push", "ci-b1382", "success")
			r["path"] = ".github/workflows/pages.yml"
			return r
		}()}, map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
		{"run still in progress", []map[string]any{func() map[string]any {
			r := b1382Run(101, b1382Sha, "push", "ci-b1382", "success")
			r["status"] = "in_progress"
			return r
		}()}, map[int][]b1382Job{101: b1382FullJobs(5)}, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
		{"no run", nil, nil, "", "skip=false\nreason=no completed green push run of " + b1382Sha + " on a ci-* branch\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := b1382Decide(t, tc.runs, tc.jobs, tc.self); got != tc.want {
				t.Fatalf("decide:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}
