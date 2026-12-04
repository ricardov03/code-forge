package releasecheck

// B1190: DocsChecks runs the docs checks CI runs on a docs-only range before any gate accepts it:
// the B690b no-project-names sweep and, for CHANGELOG.md, the B785 [Unreleased] shape and the
// B516 rule (no line added under a released version).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const b1190Log = "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- New thing (B2).\n\n## [0.1.0] — 2026-01-01\n\n### Added\n\n- First (B1).\n"

// b1190Write commits files with exact contents and returns the new HEAD.
func (r b1190Repo) write(files map[string]string) string {
	r.t.Helper()
	for name, body := range files {
		p := filepath.Join(r.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

func (r b1190Repo) gitFn() func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.dir
		out, err := cmd.Output()
		return string(out), err
	}
}

func TestB1190DocsChecks(t *testing.T) {
	banned := "Condo" + "mera"
	cases := []struct {
		name  string
		files map[string]string
		want  string // "" passes; else a prefix of the failure
	}{
		{"clean docs and changelog", map[string]string{"docs/a.md": "# A\n", "CHANGELOG.md": strings.Replace(b1190Log, "- New thing (B2).\n", "- New thing (B2).\n- Other (B3).\n", 1)}, ""},
		{"banned name in docs", map[string]string{"docs/a.md": "for " + banned + "\n"}, "docs/a.md names a project code-forge never names"},
		{"banned name in skill", map[string]string{"skill/SKILL.md": banned + "\n"}, "skill/SKILL.md names a project"},
		{"banned name in the private design note", map[string]string{"docs/design/notes.md": banned + "\n"}, ""},
		{"repeated kind", map[string]string{"CHANGELOG.md": strings.Replace(b1190Log, "\n## [0.1.0]", "### Added\n\n- Again (B3).\n\n## [0.1.0]", 1)}, `CHANGELOG.md line 8: "### Added" repeats`},
		{"entry before a heading", map[string]string{"CHANGELOG.md": strings.Replace(b1190Log, "## [Unreleased]\n", "## [Unreleased]\n\n- Loose (B3).\n", 1)}, "CHANGELOG.md line 5: an entry of"},
		{"line under a released version", map[string]string{"CHANGELOG.md": b1190Log + "- Late (B3).\n"}, "CHANGELOG.md line 14 was added under a released version"},
		{"emptied unreleased is fine", map[string]string{"CHANGELOG.md": strings.Replace(b1190Log, "\n### Added\n\n- New thing (B2).\n", "", 1)}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := b1190Repo{t: t, dir: t.TempDir()}
			r.git("init", "-q", "-b", "main")
			base := r.write(map[string]string{"CHANGELOG.md": b1190Log, "docs/a.md": "# A\n", "skill/SKILL.md": "skill\n", "docs/design/notes.md": "n\n"})
			head := r.write(c.files)
			files := []string{}
			for f := range c.files {
				files = append(files, f)
			}
			got := DocsChecks(r.gitFn(), base, head, files)
			if (c.want == "") != (got == "") || !strings.HasPrefix(got, c.want) {
				t.Fatalf("DocsChecks = %q, want prefix %q", got, c.want)
			}
		})
	}
}
