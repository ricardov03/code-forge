package releasecheck

// B1190: `release check` reports the ci check ready for a HEAD with no CI run of its own when every
// commit since the nearest green ancestor changes docs files only.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type b1190Repo struct {
	t   *testing.T
	dir string
}

func (r b1190Repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r b1190Repo) commit(file string) string {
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

// b1190CI runs Run with git for real and a gh that answers from states (sha -> conclusion).
func b1190CI(t *testing.T, dir string, states map[string]string) Check {
	t.Helper()
	r := Run(dir, func(d string, timeout time.Duration, argv ...string) Exec {
		if argv[0] != "gh" {
			return DefaultRunner(d, timeout, argv...)
		}
		sha := ""
		for i, a := range argv {
			if a == "--commit" && i+1 < len(argv) {
				sha = argv[i+1]
			}
		}
		switch states[sha] {
		case "":
			return Exec{Stdout: "[]\n"}
		case "running":
			return Exec{Stdout: fmt.Sprintf(`[{"headSha":%q,"status":"in_progress","conclusion":"","name":"CI"}]`, sha)}
		default:
			return Exec{Stdout: fmt.Sprintf(`[{"headSha":%q,"status":"completed","conclusion":%q,"name":"CI"}]`, sha, states[sha])}
		}
	})
	for _, c := range r.Checks {
		if c.Name == "ci" {
			return c
		}
	}
	t.Fatalf("no ci check: %+v", r)
	return Check{}
}

func TestB1190ReleaseCheckDocsOnly(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	r := b1190Repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.commit("native/x.go")
	base := r.commit("native/y.go")
	r.commit("docs/a.md")
	head := r.commit("README.md")

	t.Run("docs-only on a green base", func(t *testing.T) {
		c := b1190CI(t, r.dir, map[string]string{base: "success"})
		want := "CI for HEAD " + head[:12] + ": docs-only since green base " + base + " (2 commit(s), CI green on the base): README.md, docs/a.md"
		if c.Status != OK || c.Detail != want {
			t.Fatalf("got %+v, want OK %q", c, want)
		}
	})
	t.Run("docs-only while HEAD still runs", func(t *testing.T) {
		c := b1190CI(t, r.dir, map[string]string{base: "success", head: "running"})
		if c.Status != OK || !strings.Contains(c.Detail, "docs-only since green base "+base) {
			t.Fatalf("got %+v", c)
		}
	})
	t.Run("red HEAD stays red", func(t *testing.T) {
		c := b1190CI(t, r.dir, map[string]string{base: "success", head: "failure"})
		if c.Status != Fail || !strings.Contains(c.Detail, "failed: CI (failure)") {
			t.Fatalf("got %+v", c)
		}
	})
	t.Run("red base", func(t *testing.T) {
		c := b1190CI(t, r.dir, map[string]string{base: "failure"})
		if c.Status != Fail || c.Detail != "no CI run for HEAD "+head[:12] {
			t.Fatalf("got %+v", c)
		}
	})

	t.Run("code file on top", func(t *testing.T) {
		code := r.commit("scripts/release.sh")
		top := r.commit("docs/b.md")
		c := b1190CI(t, r.dir, map[string]string{base: "success"})
		if c.Status != Fail || c.Detail != "no CI run for HEAD "+top[:12] {
			t.Fatalf("got %+v (code commit %s)", c, code)
		}
		// the code commit itself green: the docs commit on it passes again
		c = b1190CI(t, r.dir, map[string]string{code: "success"})
		if c.Status != OK || !strings.Contains(c.Detail, "docs-only since green base "+code+" (1 commit(s), CI green on the base): docs/b.md") {
			t.Fatalf("got %+v", c)
		}
	})
}
