package main

// B1418: a CI run that still goes only because macOS jobs wait for a machine is covered by the
// signed local macOS proof. The job list and its fields are those of the real run 51993932617: a
// queued job has startedAt set, a zero completedAt and no steps, and test-times is not listed.

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

const b1418Workflow = `name: CI
on:
  push:
    branches: [main, 'ci-*']
jobs:
  reuse:
    name: reuse
    if: ${{ github.ref == 'refs/heads/main' }}
    runs-on: ubuntu-latest
  package:
    name: package
    needs: [reuse]
  go-lint:
    name: go lint (stable)
    needs: reuse
  build-native:
    name: build-native (stable)
    needs: [reuse]
  go-native:
    name: go native (${{ matrix.go }}, shard ${{ matrix.shard }})
    needs: [reuse]
    strategy:
      fail-fast: false
      matrix:
        go: [stable, '1.22.x']
        shard: &native-shards [1, 2, 3, 4, 5, 6]
  go-other:
    name: go other packages (${{ matrix.go }})
    needs: [reuse]
    strategy:
      matrix:
        go: [stable, '1.22.x']
  go-native-macos:
    name: go native (macOS stable, shard ${{ matrix.shard }})
    needs: [reuse]
    strategy:
      matrix:
        shard: ${{ fromJSON(github.event_name == 'push' && '[1, 2, 3, 4, 5]' || '[1, 2]') }}
  test-times:
    needs: [reuse, go-native, go-native-macos]
`

func b1418Mac(shard int) string { return "go native (macOS stable, shard " + strconv.Itoa(shard) + ")" }

// b1418Going is a push run whose Linux jobs are green and whose five macOS jobs wait for a machine.
func b1418Going(id int, branch string) b1416Run {
	reuse := "skipped"
	if branch == "main" {
		reuse = "success"
	}
	r := b1416Run{id: id, branch: branch, status: "in_progress", jobs: []map[string]any{b1382J(id+50, "reuse", reuse)}}
	for i, name := range b1407GreenJobs {
		if name == "test-times" {
			continue
		}
		job := b1382J(id+1+i, name, "success")
		job["startedAt"], job["completedAt"] = "2026-12-26T19:14:31Z", "2026-12-26T19:20:00Z"
		job["steps"] = []any{map[string]any{"name": "Set up job"}}
		if strings.Contains(name, "macOS") {
			job["status"], job["conclusion"], job["completedAt"], job["steps"] = "queued", "", "0001-01-01T00:00:00Z", []any{}
		}
		r.jobs = append(r.jobs, job)
	}
	return r
}

// noRunner makes one macOS job one that GitHub gave up without a machine.
func (g *b1416GH) noRunner(r b1416Run, shard int) {
	g.t.Helper()
	job := r.job(b1418Mac(shard))
	job["status"], job["conclusion"], job["completedAt"] = "completed", "cancelled", "2026-12-26T19:30:00Z"
	b1345Write(g.t, filepath.Join(g.dir, "ann-"+strconv.Itoa(job["databaseId"].(int))+".json"), b1336Annotation)
}

func b1418Set(r b1416Run, name string, kv ...any) {
	for i := 0; i < len(kv); i += 2 {
		r.job(name)[kv[i].(string)] = kv[i+1]
	}
}

type b1418World struct {
	gh        *b1416GH
	repo, sha string
	workflow  string
	proof     bool
	runs      []b1416Run
}

type b1418Answer struct {
	accepted bool
	out      string
}

// b1418Callers run each command that takes the shared decision on a repository whose tip holds the
// workflow file. edit shapes the world twice: before the commit (no sha yet) and after it.
var b1418Callers = []struct {
	name string
	call func(t *testing.T, w *b1418World, edit func(*b1418World)) b1418Answer
}{
	{"block land", func(t *testing.T, w *b1418World, edit func(*b1418World)) b1418Answer {
		b1418Repo(t, w, edit)
		notes, refusal, _ := landCIGate(b1190Cfg, w.repo, "B9", w.sha, "main", "", io.Discard)
		return b1418Answer{refusal == "", strings.Join(notes, "\n") + refusal}
	}},
	{"block open", func(t *testing.T, w *b1418World, edit func(*b1418World)) b1418Answer {
		b1418Repo(t, w, edit)
		var warn strings.Builder
		err := openBaseCICheck(b1190Cfg, w.repo, &warn)(w.sha)
		if err != nil {
			warn.WriteString(err.Error())
		}
		return b1418Answer{err == nil, warn.String()}
	}},
	{"ci watch", func(t *testing.T, w *b1418World, edit func(*b1418World)) b1418Answer {
		b1418Repo(t, w, edit)
		now, sleep := ciNow, ciSleep
		t.Cleanup(func() { ciNow, ciSleep = now, sleep })
		clock := time.Date(2026, 12, 26, 19, 30, 0, 0, time.UTC)
		ciNow = func() time.Time { return clock }
		ciSleep = func(d time.Duration) { clock = clock.Add(d) }
		code, out, errText := b799Call(t, "ci", "watch", "--sha", w.sha, "--cwd", w.repo, "--timeout", "45s")
		if code != 0 && code != 3 && code != 1 {
			t.Fatalf("ci watch exit=%d\n%s\n%s", code, out, errText)
		}
		return b1418Answer{code == 0, out + errText}
	}},
	{"release check", func(t *testing.T, w *b1418World, edit func(*b1418World)) b1418Answer {
		f := newB799Fixture(t)
		w.gh, w.repo = newB1416GH(t, filepath.Join(f.dir, "bin")), f.repo
		edit(w)
		if w.workflow != "" {
			f.write(filepath.Join(f.repo, ".github/workflows/ci.yml"), w.workflow)
			f.git("add", "-A")
			f.git("commit", "-qm", "B3 workflow")
			f.git("push", "-q", "origin", "main")
		}
		w.sha = f.head()
		b1418Put(t, w, edit)
		code, r, checks := b1416ReleaseCheck(t, f)
		if r.Ready != (code == 0) || !r.Ready && strings.Join(r.Failed, ",") != "ci" {
			t.Fatalf("exit=%d ready=%t failed=%v; want no failed check but ci", code, r.Ready, r.Failed)
		}
		return b1418Answer{r.Ready, checks["ci"]}
	}},
	{"block close", func(t *testing.T, w *b1418World, edit func(*b1418World)) b1418Answer {
		t.Setenv("CODE_FORGE_RUN_ID", "")
		f := newCloseReviewFixture(t, 1)
		closeFixtureWrite(t, filepath.Join(f.top, ".git", "info", "exclude"), []byte(".code-forge/\n"))
		b493Approve(t, f)
		bin := t.TempDir()
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		w.gh, w.repo = newB1416GH(t, bin), f.top
		edit(w)
		if w.workflow != "" {
			closeFixtureWrite(t, filepath.Join(f.top, ".github/workflows/ci.yml"), []byte(w.workflow))
		}
		b1345Git(t, f.top, "add", "-A")
		b1345Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "owned change")
		w.sha = b1345Git(t, f.top, "rev-parse", "HEAD")
		top, err := filepath.EvalSymlinks(f.top) // close prints the resolved path
		if err != nil {
			t.Fatal(err)
		}
		w.repo = top
		b493SetConfig(t, f, ledger.Object{{Key: "gates", Value: ledger.Object{{Key: "test", Value: []any{"fixture-test"}}}}, {Key: "land", Value: ledger.Object{{Key: "require_ci", Value: "github"}}}})
		b1418Put(t, w, edit)
		before := b493LedgerLines(t, f)
		code, out, errs, reason := b493Close(f)
		if reason != 0 {
			t.Fatalf("close handed over: %v", reason)
		}
		signed := strings.Contains(strings.TrimPrefix(b493LedgerLines(t, f), before), `"source":"ci"`)
		if signed != (code == 0) || code != 0 && !strings.Contains(out+errs, "no_green_gates") {
			t.Fatalf("exit=%d signed CI gate row=%t\n%s\n%s", code, signed, out, errs)
		}
		return b1418Answer{code == 0, out + errs}
	}},
}

func b1418Repo(t *testing.T, w *b1418World, edit func(*b1418World)) {
	t.Helper()
	r, gh, sha := b1416Base(t)
	w.gh, w.repo, w.sha = gh, r.dir, ""
	edit(w)
	if w.workflow != "" {
		b1345Write(t, filepath.Join(r.dir, ".github/workflows/ci.yml"), w.workflow)
		r.git("add", "-A")
		r.git("commit", "-qm", "workflow")
		sha = r.git("rev-parse", "HEAD")
	}
	w.sha = sha
	b1418Put(t, w, edit)
}

func b1418Put(t *testing.T, w *b1418World, edit func(*b1418World)) {
	t.Helper()
	w.proof, w.runs = true, []b1416Run{b1418Going(100, "ci-b1")}
	edit(w)
	if w.proof {
		b1345Proof(t, w.repo, w.sha)
	}
	w.gh.put(w.sha, w.runs...)
}

func b1418Line(w *b1418World, counts string) string {
	return "ci: " + counts + "; accepted local macOS proof " + filepath.Join(w.repo, ".code-forge", "ci-proofs", w.sha+".json") +
		" for " + landCIShort(w.sha) + "; test-times did not run yet (B1418)"
}

func b1418NoChange(t *testing.T, w *b1418World) {
	t.Helper()
	for _, call := range w.gh.calls() {
		if !strings.HasPrefix(call, "run_list") && !strings.HasPrefix(call, "run_view") && !strings.HasPrefix(call, "api_repos/{owner}/{repo}/check-runs/") {
			t.Errorf("gh call %q; the decision only reads", call)
		}
	}
}

func TestB1418AcceptsProofWhileMacJobsWait(t *testing.T) {
	for _, caller := range b1418Callers {
		for _, tc := range []struct {
			name, counts string
			edit         func(*b1418World)
		}{
			{"all five wait", "5 macOS job(s) still wait for a machine", func(*b1418World) {}},
			{"green, waiting and no runner", "2 macOS job(s) still wait for a machine, 1 got no runner", func(w *b1418World) {
				if w.sha == "" {
					return
				}
				r := w.runs[0]
				b1418Set(r, b1418Mac(1), "status", "completed", "conclusion", "success")
				b1418Set(r, b1418Mac(2), "status", "completed", "conclusion", "success")
				w.gh.noRunner(r, 5)
				w.runs[0].status = "queued"
			}},
			{"older run without a runner", "5 macOS job(s) still wait for a machine, 1 got no runner", func(w *b1418World) {
				if w.sha != "" {
					w.runs = []b1416Run{b1418Going(300, "ci-b1"), w.gh.red(200, "ci-b1")}
				}
			}},
		} {
			t.Run(caller.name+"/"+tc.name, func(t *testing.T) {
				w := &b1418World{workflow: b1418Workflow}
				got := caller.call(t, w, tc.edit)
				if want := b1418Line(w, tc.counts); !got.accepted || strings.Count(got.out, want) != 1 {
					t.Fatalf("accepted=%t\n%s\nwant accepted with this line once:\n%s", got.accepted, got.out, want)
				}
				b1418NoChange(t, w)
			})
		}
	}
}

// b1418Waits are the states in which a caller must go on waiting or refuse. The callers share one
// decision: "block land" runs every row, the others the rows whose name starts with "+".
var b1418Waits = []struct {
	name string
	edit func(*b1418World)
}{
	{"+Linux job still runs", b1418Job("package", "status", "in_progress", "conclusion", "")},
	{"Linux job waits", b1418Job("go native (1.22.x, shard 4)", "status", "queued", "conclusion", "", "steps", []any{})},
	{"+Linux job is red", b1418Job("package", "conclusion", "failure")},
	{"Linux job was skipped", b1418Job("package", "conclusion", "skipped")},
	{"+macOS job runs now", b1418Job(b1418Mac(3), "status", "in_progress", "steps", []any{map[string]any{"name": "Set up job"}})},
	{"macOS job runs now, no steps yet", b1418Job(b1418Mac(3), "status", "in_progress")},
	{"macOS job waits but has steps", b1418Job(b1418Mac(3), "steps", []any{map[string]any{"name": "Set up job"}})},
	{"+macOS job ran and failed", b1418Job(b1418Mac(3), "status", "completed", "conclusion", "failure", "steps", []any{map[string]any{"name": "go test"}})},
	{"macOS job was cancelled, no note from GitHub", b1418Job(b1418Mac(3), "status", "completed", "conclusion", "cancelled")},
	{"macOS job is missing", b1418Drop(b1418Mac(3))},
	{"macOS job is listed twice", func(w *b1418World) {
		if w.sha != "" {
			w.runs[0].jobs = append(w.runs[0].jobs, w.runs[0].job(b1418Mac(3)))
		}
	}},
	{"no macOS job waits", func(w *b1418World) {
		for i := 1; w.sha != "" && i <= 5; i++ {
			b1418Set(w.runs[0], b1418Mac(i), "status", "completed", "conclusion", "success")
		}
	}},
	{"+no proof", func(w *b1418World) { w.proof = false }},
	{"+proof for another sha", func(w *b1418World) {
		if w.sha != "" {
			w.proof = false
			b1345Proof(w.gh.t, w.repo, strings.Repeat("a", 40))
		}
	}},
	{"+Linux job is not listed yet", b1418Drop("go other packages (1.22.x)")},
	{"only reuse is listed", func(w *b1418World) {
		if w.sha != "" {
			w.runs[0].jobs = w.runs[0].jobs[:1]
		}
	}},
	{"job that the workflow does not name", b1418Job("package", "name", "packages")},
	{"one more job than the workflow names", func(w *b1418World) {
		if w.sha != "" {
			w.runs[0].jobs = append(w.runs[0].jobs, b1382J(199, "pages", "success"))
		}
	}},
	{"test-times is listed", func(w *b1418World) {
		if w.sha != "" {
			w.runs[0].jobs = append(w.runs[0].jobs, b1382J(199, "test-times", "success"))
		}
	}},
	{"no workflow file", func(w *b1418World) { w.workflow = "" }},
	{"workflow file cannot be read", func(w *b1418World) { w.workflow = "name: CI\njobs: [\n" }},
	{"workflow has another name", b1418Text("name: CI\n", "name: Tests\n")},
	{"another job needs the macOS job", b1418Text("  test-times:\n", "  pages:\n    needs: go-native-macos\n  test-times:\n")},
	{"Linux matrix is not a plain list", b1418Text("&native-shards [1, 2, 3, 4, 5, 6]", "${{ fromJSON('[1, 2, 3, 4, 5, 6]') }}")},
	{"matrix with include", b1418Text("&native-shards [1, 2, 3, 4, 5, 6]", "[1, 2, 3, 4, 5, 6]\n        include: [{go: tip, shard: 7}]")},
	{"job from another workflow file", b1418Text("  package:\n", "  package:\n    uses: ./.github/workflows/package.yml\n")},
	{"older run really failed", func(w *b1418World) {
		if w.sha != "" {
			red := w.gh.red(200, "ci-b1")
			red.job("package")["conclusion"] = "failure"
			w.runs = []b1416Run{b1418Going(300, "ci-b1"), red}
		}
	}},
	{"+another workflow is red", func(w *b1418World) {
		if w.sha != "" {
			w.runs = append(w.runs, b1416Run{id: 300, branch: "other", status: "completed", conclusion: "failure", jobs: []map[string]any{b1382J(301, "docs", "failure")}})
		}
	}},
	{"another workflow still goes", func(w *b1418World) {
		if w.sha != "" {
			w.runs = append(w.runs, b1416Run{id: 300, branch: "other", status: "in_progress", jobs: []map[string]any{}})
		}
	}},
}

func b1418Job(name string, kv ...any) func(*b1418World) {
	return func(w *b1418World) {
		if w.sha != "" {
			b1418Set(w.runs[0], name, kv...)
		}
	}
}

func b1418Drop(name string) func(*b1418World) {
	return func(w *b1418World) {
		if w.sha == "" {
			return
		}
		jobs := []map[string]any{}
		for _, job := range w.runs[0].jobs {
			if job["name"] != name {
				jobs = append(jobs, job)
			}
		}
		w.runs[0].jobs = jobs
	}
}

func b1418Text(old, text string) func(*b1418World) {
	return func(w *b1418World) { w.workflow = strings.Replace(w.workflow, old, text, 1) }
}

func TestB1418StillWaits(t *testing.T) {
	for _, caller := range b1418Callers {
		for _, tc := range b1418Waits {
			if caller.name != "block land" && !strings.HasPrefix(tc.name, "+") {
				continue
			}
			t.Run(caller.name+"/"+tc.name, func(t *testing.T) {
				w := &b1418World{workflow: b1418Workflow}
				got := caller.call(t, w, tc.edit)
				if got.accepted || strings.Contains(got.out, "accepted local macOS proof") {
					t.Fatalf("accepted=%t\n%s\nwant no acceptance", got.accepted, got.out)
				}
				b1418NoChange(t, w)
				if calls := strings.Join(w.gh.calls(), " "); !w.proof && strings.Contains(calls, "run_view") {
					t.Errorf("gh calls %s; without a proof the decision asks nothing", calls)
				}
			})
		}
	}
}

func TestB1418ReleaseCheckSaysRunStillGoes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		going bool // the answer names the run that still goes, not a failure
		runs  func(*b1416GH) []b1416Run
	}{
		{"older run of the workflow is red", true, func(g *b1416GH) []b1416Run {
			return []b1416Run{b1418Going(300, "main"), g.red(200, "ci-b1")}
		}},
		{"another workflow is red", false, func(g *b1416GH) []b1416Run {
			return []b1416Run{b1418Going(300, "main"), {id: 200, branch: "other", status: "completed", conclusion: "failure"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newB799Fixture(t)
			gh := newB1416GH(t, filepath.Join(f.dir, "bin"))
			gh.put(f.head(), tc.runs(gh)...)
			code, r, checks := b1416ReleaseCheck(t, f)
			ci := checks["ci"]
			if code != 1 || r.Ready || strings.Join(r.Failed, ",") != "ci" {
				t.Fatalf("exit=%d ready=%t failed=%v ci=%q; want only ci not ready", code, r.Ready, r.Failed, ci)
			}
			still, failed := strings.Contains(ci, "is still running: CI (in_progress)"), strings.Contains(ci, " failed: ")
			if still != tc.going || failed == tc.going {
				t.Fatalf("ci check %q; want still running: %t", ci, tc.going)
			}
		})
	}
}
