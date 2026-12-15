package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const b1336Annotation = `[{"annotation_level":"failure","message":"The job was NOT ACQUIRED by Runner of type hosted even after multiple attempts"}]`

func b1336View(attempt int, steps, start string) string {
	return fmt.Sprintf(`{"attempt":%d,"status":"completed","conclusion":"failure","jobs":[{"databaseId":151675449905,"name":"macOS shard 5","status":"completed","conclusion":"cancelled","steps":%s,"startedAt":"2026-12-14T13:21:31Z","completedAt":"2026-12-14T13:37:25Z"},{"databaseId":151687128889,"name":"test-times","status":"completed","conclusion":"failure","steps":[{"name":"check"}],"startedAt":%q,"completedAt":"2026-12-14T13:39:18Z"}]}`, attempt, steps, start)
}

func b1336MultiView() string {
	view := strings.Replace(b1336View(1, "[]", "2026-12-14T13:38:58Z"), `"name":"test-times","status":"completed","conclusion":"failure"`, `"name":"test-times","status":"completed","conclusion":"success"`, 1)
	return strings.Replace(view, `"jobs":[`, `"jobs":[{"databaseId":151675449906,"name":"macOS shard 4","status":"completed","conclusion":"cancelled","steps":[],"startedAt":"2026-12-14T13:21:31Z","completedAt":"2026-12-14T13:38:00Z"},`, 1)
}

func b1336AdvancedView(f *ciFixture) {
	view := b1336View(2, "[]", "2026-12-14T13:38:58Z")
	f.write("b1336-advanced-view", strings.Replace(view, `"status":"completed"`, `"status":"in_progress"`, 1))
	f.write("b1336-green-view", strings.Replace(view, `"conclusion":"failure"`, `"conclusion":"success"`, 1))
}

// Use the existing watch fixture, with a gh fake that keeps the old completed
// attempt visible for two polls after accepting the rerun.
func b1336Fixture(t *testing.T, view, annotations string) *ciFixture {
	t.Helper()
	f := newCIFixture(t, nil, "")
	f.write("b1336-view", view)
	f.write("b1336-annotations", annotations)
	f.write("b1336-red", `[{"databaseId":77,"name":"CI","status":"completed","conclusion":"failure"}]`)
	f.write("b1336-green", `[{"databaseId":77,"name":"CI","status":"completed","conclusion":"success"}]`)
	f.write("b1336-log", "test-times\tcheck\tmissing shard 5\n")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/gh-calls"
case "$1 $2" in
"run list")
  n=$(cat "$HOME/b1336-polls" 2>/dev/null || echo 0)
  n=$((n+1)); echo "$n" > "$HOME/b1336-polls"
  if [ -f "$HOME/b1336-rerun" ] && [ "$n" -ge 4 ] && [ ! -f "$HOME/b1336-stay-red" ]; then cat "$HOME/b1336-green"; else cat "$HOME/b1336-red"; fi ;;
"run view")
  if [ "$3" = 78 ]; then cat "$HOME/b1336-other-view"; exit; fi
  if [ -f "$HOME/b1336-first-hiccup" ] && [ ! -f "$HOME/b1336-first-used" ]; then
    echo yes > "$HOME/b1336-first-used"; echo 'HTTP 503 inspection unavailable' >&2; exit 1
  fi
  if [ -f "$HOME/b1336-persistent-hiccup" ]; then echo 'HTTP 503 inspection unavailable' >&2; exit 1; fi
  if [ -f "$HOME/b1336-advanced-view" ] && [ -f "$HOME/b1336-rerun" ]; then
    if [ "$(cat "$HOME/b1336-polls")" -eq 2 ]; then cat "$HOME/b1336-advanced-view"; else cat "$HOME/b1336-green-view"; fi
    exit
  fi
  if [ -f "$HOME/b1336-inspect-hiccup" ] && [ -f "$HOME/b1336-rerun" ] && [ ! -f "$HOME/b1336-hiccup-used" ]; then
    echo yes > "$HOME/b1336-hiccup-used"; echo 'HTTP 503 inspection unavailable' >&2; exit 1
  fi
  if [ "$4" = "--json" ]; then cat "$HOME/b1336-view"; else cat "$HOME/b1336-log"; fi ;;
"api repos/{owner}/{repo}/check-runs/151675449905/annotations"|"api repos/{owner}/{repo}/check-runs/151675449906/annotations")
  if [ -f "$HOME/b1336-api-limited" ]; then echo 'HTTP 403 API rate limit exceeded' >&2; exit 1; fi
  cat "$HOME/b1336-annotations" ;;
"run rerun")
  if [ -f "$HOME/b1336-error" ]; then cat "$HOME/b1336-error" >&2; exit 1; fi
  if [ -f "$HOME/b1336-rerun" ]; then echo 'run is already running' >&2; exit 1; fi
  echo yes > "$HOME/b1336-rerun" ;;
*) echo "unexpected gh $*" >&2; exit 9 ;;
esac
`
	if err := os.WriteFile(filepath.Join(f.home, "bin", "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	fakeCIClock(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
	return f
}

func b1336Calls(t *testing.T, f *ciFixture) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.home, "gh-calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestB1336SeveralRunnerlessWithFailedTestTimesNoRetry(t *testing.T) {
	// Keep the original multi-job failure: test-times started after both
	// runnerless jobs ended, but --failed would also rerun its real failure.
	view := strings.Replace(b1336MultiView(), `"name":"test-times","status":"completed","conclusion":"success"`, `"name":"test-times","status":"completed","conclusion":"failure"`, 1)
	check, err := ciNoRunnerInspect(func(args ...string) (string, error) {
		if args[0] == "run" {
			return view, nil
		}
		return b1336Annotation, nil
	}, ciRun{DatabaseID: 77, Status: "completed", Conclusion: "failure"})
	if err != nil {
		t.Fatal(err)
	}
	if len(check.Jobs) != 2 || check.Retry {
		t.Fatalf("jobs=%d Retry=%t; want two runnerless jobs and Retry=false with failed test-times", len(check.Jobs), check.Retry)
	}
}

func TestB1336WatchRerunsNeverAcquiredJob(t *testing.T) {
	for _, attempt := range []int{1, 2} {
		t.Run(fmt.Sprint(attempt), func(t *testing.T) {
			f := b1336Fixture(t, b1336View(attempt, "[]", "2026-12-14T13:38:58Z"), b1336Annotation)
			code := f.watch("--json", "--timeout", "1m")
			var report struct {
				Status string `json:"status"`
				Reruns []struct {
					Run, Job int64
					Attempt  int
				} `json:"no_runner_reruns"`
			}
			err := json.Unmarshal([]byte(f.stdout), &report)
			if code != 0 || err != nil || report.Status != "success" || len(report.Reruns) != 1 {
				t.Fatalf("exit=%d report=%s err=%v stderr=%s; want success and one no_runner_reruns entry", code, f.stdout, err, f.stderr)
			}
			r := report.Reruns[0]
			if r.Run != 77 || r.Job != 151675449905 || r.Attempt != attempt {
				t.Fatalf("wrong rerun entry: %+v", r)
			}
			want := fmt.Sprintf("ci watch: run 77 job \"macOS shard 5\" got no runner (not acquired by Runner); started it again (rerun %d of 2)", attempt)
			if strings.Count(f.stderr, want) != 1 || strings.Count(b1336Calls(t, f), "run rerun 77 --job 151675449905\n") != 1 {
				t.Fatalf("want exactly one rerun despite stale polls: stderr=%s calls=%s", f.stderr, b1336Calls(t, f))
			}
			if items := queuedHeal(t, f.home, "r-ci-unit"); len(items) != 0 {
				t.Fatalf("heal items=%d, want 0", len(items))
			}
		})
	}
	for _, mode := range []string{"multiple-jobs", "inspection-hiccup", "advanced-attempt", "first-inspection-hiccup"} {
		t.Run(mode, func(t *testing.T) {
			view, count, args := b1336MultiView(), 2, "run rerun 77 --failed\n"
			if mode != "multiple-jobs" {
				view, count, args = b1336View(1, "[]", "2026-12-14T13:38:58Z"), 1, "run rerun 77 --job 151675449905\n"
			}
			f := b1336Fixture(t, view, b1336Annotation)
			if mode == "inspection-hiccup" {
				f.write("b1336-inspect-hiccup", "yes")
			}
			if mode == "advanced-attempt" {
				b1336AdvancedView(f)
			}
			if mode == "first-inspection-hiccup" {
				f.write("b1336-first-hiccup", "yes")
			}
			code := f.watch("--json", "--timeout", "1m")
			var report struct {
				Status string
				Runs   []struct{ Conclusion string }
				Reruns []struct {
					Run, Job int64
					Attempt  int
				} `json:"no_runner_reruns"`
			}
			err := json.Unmarshal([]byte(f.stdout), &report)
			if code != 0 || err != nil || report.Status != "success" || len(report.Reruns) != count || strings.Count(b1336Calls(t, f), args) != 1 || strings.Count(b1336Calls(t, f), "run rerun") != 1 {
				t.Fatalf("exit=%d err=%v report=%s stderr=%s calls=%s; want success and one rerun for %d job(s)", code, err, f.stdout, f.stderr, b1336Calls(t, f), count)
			}
			if mode == "advanced-attempt" && (len(report.Runs) != 1 || report.Runs[0].Conclusion != "success") {
				t.Fatalf("stale run list hid fresh green: %s", f.stdout)
			}
			for i, r := range report.Reruns {
				want := int64(151675449905)
				if mode == "multiple-jobs" && i == 0 {
					want++
				}
				if r.Run != 77 || r.Job != want || r.Attempt != 1 {
					t.Fatalf("rerun[%d]=%+v, want run 77 job %d attempt 1", i, r, want)
				}
			}
			if items := queuedHeal(t, f.home, "r-ci-unit"); len(items) != 0 {
				t.Fatalf("heal items=%d, want 0", len(items))
			}
		})
	}
}

func TestB1336WatchKeepsRealFailuresRed(t *testing.T) {
	for _, tc := range []struct {
		name, steps, start, annotations string
		attempt                         int
		noRunner                        bool
	}{
		{"started", `[{"name":"test"}]`, "2026-12-14T13:38:58Z", b1336Annotation, 1, false},
		{"independent", `[]`, "2026-12-14T13:30:00Z", b1336Annotation, 1, true},
		{"capped", `[]`, "2026-12-14T13:38:58Z", b1336Annotation, 3, true},
		{"no-annotation", `[]`, "2026-12-14T13:38:58Z", `[]`, 1, false},
		{"unknown-start", `[]`, "", b1336Annotation, 1, true},
		{"rate-limit-after-real", `[]`, "2026-12-14T13:38:58Z", b1336Annotation, 1, false},
		{"persistent-inspection-error", `[]`, "2026-12-14T13:38:58Z", b1336Annotation, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := b1336Fixture(t, b1336View(tc.attempt, tc.steps, tc.start), tc.annotations)
			if tc.name == "persistent-inspection-error" {
				f.write("b1336-persistent-hiccup", "yes")
			}
			if tc.name == "rate-limit-after-real" {
				f.write("b1336-red", `[{"databaseId":78,"name":"Other","status":"completed","conclusion":"failure"},{"databaseId":77,"name":"CI","status":"completed","conclusion":"failure"}]`)
				f.write("b1336-other-view", b1336View(1, `[{"name":"test"}]`, "2026-12-14T13:38:58Z"))
				f.write("b1336-api-limited", "yes")
			}
			if code := f.watch("--timeout", "1m"); code != 1 || !strings.Contains(f.stdout, "CI failed") {
				t.Fatalf("exit=%d stdout=%s stderr=%s; want failure", code, f.stdout, f.stderr)
			}
			if strings.Contains(b1336Calls(t, f), "run rerun") {
				t.Fatalf("real failure rerun: %s", b1336Calls(t, f))
			}
			if tc.name == "persistent-inspection-error" && strings.Count(b1336Calls(t, f), "run view 77 --json ") != 3 {
				t.Fatalf("inspection reads must stop after 3: %s", b1336Calls(t, f))
			}
			if got := strings.Contains(f.stdout, "macOS shard 5 (no runner)"); got != tc.noRunner {
				t.Fatalf("no-runner label=%t, want %t: %s", got, tc.noRunner, f.stdout)
			}
			if tc.name == "rate-limit-after-real" {
				if items := queuedHeal(t, f.home, "r-ci-unit"); len(items) != 1 || !strings.Contains(items[0].Detail, "Other") {
					t.Fatalf("want one heal item for confirmed failure, got %+v", items)
				}
			}
		})
	}
}

func TestB1336LandRerunsNeverAcquiredJob(t *testing.T) {
	for _, mode := range []string{"green", "started", "waiting", "error", "timeout", "multiple-jobs", "mixed", "advanced-attempt"} {
		t.Run(mode, func(t *testing.T) {
			steps := "[]"
			if mode == "started" {
				steps = `[{"name":"test"}]`
			}
			f := b1336Fixture(t, b1336View(1, steps, "2026-12-14T13:38:58Z"), b1336Annotation)
			if mode == "advanced-attempt" {
				b1336AdvancedView(f)
			}
			if mode == "multiple-jobs" {
				f.write("b1336-view", b1336MultiView())
			}
			if mode == "mixed" {
				f.write("b1336-red", `[{"databaseId":77,"name":"CI","status":"completed","conclusion":"failure"},{"databaseId":78,"name":"Other","status":"completed","conclusion":"failure"}]`)
				f.write("b1336-other-view", b1336View(1, `[{"name":"test"}]`, "2026-12-14T13:38:58Z"))
			}
			if mode == "error" {
				f.write("b1336-error", "HTTP 503 rerun unavailable")
			}
			if mode == "timeout" {
				f.write("b1336-stay-red", "yes")
			}
			landCIFakeClock(t)
			wait := "1m"
			if mode == "waiting" {
				wait = "off"
			}
			cfg := map[string]any{"land": map[string]any{"require_ci": "github", "ci_wait": wait}}
			var output bytes.Buffer
			notes, refusal, _ := landCIGate(cfg, f.repo, "B1336", f.sha, "main", "resume", &output)
			calls := b1336Calls(t, f)
			args := "run rerun 77 --job 151675449905\n"
			if mode == "multiple-jobs" {
				args = "run rerun 77 --failed\n"
			}
			n := strings.Count(calls, args)
			if mode == "started" || mode == "mixed" {
				if strings.Contains(calls, "run rerun") || !strings.Contains(refusal, "CI is red") {
					t.Fatalf("started job: reruns=%d refusal=%s", n, refusal)
				}
				return
			}
			if n != 1 {
				t.Fatalf("reruns=%d, want 1; refusal=%s output=%s calls=%s", n, refusal, output.String(), calls)
			}
			if mode == "error" {
				if !strings.Contains(refusal, "CI is red") || !strings.Contains(refusal, "HTTP 503 rerun unavailable") {
					t.Fatalf("rerun error missing from red refusal: %s", refusal)
				}
				return
			}
			lines := 1
			if mode == "multiple-jobs" {
				lines = 2
			}
			if strings.Count(output.String(), "got no runner") != lines || !strings.Contains(output.String(), "started it again") {
				t.Fatalf("missing rerun line: %s", output.String())
			}
			if mode == "green" || mode == "multiple-jobs" || mode == "advanced-attempt" {
				if refusal != "" || !strings.Contains(strings.Join(notes, "\n"), "green") {
					t.Fatalf("did not pass green gate: refusal=%s notes=%v", refusal, notes)
				}
			} else if refusal == "" || strings.Contains(refusal, "CI is red") || !strings.Contains(refusal, "waiting") {
				t.Fatalf("want waiting refusal, got %s", refusal)
			}
		})
	}
}
