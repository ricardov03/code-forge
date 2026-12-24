package main

// B1407: ci.yml runs its reuse job only on a push to main, so a green ci-* push run reports that
// job as completed/skipped. `block close` accepts exactly that job and no other shape. The job
// names are those of the real run 51556931492.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/ledger"
)

var b1407GreenJobs = []string{
	"go native (macOS stable, shard 3)", "go native (stable, shard 1)", "go native (stable, shard 3)",
	"go native (macOS stable, shard 5)", "go native (stable, shard 5)", "go native (1.22.x, shard 1)",
	"go native (macOS stable, shard 4)", "go native (1.22.x, shard 5)", "go native (macOS stable, shard 2)",
	"go native (1.22.x, shard 4)", "go native (1.22.x, shard 3)", "go native (1.22.x, shard 6)",
	"go native (1.22.x, shard 2)", "go native (stable, shard 4)", "go other packages (1.22.x)",
	"go native (stable, shard 6)", "build-native (stable)", "go native (stable, shard 2)",
	"go native (macOS stable, shard 1)", "go other packages (stable)", "package", "go lint (stable)",
	"test-times",
}

type b1407Job = map[string]any

// b1407CI is what the fake gh reports for the one CI run of the tip.
type b1407CI struct {
	event, branch, conclusion, head string
	jobs                            []b1407Job
}

func (ci *b1407CI) job(name string) b1407Job {
	for _, job := range ci.jobs {
		if job["name"] == name {
			return job
		}
	}
	return nil
}

type b1407Result struct {
	code           int
	out            string
	rows           int
	blockers       int
	ledgerChanged  bool
	viewJSONFields []string
}

// b1407Close closes a clean block whose only test proof is the CI run shaped by edit.
func b1407Close(t *testing.T, dryRun bool, edit func(t *testing.T, f *closeReviewFixture, ci *b1407CI)) b1407Result {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newCloseReviewFixture(t, 1)
	closeFixtureWrite(t, filepath.Join(f.top, ".git", "info", "exclude"), []byte(".code-forge/\n"))
	b493Approve(t, f)
	b1345Git(t, f.top, "add", "file0.txt")
	b1345Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "owned change")
	sha := b1345Git(t, f.top, "rev-parse", "HEAD")
	b493SetConfig(t, f, ledger.Object{{Key: "gates", Value: ledger.Object{{Key: "test", Value: []any{"fixture-test"}}}}, {Key: "land", Value: ledger.Object{{Key: "require_ci", Value: "github"}}}})

	ci := &b1407CI{event: "push", branch: "ci-b1398", conclusion: "success", head: sha}
	for i, name := range b1407GreenJobs {
		ci.jobs = append(ci.jobs, b1407Job{"databaseId": 100 + i, "name": name, "status": "completed", "conclusion": "success"})
	}
	ci.jobs = append(ci.jobs, b1407Job{"databaseId": 99, "name": "reuse", "status": "completed", "conclusion": "skipped"})
	if edit != nil {
		edit(t, f, ci)
	}
	runs, err := json.Marshal([]any{map[string]any{"databaseId": 51556931492, "name": "CI", "event": ci.event, "status": "completed", "conclusion": ci.conclusion}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := json.Marshal(map[string]any{"headSha": ci.head, "event": ci.event, "headBranch": ci.branch, "status": "completed", "conclusion": ci.conclusion, "attempt": 6, "jobs": ci.jobs})
	if err != nil {
		t.Fatal(err)
	}
	gh := landCIFakeGh(t, string(runs), map[string]string{"51556931492": string(view)})
	if ci.conclusion != "success" {
		// Only the local-proof route reads annotations.
		data, err := os.ReadFile(filepath.Join(gh, "gh"))
		if err != nil {
			t.Fatal(err)
		}
		script := strings.Replace(string(data), "case \"$1 $2\" in\n", "case \"$1 $2\" in\n  'api repos/{owner}/{repo}/check-runs/13701/annotations') printf '%s\\n' '"+b1336Annotation+"' ;;\n", 1)
		if script == string(data) {
			t.Fatal("fake gh did not take the annotations case")
		}
		closeFixtureWrite(t, filepath.Join(gh, "gh"), []byte(script))
	}

	res := b1407Result{}
	before := b493LedgerLines(t, f)
	if dryRun {
		var stdout, stderr bytes.Buffer
		dry := &closeDry{}
		var reason handoverReason
		res.code = blockCloseStepWithReason([]string{"B1", "--run", "r-close-fixture", "--report", f.report, "--transcript", f.transcript}, &landStep{stdout: &stdout, stderr: &stderr, preflight: true, dry: dry}, &reason)
		res.out, res.blockers = stdout.String()+stderr.String(), len(dry.blockers)
		if reason != 0 {
			t.Fatalf("dry run handed over: %v", reason)
		}
	} else {
		code, out, errs, reason := b493Close(f)
		if reason != 0 {
			t.Fatalf("close handed over: %v", reason)
		}
		res.code, res.out = code, out+errs
	}
	after := b493LedgerLines(t, f)
	res.ledgerChanged = before != after
	for _, line := range strings.Split(strings.TrimPrefix(after, before), "\n") {
		var row gatecheck.Row
		if json.Unmarshal([]byte(line), &row) == nil && row["event"] == "gate.done" && row["source"] == "ci" {
			res.rows++
			if row["sha"] != sha || row["ci_run_id"] != float64(51556931492) || row["block"] != "B1" || row["run"] != "r-close-fixture" || row["all_ok"] != true || !closeRanTestGate(row) || !gatecheck.Verified(row, bytes.Repeat([]byte{7}, 32)) {
				t.Errorf("CI gate row must bind tip, run, block, passing test and signature: %+v", row)
			}
		}
	}
	calls, err := os.ReadFile(filepath.Join(gh, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range strings.Split(string(calls), "\n") {
		if fields, ok := strings.CutPrefix(call, "run view 51556931492 --json "); ok && res.viewJSONFields == nil {
			res.viewJSONFields = strings.Split(fields, ",")
		}
	}
	return res
}

func TestB1407CloseAcceptsDesignedReuseSkip(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dryRun bool
		rows   int
	}{{"close", false, 1}, {"dry-run", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			res := b1407Close(t, tc.dryRun, nil)
			if res.code != 0 || strings.Contains(res.out, "no_green_gates") || res.blockers != 0 {
				t.Fatalf("green ci-* push with only reuse skipped must pass: exit=%d blockers=%d out=%s", res.code, res.blockers, res.out)
			}
			if res.rows != tc.rows {
				t.Errorf("signed CI gate rows=%d, want %d", res.rows, tc.rows)
			}
			if tc.dryRun && res.ledgerChanged {
				t.Error("preview wrote ledger rows")
			}
			// The fake answers every field; real gh returns only the ones asked for.
			for _, field := range []string{"event", "headBranch"} {
				if !slices.Contains(res.viewJSONFields, field) {
					t.Errorf("close did not ask gh for %s: %v", field, res.viewJSONFields)
				}
			}
		})
	}
}

func TestB1407CloseStillRefusesOtherSkips(t *testing.T) {
	const reuseSkipped = `job "reuse" is completed/skipped`
	reuse := func(key, value string) func(*testing.T, *closeReviewFixture, *b1407CI) {
		return func(_ *testing.T, _ *closeReviewFixture, ci *b1407CI) { ci.job("reuse")[key] = value }
	}
	run := func(edit func(*b1407CI)) func(*testing.T, *closeReviewFixture, *b1407CI) {
		return func(_ *testing.T, _ *closeReviewFixture, ci *b1407CI) { edit(ci) }
	}
	for _, tc := range []struct {
		name, why string
		edit      func(*testing.T, *closeReviewFixture, *b1407CI)
	}{
		{"another skipped job", `job "package" is completed/skipped`, run(func(ci *b1407CI) { ci.job("package")["conclusion"] = "skipped" })},
		{"similar name suffix", `job "reuse-cache" is completed/skipped`, reuse("name", "reuse-cache")},
		{"similar name case", `job "Reuse" is completed/skipped`, reuse("name", "Reuse")},
		{"cancelled job", `job "reuse" is completed/cancelled`, reuse("conclusion", "cancelled")},
		{"failed job", `job "reuse" is completed/failure`, reuse("conclusion", "failure")},
		{"running job", `job "reuse" is in_progress/skipped`, reuse("status", "in_progress")},
		{"job without conclusion", `job "reuse" is completed/;`, reuse("conclusion", "")},
		{"no macOS job", "missing macOS CI jobs", run(func(ci *b1407CI) {
			ci.jobs = slices.DeleteFunc(ci.jobs, func(job b1407Job) bool { return strings.Contains(job["name"].(string), "macOS") })
		})},
		{"two reuse jobs", reuseSkipped, run(func(ci *b1407CI) {
			ci.jobs = append(ci.jobs, b1407Job{"databaseId": 98, "name": "reuse", "status": "completed", "conclusion": "skipped"})
		})},
		{"push to main", reuseSkipped, run(func(ci *b1407CI) { ci.branch = "main" })},
		{"pull_request run", reuseSkipped, run(func(ci *b1407CI) { ci.event = "pull_request" })},
		{"workflow_dispatch run", reuseSkipped, run(func(ci *b1407CI) { ci.event = "workflow_dispatch" })},
		{"branch not ci-", reuseSkipped, run(func(ci *b1407CI) { ci.branch = "feature/ci-b1398" })},
		{"missing event", reuseSkipped, run(func(ci *b1407CI) { ci.event = "" })},
		{"missing branch", reuseSkipped, run(func(ci *b1407CI) { ci.branch = "" })},
		{"another sha", "must match the completed run for exact tip", run(func(ci *b1407CI) { ci.head = strings.Repeat("a", 40) })},
		// The proof covers the runnerless macOS job, so only the reuse job is left to refuse.
		{"red run covered by local macOS proof", reuseSkipped, func(t *testing.T, f *closeReviewFixture, ci *b1407CI) {
			ci.conclusion = "failure"
			mac := ci.job("go native (macOS stable, shard 1)")
			mac["databaseId"], mac["conclusion"] = 13701, "cancelled"
			mac["completedAt"], mac["steps"] = "2026-12-16T01:00:00Z", []any{}
			b1345Proof(t, f.top, ci.head)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := b1407Close(t, false, tc.edit)
			if res.code != 1 || !strings.Contains(res.out, "no_green_gates") || !strings.Contains(res.out, tc.why) {
				t.Fatalf("close must refuse with no_green_gates and %q: exit=%d out=%s", tc.why, res.code, res.out)
			}
			// No suite job may be the one refused where the reuse job is: in the red run that
			// shows the local proof did cover the cancelled macOS job.
			if tc.why == reuseSkipped && strings.Contains(res.out, `job "go native`) {
				t.Errorf("refused a suite job, not only reuse: %s", res.out)
			}
			if res.rows != 0 {
				t.Errorf("signed CI gate rows=%d, want 0", res.rows)
			}
		})
	}
}
