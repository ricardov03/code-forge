package main

// B1416: `release check`, the base check of `block open` and `block close` take the signed local
// macOS proof under the shared decision of land and `ci watch` (B1345), and read a real
// test-times log that starts with a byte order mark.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// b1416RealLog is cut from the failed test-times log of a real ci-* run in which no machine took
// macOS shard 2. The byte order mark is where GitHub puts it: after the job and step columns of
// the first line.
func b1416RealLog() string {
	const head = "test-times\tCheck coverage and merge times\t"
	lines := []string{
		"\ufeff2026-12-26T12:03:09.3190187Z ##[group]Run if [ \"$MACOS_FULL\" = true ]; then macos=5; reduced=\"\"; else macos=2; reduced=\"--reduced macos\"; fi",
		"2026-12-26T12:03:09.3191022Z \x1b[36;1mif [ \"$MACOS_FULL\" = true ]; then macos=5; reduced=\"\"; else macos=2; reduced=\"--reduced macos\"; fi\x1b[0m",
		"2026-12-26T12:03:09.3191930Z \x1b[36;1mgo run ./cmd/cf-testtimes check --lane linux-race=6 --lane linux-go1.22=6 --lane \"macos=$macos\" $reduced --out test-times",
		"2026-12-26T12:03:09.3220674Z shell: /usr/bin/bash -e {0}",
		"2026-12-26T12:03:09.3221366Z env:",
		"2026-12-26T12:03:09.3221693Z   MACOS_FULL: true",
		"2026-12-26T12:03:09.3222029Z ##[endgroup]",
		"2026-12-26T12:03:15.8226338Z test\tlane\tseconds\tresult",
		"2026-12-26T12:03:15.8228642Z TestB1005LandJoinInLinkedWorktree\tlinux-race\t69.180\tpass",
		"2026-12-26T12:03:15.8595115Z test-times: macos: missing shard 2 in test-time-records",
		"2026-12-26T12:03:15.8596041Z macos: missing shard 2 race part",
		"2026-12-26T12:03:15.8596898Z macos: missing shard 2 plain part",
		"2026-12-26T12:03:15.8597695Z macos: 442 tests not run (missing shard 2)",
		"2026-12-26T12:03:15.8598522Z exit status 1",
		"2026-12-26T12:03:15.8599515Z TestGatesChangedTextOnlyAffectedGates\tmacos\t4.490\tpass",
		"2026-12-26T12:03:16.0378981Z macos: listed=1836 run=1394 skipped=12 seconds=3149.040",
		"2026-12-26T12:03:16.0392236Z ##[error]Process completed with exit code 1.",
	}
	return head + strings.Join(lines, "\n"+head) + "\n"
}

func TestB1416FalloutLogWithByteOrderMark(t *testing.T) {
	log := b1416RealLog()
	plain := strings.Replace(log, "\ufeff", "", 1)
	if plain == log {
		t.Fatal("the sample lost its byte order mark")
	}
	shard2, shard3 := map[string]bool{"2": true}, map[string]bool{"3": true}
	failed := "test-times\tCheck coverage and merge times\t2026-12-26T12:03:15.8600545Z TestOther\tmacos\t4.480\tfail\n"
	for _, tc := range []struct {
		name, log string
		missing   map[string]bool
		want      bool
	}{
		{"without mark", plain, shard2, true},
		{"with mark", log, shard2, true},
		{"with mark, no columns", "\ufeff2026-12-26T12:03:15Z macos: missing shard 2 race part\n", shard2, true},
		{"with mark, failed test", log + failed, shard2, false},
		{"with mark, other failure on line 1", "test-times\tcheck\t\ufeff2026-12-26T12:03:09Z panic: boom\n" + plain, shard2, false},
		{"with mark, another shard ran", log, shard3, false},
	} {
		if got := ciMacProofFallout(tc.log, tc.missing, false); got != tc.want {
			t.Errorf("%s: only missing-shard fallout=%t, want %t", tc.name, got, tc.want)
		}
	}
}

// b1416GH is a fake gh that answers from files: runs.json, view-<run>.json, log-<job> and
// ann-<job>.json ([] when missing). Every call is one line of the calls file.
type b1416GH struct {
	t   *testing.T
	dir string
}

func newB1416GH(t *testing.T, bin string) *b1416GH {
	t.Helper()
	g := &b1416GH{t: t, dir: t.TempDir()}
	t.Setenv("B1416_DIR", g.dir)
	b1345Write(t, filepath.Join(bin, "gh"), `#!/bin/sh
d=$B1416_DIR
echo "$*" >> "$d/calls"
case "$1 $2" in
"run list") cat "$d/runs.json" ;;
"run view") case " $* " in *" --log-failed "*) cat "$d/log-$5" ;; *) cat "$d/view-$3.json" ;; esac ;;
"api "*) id=${2%/annotations}; id=${id##*/}; if [ -f "$d/ann-$id.json" ]; then cat "$d/ann-$id.json"; else echo '[]'; fi ;;
*) echo "fake gh: unexpected $*" >&2; exit 9 ;;
esac
`)
	if err := os.Chmod(filepath.Join(bin, "gh"), 0o700); err != nil {
		t.Fatal(err)
	}
	return g
}

type b1416Run struct {
	id                         int
	branch, status, conclusion string
	jobs                       []map[string]any
}

func (g *b1416GH) put(sha string, runs ...b1416Run) {
	g.t.Helper()
	list := []map[string]any{}
	for _, r := range runs {
		row := map[string]any{"databaseId": r.id, "headSha": sha, "event": "push", "headBranch": r.branch,
			"status": r.status, "conclusion": r.conclusion, "name": "CI", "workflowName": "CI"}
		if r.branch == "other" {
			row["name"], row["workflowName"] = "Other", "Other"
		}
		list = append(list, row)
		view := map[string]any{"attempt": 1, "jobs": r.jobs}
		for k, v := range row {
			view[k] = v
		}
		g.json("view-"+strconv.Itoa(r.id)+".json", view)
	}
	g.json("runs.json", list)
}

func (g *b1416GH) json(name string, v any) {
	g.t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		g.t.Fatal(err)
	}
	b1345Write(g.t, filepath.Join(g.dir, name), string(data))
}

func (g *b1416GH) calls() []string {
	data, _ := os.ReadFile(filepath.Join(g.dir, "calls"))
	return strings.Fields(strings.ReplaceAll(strings.ReplaceAll(string(data), " ", "_"), "\n", " "))
}

// red is a run whose macOS shard 2 got no machine (job id+1) and whose test-times job (id+2)
// failed for that alone. Its reuse job looks as ci.yml leaves it on that branch.
func (g *b1416GH) red(id int, branch string) b1416Run {
	g.t.Helper()
	reuse := "skipped"
	if branch == "main" {
		reuse = "success"
	}
	b1345Write(g.t, filepath.Join(g.dir, "ann-"+strconv.Itoa(id+1)+".json"), b1336Annotation)
	b1345Write(g.t, filepath.Join(g.dir, "log-"+strconv.Itoa(id+2)), b1416RealLog())
	mac := b1382J(id+1, "go native (macOS stable, shard 2)", "cancelled")
	mac["steps"], mac["completedAt"] = []any{}, "2026-12-26T12:00:00Z"
	times := b1382J(id+2, "test-times", "failure")
	times["steps"], times["startedAt"] = []any{map[string]any{"name": "check"}}, "2026-12-26T12:01:00Z"
	return b1416Run{id: id, branch: branch, status: "completed", conclusion: "failure", jobs: []map[string]any{
		b1382J(id+3, "reuse", reuse), b1382J(id+4, "package", "success"),
		b1382J(id+5, "go native (macOS stable, shard 1)", "success"), mac, times}}
}

func (r b1416Run) job(name string) map[string]any {
	for _, j := range r.jobs {
		if j["name"] == name {
			return j
		}
	}
	return nil
}

func b1416Line(repo, sha, count string) string {
	return "ci: " + count + " macOS job(s) got no runner; accepted local macOS proof " +
		filepath.Join(repo, ".code-forge", "ci-proofs", sha+".json") + " for " + landCIShort(sha) + " (B1345)"
}

type b1416Report struct {
	Ready  bool
	Failed []string
	Checks []struct{ Name, Status, Detail, Fix string }
}

func b1416ReleaseCheck(t *testing.T, f *b799Fixture) (int, b1416Report, map[string]string) {
	t.Helper()
	code, out, errText := f.call("release", "check", "--json")
	var r b1416Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("release check printed no JSON report: %v\n%s\n%s", err, out, errText)
	}
	byName := map[string]string{}
	for _, c := range r.Checks {
		byName[c.Name] = c.Status + " " + c.Detail
	}
	return code, r, byName
}

func TestB1416ReleaseCheckAcceptsMacProof(t *testing.T) {
	for _, tc := range []struct {
		name, count string
		runs        func(*b1416GH) []b1416Run
	}{
		{"red ci-* run", "1", func(g *b1416GH) []b1416Run { return []b1416Run{g.red(100, "ci-b1")} }},
		// The reuse guard (B1382) reads the main run: its proof-covered jobs are not skipped jobs.
		{"red main and ci-* runs", "2", func(g *b1416GH) []b1416Run {
			return []b1416Run{g.red(200, "main"), g.red(100, "ci-b1")}
		}},
		{"covered red beside a green run", "1", func(g *b1416GH) []b1416Run {
			return []b1416Run{g.red(100, "ci-b1"), {id: 300, branch: "other", status: "completed", conclusion: "success", jobs: []map[string]any{b1382J(301, "pages", "success")}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newB799Fixture(t)
			gh := newB1416GH(t, filepath.Join(f.dir, "bin"))
			b1345Proof(t, f.repo, f.head())
			gh.put(f.head(), tc.runs(gh)...)
			code, r, checks := b1416ReleaseCheck(t, f)
			if code != 0 || !r.Ready || len(r.Failed) != 0 {
				t.Fatalf("exit=%d ready=%t failed=%v ci=%q; want ready", code, r.Ready, r.Failed, checks["ci"])
			}
			if want := b1416Line(f.repo, f.head(), tc.count); !strings.HasPrefix(checks["ci"], "ok ") || strings.Count(checks["ci"], want) != 1 {
				t.Fatalf("ci check %q; want ok with %q once", checks["ci"], want)
			}
		})
	}
	t.Run("other checks keep their answer", func(t *testing.T) {
		f := newB799Fixture(t)
		gh := newB1416GH(t, filepath.Join(f.dir, "bin"))
		f.write(filepath.Join(f.repo, "new.txt"), "not committed\n")
		b1345Proof(t, f.repo, f.head())
		gh.put(f.head(), gh.red(100, "ci-b1"))
		code, r, checks := b1416ReleaseCheck(t, f)
		if code != 1 || r.Ready || len(r.Failed) != 1 || r.Failed[0] == "ci" || !strings.HasPrefix(checks["ci"], "ok ") {
			t.Fatalf("exit=%d ready=%t failed=%v ci=%q; want only the dirty tree to fail", code, r.Ready, r.Failed, checks["ci"])
		}
	})
}

// b1416Refusals are the CI and proof states that neither release check nor block open may take.
var b1416Refusals = []struct {
	name     string
	eligible bool // only the proof is missing
	edit     func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run
}{
	{"no proof", true, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		return []b1416Run{g.red(100, "ci-b1")}
	}},
	{"changed proof", true, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		path := b1345Proof(t, repo, sha)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		b1345Write(t, path, strings.Replace(string(data), "fixture-mac", "another-mac", 1))
		return []b1416Run{g.red(100, "ci-b1")}
	}},
	{"proof for another sha", true, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		other := b1345Proof(t, repo, strings.Repeat("a", 40))
		if err := os.Rename(other, filepath.Join(filepath.Dir(other), sha+".json")); err != nil {
			t.Fatal(err)
		}
		return []b1416Run{g.red(100, "ci-b1")}
	}},
	{"macOS job ran and failed", false, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		b1345Proof(t, repo, sha)
		r := g.red(100, "ci-b1")
		mac := r.job("go native (macOS stable, shard 2)")
		mac["conclusion"], mac["steps"] = "failure", []any{map[string]any{"name": "go test"}}
		return []b1416Run{r}
	}},
	{"another job is red", false, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		b1345Proof(t, repo, sha)
		r := g.red(100, "ci-b1")
		r.job("package")["conclusion"] = "failure"
		return []b1416Run{r}
	}},
	{"another workflow is red", false, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		b1345Proof(t, repo, sha)
		return []b1416Run{g.red(100, "ci-b1"), {id: 300, branch: "other", status: "completed", conclusion: "failure", jobs: []map[string]any{b1382J(301, "pages", "failure")}}}
	}},
	{"another workflow is still going", false, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		b1345Proof(t, repo, sha)
		return []b1416Run{g.red(100, "ci-b1"), {id: 300, branch: "other", status: "in_progress", jobs: []map[string]any{}}}
	}},
	{"the run started again", false, func(t *testing.T, g *b1416GH, repo, sha string) []b1416Run {
		b1345Proof(t, repo, sha)
		r := g.red(100, "ci-b1")
		r.status, r.conclusion = "in_progress", ""
		return []b1416Run{r}
	}},
}

func TestB1416ReleaseCheckStillRefuses(t *testing.T) {
	refuses := func(t *testing.T, f *b799Fixture) {
		t.Helper()
		code, r, checks := b1416ReleaseCheck(t, f)
		if code != 1 || r.Ready || len(r.Failed) != 1 || r.Failed[0] != "ci" || !strings.HasPrefix(checks["ci"], "fail ") || strings.Contains(checks["ci"], "accepted local macOS proof") {
			t.Fatalf("exit=%d ready=%t failed=%v ci=%q; want only the ci check to fail", code, r.Ready, r.Failed, checks["ci"])
		}
	}
	for _, tc := range b1416Refusals {
		t.Run(tc.name, func(t *testing.T) {
			f := newB799Fixture(t)
			gh := newB1416GH(t, filepath.Join(f.dir, "bin"))
			gh.put(f.head(), tc.edit(t, gh, f.repo, f.head())...)
			refuses(t, f)
		})
	}
	t.Run("main run skipped a suite job", func(t *testing.T) {
		f := newB799Fixture(t)
		gh := newB1416GH(t, filepath.Join(f.dir, "bin"))
		b1345Proof(t, f.repo, f.head())
		r := gh.red(200, "main")
		r.job("package")["conclusion"] = "skipped"
		gh.put(f.head(), r)
		refuses(t, f)
	})
	t.Run("green CI asks gh nothing more", func(t *testing.T) {
		f := newB799Fixture(t)
		gh := newB1416GH(t, filepath.Join(f.dir, "bin"))
		b1345Proof(t, f.repo, f.head())
		gh.put(f.head(), b1416Run{id: 200, branch: "main", status: "completed", conclusion: "success", jobs: []map[string]any{b1382J(201, "package", "success")}})
		code, r, checks := b1416ReleaseCheck(t, f)
		if code != 0 || !r.Ready || strings.Contains(checks["ci"], "proof") {
			t.Fatalf("exit=%d failed=%v ci=%q; want green CI", code, r.Failed, checks["ci"])
		}
		// The ci check lists the runs; the reuse guard lists them and reads the main run.
		if calls := gh.calls(); len(calls) != 3 {
			t.Fatalf("gh calls %q, want 3", calls)
		}
	})
}

// b1416Base is a repository with one commit, a temp home and the fake gh.
func b1416Base(t *testing.T) (*b1190Repo, *b1416GH, string) {
	t.Helper()
	r := newB1190Repo(t)
	dir, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	r.dir = dir
	r.git("remote", "add", "origin", "https://example.invalid/o/r.git")
	sha := r.commit("native/x.go")
	t.Setenv("HOME", t.TempDir())
	bin := t.TempDir()
	gh := newB1416GH(t, bin)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return r, gh, sha
}

var b1416GateOff = map[string]any{"land": map[string]any{"require_ci": "off"}}

func TestB1416OpenBaseAcceptsMacProof(t *testing.T) {
	r, gh, sha := b1416Base(t)
	b1345Proof(t, r.dir, sha)
	gh.put(sha, gh.red(100, "ci-b1"))
	linked := filepath.Join(t.TempDir(), "linked")
	r.git("worktree", "add", "-q", "-b", "b1", linked, sha)
	for _, tc := range []struct {
		name, cwd string
		cfg       map[string]any
	}{{"main checkout", r.dir, b1190Cfg}, {"linked worktree", linked, b1190Cfg}, {"gate off", r.dir, b1416GateOff}} {
		t.Run(tc.name, func(t *testing.T) {
			var warn strings.Builder
			err := openBaseCICheck(tc.cfg, tc.cwd, &warn)(sha)
			if want := b1416Line(r.dir, sha, "1") + "\n"; err != nil || warn.String() != want {
				t.Fatalf("err=%v printed %q, want the base accepted with %q", err, warn.String(), want)
			}
		})
	}
}

func TestB1416OpenBaseStillRefuses(t *testing.T) {
	for _, tc := range b1416Refusals {
		t.Run(tc.name, func(t *testing.T) {
			r, gh, sha := b1416Base(t)
			gh.put(sha, tc.edit(t, gh, r.dir, sha)...)
			var warn strings.Builder
			err := openBaseCICheck(b1190Cfg, r.dir, &warn)(sha)
			if err == nil || !strings.HasPrefix(err.Error(), "base "+landCIShort(sha)+" ") || !strings.Contains(err.Error(), "nothing was recorded") || warn.String() != "" {
				t.Fatalf("err=%v printed %q, want the base refused", err, warn.String())
			}
		})
	}
	t.Run("green base asks gh once", func(t *testing.T) {
		r, gh, sha := b1416Base(t)
		b1345Proof(t, r.dir, sha)
		gh.put(sha, b1416Run{id: 200, branch: "main", status: "completed", conclusion: "success"})
		var warn strings.Builder
		if err := openBaseCICheck(b1190Cfg, r.dir, &warn)(sha); err != nil || warn.String() != "" || len(gh.calls()) != 1 {
			t.Fatalf("err=%v printed %q gh calls %q, want one silent call", err, warn.String(), gh.calls())
		}
	})
}

// The refusal names the proof command only when nothing but the proof is missing.
func TestB1416OpenBaseNamesProofCommand(t *testing.T) {
	for _, tc := range b1416Refusals {
		t.Run(tc.name, func(t *testing.T) {
			r, gh, sha := b1416Base(t)
			gh.put(sha, tc.edit(t, gh, r.dir, sha)...)
			want := "; local macOS proof: code-forge ci mac-proof --sha " + sha + " --cwd " + r.dir
			err := openBaseCICheck(b1190Cfg, r.dir, &strings.Builder{})(sha)
			if err == nil || strings.Contains(err.Error(), want) != tc.eligible {
				t.Fatalf("err=%v; want the text %q: %t", err, want, tc.eligible)
			}
			var warn strings.Builder
			if err := openBaseCICheck(b1416GateOff, r.dir, &warn)(sha); err != nil || strings.Contains(warn.String(), want) != tc.eligible {
				t.Fatalf("gate off: err=%v printed %q; want the text %q: %t", err, warn.String(), want, tc.eligible)
			}
		})
	}
}

func TestB1416CloseAcceptsDesignedReuseSkip(t *testing.T) {
	const reuseSkipped = `job "reuse" is completed/skipped`
	for _, tc := range []struct {
		name, why string // no why: close passes
		noProof   bool
		edit      func(*b1407CI)
	}{
		{"covered ci-* push", "", false, func(*b1407CI) {}},
		{"no proof", "not covered by valid local macOS proof", true, func(*b1407CI) {}},
		{"another skipped job", `job "package" is completed/skipped`, false, func(ci *b1407CI) { ci.job("package")["conclusion"] = "skipped" }},
		{"second reuse job", reuseSkipped, false, func(ci *b1407CI) {
			ci.jobs = append(ci.jobs, b1407Job{"databaseId": 98, "name": "reuse", "status": "completed", "conclusion": "skipped"})
		}},
		{"push to main", reuseSkipped, false, func(ci *b1407CI) { ci.branch = "main" }},
		{"pull_request run", reuseSkipped, false, func(ci *b1407CI) { ci.event = "pull_request" }},
		{"another sha", "must match the completed run for exact tip", false, func(ci *b1407CI) { ci.head = strings.Repeat("a", 40) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := b1407Close(t, false, func(t *testing.T, f *closeReviewFixture, ci *b1407CI) {
				ci.conclusion = "failure"
				mac := ci.job("go native (macOS stable, shard 1)")
				mac["databaseId"], mac["conclusion"] = 13701, "cancelled"
				mac["completedAt"], mac["steps"] = "2026-12-16T01:00:00Z", []any{}
				if !tc.noProof {
					b1345Proof(t, f.top, ci.head)
				}
				tc.edit(ci)
			})
			if tc.why == "" {
				if res.code != 0 || res.rows != 1 || strings.Contains(res.out, "no_green_gates") {
					t.Fatalf("exit=%d signed CI gate rows=%d out=%s; want close to pass", res.code, res.rows, res.out)
				}
				return
			}
			if res.code != 1 || res.rows != 0 || !strings.Contains(res.out, "no_green_gates") || !strings.Contains(res.out, tc.why) {
				t.Fatalf("exit=%d signed CI gate rows=%d out=%s; want no_green_gates and %q", res.code, res.rows, res.out, tc.why)
			}
		})
	}
}
