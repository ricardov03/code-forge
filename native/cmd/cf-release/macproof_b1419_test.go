package main

// B1419: the release takes the CI answer of `code-forge release check`, so a HEAD whose only red jobs
// are macOS jobs that got no machine passes with its signed local macOS proof (B1345), and nothing
// else does. These tests build the real engine and run it against a fake gh; no tag leaves the fixture.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
)

type b1419Run struct {
	id                                   int
	workflow, branch, status, conclusion string
	jobs                                 []map[string]any
}

func b1419Job(id int, name, conclusion string) map[string]any {
	return map[string]any{"databaseId": id, "name": name, "status": "completed", "conclusion": conclusion}
}

// b1419Red is a CI run whose macOS shard 2 got no machine and whose test-times job failed for that
// alone (its log is cut from a real run).
func b1419Red(f *fixture) b1419Run {
	const head = "test-times\tCheck coverage and merge times\t"
	f.write(filepath.Join(f.dir, "gh", "ann-101.json"),
		`[{"annotation_level":"failure","message":"The job was not acquired by Runner of type hosted even after multiple attempts"}]`)
	f.write(filepath.Join(f.dir, "gh", "log-102"), head+strings.Join([]string{
		"\ufeff2026-12-26T12:03:09.3190187Z ##[group]Run if [ \"$MACOS_FULL\" = true ]; then macos=5; reduced=\"\"; else macos=2; reduced=\"--reduced macos\"; fi",
		"2026-12-26T12:03:09.3191930Z \x1b[36;1mgo run ./cmd/cf-testtimes check --lane linux-race=6 --lane linux-go1.22=6 --lane \"macos=$macos\" $reduced --out test-times",
		"2026-12-26T12:03:09.3221693Z   MACOS_FULL: true",
		"2026-12-26T12:03:09.3222029Z ##[endgroup]",
		"2026-12-26T12:03:15.8228642Z TestB1005LandJoinInLinkedWorktree\tlinux-race\t69.180\tpass",
		"2026-12-26T12:03:15.8595115Z test-times: macos: missing shard 2 in test-time-records",
		"2026-12-26T12:03:15.8596041Z macos: missing shard 2 race part",
		"2026-12-26T12:03:15.8597695Z macos: 442 tests not run (missing shard 2)",
		"2026-12-26T12:03:16.0392236Z ##[error]Process completed with exit code 1.",
	}, "\n"+head)+"\n")
	mac, times := b1419Job(101, "go native (macOS stable, shard 2)", "cancelled"), b1419Job(102, "test-times", "failure")
	mac["steps"], mac["completedAt"] = []any{}, "2026-12-26T12:00:00Z"
	times["steps"], times["startedAt"] = []any{map[string]any{"name": "check"}}, "2026-12-26T12:01:00Z"
	return b1419Run{100, "CI", "ci-b1", "completed", "failure", []map[string]any{
		b1419Job(104, "package", "success"), b1419Job(105, "go native (macOS stable, shard 1)", "success"), mac, times}}
}

// b1419Proof writes the signed row `code-forge ci mac-proof` leaves for sha.
func b1419Proof(f *fixture, sha string) string {
	f.t.Helper()
	key := make([]byte, 32)
	keyPath := filepath.Join(f.env["HOME"], ".code-forge", "store", "hook-receipt.key")
	f.write(keyPath, string(key))
	if err := os.Chmod(keyPath, 0o600); err != nil {
		f.t.Fatal(err)
	}
	shards := []any{}
	for n := 1; n <= 5; n++ {
		shards = append(shards, map[string]any{"shard": n, "exit_code": 0, "seconds": 1})
	}
	row, err := sign.SignRow(map[string]any{"kind": "ci.mac-proof", "sha": sha, "shards": shards,
		"check": map[string]any{"exit_code": 0, "summary": "macos: listed=10 run=10 skipped=0 seconds=1.000"},
		"host":  "fixture-mac", "os": "darwin", "ts": "2026-12-15T01:00:00Z"}, key)
	if err != nil {
		f.t.Fatal(err)
	}
	data, err := json.Marshal(row)
	if err != nil {
		f.t.Fatal(err)
	}
	path := filepath.Join(f.repo, ".code-forge", "ci-proofs", sha+".json")
	f.write(path, string(data))
	return path
}

// b1419Accepted is what a release accepts: the signed proof of HEAD beside a CI run that is red only
// for the macOS shard without a machine. It returns the path of the proof and the run.
func b1419Accepted(f *fixture, head string) (string, b1419Run) {
	return b1419Proof(f, head), b1419Red(f)
}

// b1419Fixture is a fixture whose engine build is the real one, from this checkout, and whose gh
// answers with the given runs of HEAD.
func b1419Fixture(t *testing.T, runs func(f *fixture, head string) []b1419Run) (*fixture, string) {
	t.Helper()
	f := newFixture(t, fixtureOpts{native: true})
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	module, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	set := ""
	for _, key := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		out, err := testexec.Command(t, goTool, "env", key).Output()
		if err != nil {
			t.Fatal(err)
		}
		set += key + "='" + strings.TrimSpace(string(out)) + "' "
	}
	f.write(filepath.Join(f.bin, "fake-go"), fakeGo)
	f.write(filepath.Join(f.bin, "go"), "#!/bin/sh\nif [ -z \"$GOOS\" ] && [ \"$1 $2\" = '-C native' ]; then shift 2; "+
		set+"exec '"+goTool+"' -C '"+module+"' \"$@\"; fi\nexec '"+filepath.Join(f.bin, "fake-go")+"' \"$@\"\n")
	dir := filepath.Join(f.dir, "gh")
	f.write(filepath.Join(f.bin, "gh"), `#!/bin/sh
d='`+dir+`'
case "$1 $2" in
"run list") case " $* " in *" --workflow CI "*) cat "$d/ci.json" ;; *) cat "$d/runs.json" ;; esac ;;
"run view") case " $* " in *" --log-failed "*) cat "$d/log-$5" ;; *) cat "$d/view-$3.json" ;; esac ;;
"api "*) id=${2%/annotations}; id=${id##*/}; if [ -f "$d/ann-$id.json" ]; then cat "$d/ann-$id.json"; else echo '[]'; fi ;;
*) echo "fake gh: unexpected $*" >&2; exit 9 ;;
esac
`)
	for _, name := range []string{"go", "fake-go", "gh"} {
		if err := os.Chmod(filepath.Join(f.bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.write(filepath.Join(f.repo, ".gitignore"), ".code-forge/\n.code-forge-tmp/\nnative/bin/\n/dist/npm/\n")
	f.git(f.repo, "add", "-A")
	f.git(f.repo, "commit", "-q", "-m", "ignore")
	head := b1190Restamp(f)
	f.git(f.repo, "push", "-q", "origin", "main")

	write := func(name string, v any) {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		f.write(filepath.Join(dir, name), string(data))
	}
	all, ci := []map[string]any{}, []map[string]any{}
	for _, r := range runs(f, head) {
		row := map[string]any{"databaseId": r.id, "headSha": head, "event": "push", "headBranch": r.branch,
			"status": r.status, "conclusion": r.conclusion, "name": r.workflow, "workflowName": r.workflow}
		all = append(all, row)
		if r.workflow == "CI" {
			ci = append(ci, row)
		}
		view := map[string]any{"attempt": 1, "jobs": r.jobs}
		for k, v := range row {
			view[k] = v
		}
		write("view-"+strconv.Itoa(r.id)+".json", view)
	}
	write("runs.json", all)
	write("ci.json", ci)
	return f, head
}

// b1419Refused fails the test unless the release stopped at the CI check with this reason, named a
// next step, and left the work tree, the tags and native/bin as they were.
func b1419Refused(t *testing.T, f *fixture, r runResult, head, why string) {
	t.Helper()
	if r.code != 1 || !strings.Contains(r.stderr, "\nFAILED: the CI check of HEAD "+head+" did not pass: "+why) ||
		!strings.Contains(r.stderr, "\nfix: ") || !strings.HasSuffix(r.stderr, "\nrolled back 0 files; nothing was committed or tagged\n") {
		t.Fatalf("exit %d, want 1 with %q and a fix\nstdout %s\nstderr %s", r.code, why, r.stdout, r.stderr)
	}
	if got := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD")); got != head {
		t.Errorf("HEAD moved to %s", got)
	}
	if tag := f.git(f.repo, "tag", "--list", "v0.21.1"); tag != "" {
		t.Errorf("a refused release made the tag %s", tag)
	}
	if text := f.git(f.repo, "status", "--porcelain", "-uall"); text != "" {
		t.Errorf("a refused release changed the work tree:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(f.repo, "native", "bin")); !os.IsNotExist(err) {
		t.Errorf("native/bin was written before the CI check passed: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.env["TMPDIR"], "code-forge-release-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestB1419ReleaseGateTakesMacProof(t *testing.T) {
	f, head := b1419Fixture(t, func(f *fixture, head string) []b1419Run {
		_, run := b1419Accepted(f, head)
		return []b1419Run{run}
	})
	r := b580Run(f, nil, 0, "release", "patch", "--date", date)
	if r.code != 0 {
		t.Fatalf("exit %d\nstdout %s\nstderr %s", r.code, r.stdout, r.stderr)
	}
	want := "ok    ci: 1 macOS job(s) got no runner; accepted local macOS proof " + filepath.Join(f.repo, ".code-forge", "ci-proofs", head+".json") +
		" for " + head[:8] + " (B1345) (release check, HEAD " + head + ")\n"
	if !strings.Contains(r.stdout, "== 4. checks ==\n"+want) {
		t.Errorf("stdout lacks %q:\n%s", want, r.stdout)
	}
	if tag := strings.TrimSpace(f.git(f.repo, "tag", "--list", "v0.21.1")); tag != "v0.21.1" {
		t.Errorf("no tag v0.21.1: %q", tag)
	}
	if left, _ := filepath.Glob(filepath.Join(f.env["TMPDIR"], "code-forge-release-*", "code-forge-native")); len(left) != 0 {
		t.Errorf("the built engine was left: %v", left)
	}
}

// Each case makes one change to what TestB1419ReleaseGateTakesMacProof accepts, so that change is what
// refuses it. The release check gives one reason for the first five: it names the red workflow, not the
// bad proof or the red job. They assert that whole reason, which a run that still goes does not give.
func TestB1419ReleaseGateStillRefuses(t *testing.T) {
	job := func(f *fixture, r *b1419Run, name string) map[string]any {
		for _, j := range r.jobs {
			if j["name"] == name {
				return j
			}
		}
		f.t.Fatalf("no job %q", name)
		return nil
	}
	red := func(head string) string { return "CI for HEAD " + head[:12] + " failed: CI (failure)\nfix: " }
	for _, c := range []struct {
		name   string
		why    func(head string) string
		change func(f *fixture, proof string, run *b1419Run)
	}{
		{"no proof", red, func(f *fixture, proof string, _ *b1419Run) {
			if err := os.Remove(proof); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"changed proof", red, func(f *fixture, proof string, _ *b1419Run) {
			data, err := os.ReadFile(proof)
			if err != nil {
				f.t.Fatal(err)
			}
			f.write(proof, strings.Replace(string(data), "fixture-mac", "another-mac", 1))
		}},
		{"proof of another commit", red, func(f *fixture, proof string, _ *b1419Run) {
			if err := os.Rename(b1419Proof(f, strings.Repeat("a", 40)), proof); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"macOS shard ran and failed", red, func(f *fixture, _ string, run *b1419Run) {
			mac := job(f, run, "go native (macOS stable, shard 2)")
			mac["conclusion"], mac["steps"] = "failure", []any{map[string]any{"name": "go test"}}
		}},
		{"another job is red", red, func(f *fixture, _ string, run *b1419Run) {
			job(f, run, "package")["conclusion"] = "failure"
		}},
		{"only another workflow ran", func(head string) string {
			return "GitHub names no run of the CI workflow for " + head + "\nfix: wait for CI: "
		}, func(_ *fixture, _ string, run *b1419Run) {
			*run = b1419Run{300, "Error triage", "main", "completed", "success", []map[string]any{b1419Job(301, "weekly", "success")}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, head := b1419Fixture(t, func(f *fixture, head string) []b1419Run {
				proof, run := b1419Accepted(f, head)
				c.change(f, proof, &run)
				return []b1419Run{run}
			})
			b1419Refused(t, f, b580Run(f, nil, 0, "release", "patch", "--date", date), head, c.why(head))
		})
	}
}
