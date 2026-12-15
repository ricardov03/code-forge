package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func b1352MultiView(t *testing.T, otherConclusion string) string {
	t.Helper()
	var view struct {
		Jobs               []ciNoRunnerJob
		Attempt            int
		Status, Conclusion string
	}
	if err := json.Unmarshal([]byte(b1336MultiView()), &view); err != nil {
		t.Fatal(err)
	}
	view.Jobs[2].Conclusion = otherConclusion
	data, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func b1352Inspect(t *testing.T, view string) ciNoRunnerCheck {
	t.Helper()
	check, err := ciNoRunnerInspect(func(args ...string) (string, error) {
		if args[0] == "run" {
			return view, nil
		}
		return b1336Annotation, nil
	}, ciRun{DatabaseID: 77, Status: "completed", Conclusion: "failure"})
	if err != nil {
		t.Fatal(err)
	}
	return check
}

func TestB1352SeveralRunnerlessWithIndependentRedNoRetry(t *testing.T) {
	view := b1352MultiView(t, "failure")
	check := b1352Inspect(t, view)
	if len(check.Jobs) != 2 || check.Retry {
		t.Fatalf("jobs=%d Retry=%t; want two runnerless jobs and Retry=false despite the later independent failure", len(check.Jobs), check.Retry)
	}
	f := b1336Fixture(t, view, b1336Annotation)
	if code := f.watch("--json", "--timeout", "1m"); code != 1 || strings.Contains(b1336Calls(t, f), "run rerun") {
		t.Fatalf("exit=%d report=%s calls=%s; want failure without a rerun", code, f.stdout, b1336Calls(t, f))
	}
}

func TestB1352SeveralRunnerlessOnlyRetries(t *testing.T) {
	view := b1352MultiView(t, "success")
	check := b1352Inspect(t, view)
	if len(check.Jobs) != 2 || !check.Retry {
		t.Fatalf("jobs=%d Retry=%t; want two runnerless jobs and Retry=true with no other red", len(check.Jobs), check.Retry)
	}
	if got := ciNoRunnerRerunArgs(77, check.Jobs); !reflect.DeepEqual(got, []string{"run", "rerun", "77", "--failed"}) {
		t.Fatalf("rerun args=%v; want run rerun 77 --failed", got)
	}
	f := b1336Fixture(t, view, b1336Annotation)
	if code := f.watch("--json", "--timeout", "1m"); code != 0 || strings.Count(b1336Calls(t, f), "run rerun 77 --failed\n") != 1 {
		t.Fatalf("exit=%d report=%s calls=%s; want success with exactly one --failed rerun", code, f.stdout, b1336Calls(t, f))
	}
}

func TestB1352NoRunnerSkipIsPerRun(t *testing.T) {
	f := newCIFixture(t, nil, "")
	report := ciReport{noRunnerJobs: map[int64][]ciNoRunnerJob{77: {{Name: "X"}}}}
	failed := []ciRun{{DatabaseID: 77, Name: "CI"}, {DatabaseID: 78, Name: "CI"}}
	f.write("log-77", "X\tcheck\t--- FAIL: TestRunnerlessNoise (0.01s)\n")
	f.write("log-78", "X\tcheck\t--- FAIL: TestRealFailure (0.01s)\n")
	limiter := &ciLimiter{cwd: f.repo}
	code := ciFailure(ciOptions{sha: f.sha, run: "r-ci-unit"}, f.repo, limiter, failed, &report, func(status, detail string, code int) int {
		if status != "failure" {
			t.Errorf("status=%q, want failure: %s", status, detail)
		}
		return code
	})
	if code != 1 || !reflect.DeepEqual(report.FailedJobs, []string{"CI / X (no runner)", "CI / X"}) || !reflect.DeepEqual(report.FailedTests, []string{"TestRealFailure"}) {
		t.Fatalf("exit=%d jobs=%v tests=%v; want both job labels and only run 78's TestRealFailure", code, report.FailedJobs, report.FailedTests)
	}
	items := queuedHeal(t, f.home, "r-ci-unit")
	want := "jobs: CI / X (no runner), CI / X; tests: TestRealFailure"
	if len(items) != 1 || !strings.Contains(items[0].Detail, want) {
		t.Fatalf("heal items=%+v; want one item containing %q", items, want)
	}
}
