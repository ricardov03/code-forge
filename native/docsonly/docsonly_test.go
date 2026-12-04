package docsonly

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsDocsPath(t *testing.T) {
	cases := map[string]bool{
		"README.md":                         true,
		"CHANGELOG.md":                      true,
		"docs/releasing.md":                 true,
		"docs/release-docs.json":            true,
		"docs/examples/marketing-site/a.md": true,
		"docs/img/flow.png":                 true,
		"skill/SKILL.md":                    true,
		"skill/references/code.md":          true,
		"skill/templates/plan.md":           true,
		"docs/reference/commands.md":        false, // generated, checked by CI
		"docs/reference/commands.json":      false,
		"docs/testdata/case.md":             false,
		"native/cmd/x/testdata/case.md":     false,
		"test/fixtures/a.md":                false,
		"native/README.md":                  false, // Go embeds .md files under native/
		"native/review/lenses/core.md":      false,
		"native/x.go":                       false,
		"skill/scripts/forge":               false,
		"skill/scripts/notes.md":            false,
		"skill/plugin.json":                 false,
		"package.json":                      false,
		"npm-shrinkwrap.json":               false,
		".github/workflows/ci.yml":          false,
		".github/README.md":                 false,
		"scripts/release.sh":                false,
		"scripts/notes.md":                  false,
		"examples/a.md":                     false,
		"schema/code-forge.schema.json":     false,
		"LICENSE":                           false,
		"docs/../native/x.go":               false,
		"":                                  false,
	}
	for p, want := range cases {
		if got := IsDocsPath(p); got != want {
			t.Errorf("IsDocsPath(%q) = %v, want %v", p, got, want)
		}
	}
}

// findRepo is a real git repository with a chain of commits; each step writes files.
type findRepo struct {
	t   *testing.T
	dir string
}

func newFindRepo(t *testing.T) *findRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	r := &findRepo{t: t, dir: t.TempDir()}
	r.run("init", "-q", "-b", "main")
	return r
}

func (r *findRepo) run(args ...string) string {
	r.t.Helper()
	out, err := r.git(args...)
	if err != nil {
		r.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func (r *findRepo) git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return string(out), errors.New(strings.TrimSpace(string(ee.Stderr)) + " " + err.Error())
		}
	}
	return string(out), err
}

func (r *findRepo) commit(files ...string) string {
	r.t.Helper()
	for _, f := range files {
		p := filepath.Join(r.dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		old, _ := os.ReadFile(p)
		if err := os.WriteFile(p, append(old, 'x'), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.run("add", "-A")
	r.run("commit", "-q", "--allow-empty", "-m", "c")
	return strings.TrimSpace(r.run("rev-parse", "HEAD"))
}

func probeOf(states map[string]State, calls *[]string) Probe {
	return func(sha string) (State, string, error) {
		*calls = append(*calls, sha)
		st := states[sha]
		if st == Red {
			return Red, "run completed with conclusion failure", nil
		}
		return st, "no CI run", nil
	}
}

// FindChecked runs the checker on what Find accepted, and a failing check refuses.
func TestFindCheckedRunsTheDocsChecks(t *testing.T) {
	var calls []string
	r := newFindRepo(t)
	base := r.commit("native/x.go")
	clean := r.commit("docs/a.md")
	got := FindChecked(r.git, probeOf(map[string]State{base: Green}, &calls), clean, NamesCheck)
	if got.Base != base || got.Refusal != "" {
		t.Fatalf("clean docs: got %+v", got)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "docs", "a.md"), []byte("for "+"finance"+"360\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := r.commit()
	got = FindChecked(r.git, probeOf(map[string]State{base: Green}, &calls), bad, NamesCheck)
	if got.Base != "" || got.Refusal != "a docs check CI runs fails: docs/a.md names a project code-forge never names (B690b no-project-names sweep)" {
		t.Fatalf("banned name: got %+v", got)
	}
	var seen []string
	got = FindChecked(r.git, probeOf(map[string]State{base: Green}, &calls), r.commit("native/y.go"), func(_ Git, _, _ string, files []string) string {
		seen = files
		return ""
	})
	if got.Base != "" || seen != nil {
		t.Fatalf("a non-docs refusal ran the checker: got %+v, checker saw %v", got, seen)
	}
}

func TestFindDocsOnlyOnGreenBase(t *testing.T) {
	r := newFindRepo(t)
	r.commit("native/x.go")
	base := r.commit("native/y.go")
	r.commit("docs/a.md", "README.md")
	head := r.commit("CHANGELOG.md", "docs/a.md")
	var calls []string
	got := Find(r.git, probeOf(map[string]State{base: Green}, &calls), head)
	if got.Base != base || got.Commits != 2 || strings.Join(got.Files, ",") != "CHANGELOG.md,README.md,docs/a.md" || got.Refusal != "" {
		t.Fatalf("got %+v, want base %s, 2 commits, CHANGELOG.md,README.md,docs/a.md", got, base)
	}
	if len(calls) != 2 {
		t.Fatalf("probed %v, want the two parents only", calls)
	}
	note := got.Note("HEAD " + head)
	if note != "CI for HEAD "+head+": docs-only since green base "+base+" (2 commit(s), CI green on the base): CHANGELOG.md, README.md, docs/a.md" {
		t.Fatalf("note %q", note)
	}
}

func TestFindRefusals(t *testing.T) {
	t.Run("code file", func(t *testing.T) {
		r := newFindRepo(t)
		r.commit("native/x.go")
		base := r.commit("docs/a.md")
		code := r.commit("native/x.go")
		head := r.commit("docs/a.md")
		var calls []string
		got := Find(r.git, probeOf(map[string]State{base: Green}, &calls), head)
		if got.Base != "" || got.Refusal != "commit "+code[:12]+" changes native/x.go, which is not a docs file" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("md in testdata", func(t *testing.T) {
		r := newFindRepo(t)
		base := r.commit("native/x.go")
		head := r.commit("docs/a.md", "native/p/testdata/case.md")
		var calls []string
		got := Find(r.git, probeOf(map[string]State{base: Green}, &calls), head)
		if got.Base != "" || got.Refusal != "commit "+head[:12]+" changes native/p/testdata/case.md, which is not a docs file" || len(calls) != 0 {
			t.Fatalf("got %+v calls %v", got, calls)
		}
	})
	t.Run("red base", func(t *testing.T) {
		r := newFindRepo(t)
		r.commit("native/x.go")
		base := r.commit("native/y.go")
		head := r.commit("docs/a.md")
		var calls []string
		got := Find(r.git, probeOf(map[string]State{base: Red}, &calls), head)
		if got.Base != "" || got.Refusal != "the nearest checked base "+base[:12]+" is red (run completed with conclusion failure)" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("red docs commit before a green base", func(t *testing.T) {
		r := newFindRepo(t)
		r.commit("native/x.go")
		base := r.commit("native/y.go")
		mid := r.commit("docs/a.md")
		head := r.commit("docs/b.md")
		var calls []string
		got := Find(r.git, probeOf(map[string]State{base: Green, mid: Red}, &calls), head)
		if got.Base != "" || !strings.Contains(got.Refusal, mid[:12]+" is red") {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("root reached", func(t *testing.T) {
		r := newFindRepo(t)
		root := r.commit("docs/a.md")
		head := r.commit("docs/a.md")
		var calls []string
		got := Find(r.git, probeOf(map[string]State{}, &calls), head)
		if got.Base != "" || got.Refusal != "reached the first commit "+root[:12]+" with no green CI run" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("gh error", func(t *testing.T) {
		r := newFindRepo(t)
		base := r.commit("native/x.go")
		head := r.commit("docs/a.md")
		got := Find(r.git, func(string) (State, string, error) { return None, "", errors.New("gh: offline\nmore") }, head)
		if got.Base != "" || got.Refusal != "cannot read CI runs for "+base[:12]+": gh: offline" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("too deep", func(t *testing.T) {
		r := newFindRepo(t)
		r.commit("native/x.go")
		head := ""
		for i := 0; i < MaxDepth+1; i++ {
			head = r.commit("docs/a.md")
		}
		var calls []string
		got := Find(r.git, probeOf(map[string]State{}, &calls), head)
		if got.Base != "" || got.Refusal != "no green CI run within 20 commits" || len(calls) != MaxDepth {
			t.Fatalf("got %+v after %d probes", got, len(calls))
		}
	})
}
