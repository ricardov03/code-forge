package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// B1190 tests: the land CI gate (land.require_ci: github) and the block open
// base check accept a sha with no CI run of its own when every commit since
// the nearest green ancestor changes docs files only. gh is a fake on PATH
// that answers `run list --commit <sha>` from $dir/runs-<sha>.json ([] when
// that file is missing); git runs for real in a temp repository.

func b1190FakeGh(t *testing.T, runs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + closeCommand([]string{filepath.Join(dir, "calls")}) + "\n" +
		"sha=''; prev=''\nfor a in \"$@\"; do [ \"$prev\" = --commit ] && sha=$a; prev=$a; done\n" +
		"case \"$1 $2\" in\n" +
		"  'run list') f=" + closeCommand([]string{dir}) + "/runs-$sha.json; if [ -f \"$f\" ]; then cat \"$f\"; else echo '[]'; fi ;;\n" +
		"  'run view') echo '{\"jobs\":[]}' ;;\n" +
		"  *) echo \"fake gh: unexpected $*\" >&2; exit 9 ;;\n" +
		"esac\n"
	landWrite(t, filepath.Join(dir, "gh"), script)
	if err := os.Chmod(filepath.Join(dir, "gh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for sha, body := range runs {
		landWrite(t, filepath.Join(dir, "runs-"+sha+".json"), body)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return dir
}

type b1190Repo struct {
	t   *testing.T
	dir string
}

func newB1190Repo(t *testing.T) *b1190Repo {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	r := &b1190Repo{t: t, dir: t.TempDir()}
	for k, v := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull,
		"GIT_AUTHOR_NAME": "T", "GIT_AUTHOR_EMAIL": "t@example.invalid", "GIT_COMMITTER_NAME": "T", "GIT_COMMITTER_EMAIL": "t@example.invalid"} {
		t.Setenv(k, v)
	}
	_ = gitPath
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *b1190Repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *b1190Repo) commit(file string) string {
	r.t.Helper()
	p := filepath.Join(r.dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	old, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(old, 'x'), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

const b1190Green = `[{"databaseId":7,"status":"completed","conclusion":"success","name":"CI","event":"push"}]`
const b1190Red = `[{"databaseId":8,"status":"completed","conclusion":"failure","name":"CI","event":"push"}]`

var b1190Cfg = map[string]any{"land": map[string]any{"require_ci": "github", "ci_wait": "0"}}

func TestB1190LandGateDocsOnlyOnGreenBase(t *testing.T) {
	r := newB1190Repo(t)
	r.commit("native/x.go")
	base := r.commit("native/y.go")
	r.commit("docs/a.md")
	tip := r.commit("README.md")
	b1190FakeGh(t, map[string]string{base: b1190Green})
	notes, refusal, next := landCIGate(b1190Cfg, r.dir, "B9", tip, "main", "", io.Discard)
	want := "ci: CI for tip " + landCIShort(tip) + ": docs-only since green base " + base + " (2 commit(s), CI green on the base): README.md, docs/a.md"
	if refusal != "" || next != "" || len(notes) != 1 || notes[0] != want {
		t.Fatalf("notes=%q refusal=%q next=%q, want %q", notes, refusal, next, want)
	}
}

func TestB1190LandGateDocsOnlyWhileTipRuns(t *testing.T) {
	r := newB1190Repo(t)
	base := r.commit("native/x.go")
	tip := r.commit("skill/SKILL.md")
	b1190FakeGh(t, map[string]string{base: b1190Green, tip: `[{"databaseId":9,"status":"in_progress","conclusion":"","name":"CI","event":"push"}]`})
	notes, refusal, _ := landCIGate(b1190Cfg, r.dir, "B9", tip, "main", "", io.Discard)
	if refusal != "" || len(notes) != 1 || !strings.Contains(notes[0], "docs-only since green base "+base+" (1 commit(s), CI green on the base): skill/SKILL.md") {
		t.Fatalf("notes=%q refusal=%q", notes, refusal)
	}
}

func TestB1190LandGateRefusals(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		base  string
	}{
		{"code file", []string{"docs/a.md", "native/x.go"}, b1190Green},
		{"md in testdata", []string{"native/p/testdata/case.md"}, b1190Green},
		{"red base", []string{"docs/a.md"}, b1190Red},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newB1190Repo(t)
			r.commit("native/x.go")
			base := r.commit("native/y.go")
			tip := ""
			for _, f := range c.files {
				tip = r.commit(f)
			}
			gh := b1190FakeGh(t, map[string]string{base: c.base})
			notes, refusal, _ := landCIGate(b1190Cfg, r.dir, "B9", tip, "main", "", io.Discard)
			// the old rule: a tip with no run is pushed to a CI branch (pr
			// list first, which the fake refuses), never landed
			if len(notes) != 0 || !strings.HasPrefix(refusal, "cannot list the CI pull requests of block B9") {
				t.Fatalf("notes=%q refusal=%q, want the old no-run path", notes, refusal)
			}
			if calls := strings.Join(landCICalls(t, gh), "\n"); !strings.Contains(calls, "pr list") {
				t.Fatalf("gh calls %q, want the CI branch push of the old rule", calls)
			}
		})
	}
}

// A docs-only tip that adds an excluded project name fails the B690b sweep CI runs, so the gate
// keeps the old rule; the same tip without the name lands.
func TestB1190LandGateDocsCheckFails(t *testing.T) {
	for _, c := range []struct {
		name, text string
		lands      bool
	}{{"banned name", "see " + "condo" + "mera\n", false}, {"clean", "see the guide\n", true}} {
		t.Run(c.name, func(t *testing.T) {
			r := newB1190Repo(t)
			base := r.commit("native/x.go")
			landWrite(t, filepath.Join(r.dir, "docs", "a.md"), c.text)
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "docs")
			tip := r.git("rev-parse", "HEAD")
			gh := b1190FakeGh(t, map[string]string{base: b1190Green})
			notes, refusal, _ := landCIGate(b1190Cfg, r.dir, "B9", tip, "main", "", io.Discard)
			if c.lands {
				if refusal != "" || len(notes) != 1 || !strings.Contains(notes[0], "docs-only since green base "+base) {
					t.Fatalf("notes=%q refusal=%q, want the docs-only land", notes, refusal)
				}
				return
			}
			if len(notes) != 0 || !strings.HasPrefix(refusal, "cannot list the CI pull requests of block B9") {
				t.Fatalf("notes=%q refusal=%q, want the old no-run path", notes, refusal)
			}
			if calls := strings.Join(landCICalls(t, gh), "\n"); !strings.Contains(calls, "pr list") {
				t.Fatalf("gh calls %q, want the CI branch push of the old rule", calls)
			}
		})
	}
}

// A red tip stays red even when it is docs-only on a green base.
func TestB1190LandGateRedDocsTipRefused(t *testing.T) {
	r := newB1190Repo(t)
	base := r.commit("native/x.go")
	tip := r.commit("docs/a.md")
	b1190FakeGh(t, map[string]string{base: b1190Green, tip: b1190Red})
	notes, refusal, _ := landCIGate(b1190Cfg, r.dir, "B9", tip, "main", "", io.Discard)
	if len(notes) != 0 || !strings.HasPrefix(refusal, "tip "+landCIShort(tip)+" CI is red") {
		t.Fatalf("notes=%q refusal=%q", notes, refusal)
	}
}

func TestB1190OpenBaseDocsOnly(t *testing.T) {
	r := newB1190Repo(t)
	green := r.commit("native/x.go")
	base := r.commit("docs/guide.md")
	b1190FakeGh(t, map[string]string{green: b1190Green})
	var warn strings.Builder
	if err := openBaseCICheck(b1190Cfg, r.dir, &warn)(base); err != nil {
		t.Fatalf("err=%v, want the docs-only base accepted", err)
	}
	if want := "ci: CI for base " + landCIShort(base) + ": docs-only since green base " + green + " (1 commit(s), CI green on the base): docs/guide.md\n"; warn.String() != want {
		t.Fatalf("printed %q, want %q", warn.String(), want)
	}
	code := r.commit("scripts/x.sh")
	if err := openBaseCICheck(b1190Cfg, r.dir, &warn)(code); err == nil || !strings.Contains(err.Error(), "has no CI run") {
		t.Fatalf("err=%v, want the no-run refusal for a code base", err)
	}
}
