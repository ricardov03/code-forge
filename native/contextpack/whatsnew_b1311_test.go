package contextpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testexec"
	"github.com/ricardov03/code-forge/native/whatsnew"
)

func b1311Write(t *testing.T, root, name, text string) string {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func b1311Pack(t *testing.T, root string, cfg map[string]any) Result {
	t.Helper()
	r, err := Assemble(root, "b1311-run", "B1311", ledger.Object{}, cfg, "", "code-forge", "1.4.0")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestB1311PackHasWhatsNew(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b1311Write(t, root, "rules.md", "project rule\n")
	b1311Write(t, root, "lessons.md", "project lesson\n")
	cfg := map[string]any{"context": map[string]any{"rules": []any{"rules.md"}, "lessons": "lessons.md"}}
	for _, tc := range []struct{ first, heading string }{
		{"# what's new in code-forge 1.3.0 → 1.4.0", "## what's new in code-forge 1.3.0 → 1.4.0"},
		{"# what's new in code-forge unknown → 1.4.0", "## what's new in code-forge unknown → 1.4.0"},
		{"unrecognized first line", "## what's new in code-forge"},
	} {
		t.Run(tc.first, func(t *testing.T) {
			b1311Write(t, root, ".code-forge/whats-new.md", tc.first+"\ncommands: code-forge lane ready\nflags: --json\n")
			got := b1311Pack(t, root, cfg).Text
			body := "commands: code-forge lane ready\nflags: --json\n"
			if tc.first == "unrecognized first line" {
				body = tc.first + "\n" + body
			}
			want := "## rules: rules.md\nproject rule\n## lessons: lessons.md\nproject lesson\n" + tc.heading + "\n" + body
			if !strings.HasSuffix(got, want) || strings.Count(got, "## what's new in code-forge") != 1 {
				t.Fatalf("pack must end with rules, lessons and one exact what's-new section:\n%s", got)
			}
		})
	}
	t.Run("linked worktree reads main checkout", func(t *testing.T) {
		git := func(args ...string) {
			t.Helper()
			cmd := testexec.Command(t, "git", args...)
			cmd.Dir, cmd.Env = root, gitx.ChildEnv()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		git("init", "-q")
		git("-c", "user.name=B1311", "-c", "user.email=b1311@example.invalid", "-c", "core.hooksPath=/dev/null", "commit", "--allow-empty", "-qm", "fixture")
		linked := filepath.Join(t.TempDir(), "linked")
		git("worktree", "add", "--detach", linked, "HEAD")
		b1311Write(t, root, ".code-forge/whats-new.md", "# what's new in code-forge 1.3.0 → 1.4.0\nmain checkout sentinel\n")
		b1311Write(t, linked, ".code-forge/whats-new.md", "# what's new in code-forge 0.0.0 → 0.0.1\nwrong worktree sentinel\n")
		got := b1311Pack(t, linked, nil).Text
		if !strings.HasSuffix(got, "## what's new in code-forge 1.3.0 → 1.4.0\nmain checkout sentinel\n") || strings.Contains(got, "wrong worktree sentinel") {
			t.Fatalf("linked pack must use main checkout notes:\n%s", got)
		}
	})
}

func TestB1311PackKeepsUnrecognizedFirstLine(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct{ first, heading, body string }{
		{"unrecognized first line", "## what's new in code-forge", "unrecognized first line\nchanged command\n"},
		{"# what's new in code-forge 1.3.0 → 1.4.0", "## what's new in code-forge 1.3.0 → 1.4.0", "changed command\n"},
	} {
		t.Run(tc.first, func(t *testing.T) {
			b1311Write(t, root, ".code-forge/whats-new.md", tc.first+"\nchanged command\n")
			got := b1311Pack(t, root, nil).Text
			_, body, found := strings.Cut(got, tc.heading+"\n")
			if !found || body != tc.body {
				t.Fatalf("what's-new section body under %q = %q, want %q", tc.heading, body, tc.body)
			}
		})
	}
}

func TestB1311PackUnchangedWithoutFile(t *testing.T) {
	root := t.TempDir()
	before := b1311Pack(t, root, nil)
	for _, text := range []string{"", " \n\t\n"} {
		b1311Write(t, root, ".code-forge/whats-new.md", text)
		after := b1311Pack(t, root, nil)
		if after.Text != before.Text || after.SHA256 != before.SHA256 || after.Lines != before.Lines || after.Tokens != before.Tokens || after.Cut != before.Cut {
			t.Fatalf("empty notes changed pack bytes or metadata: before=%+v after=%+v", before, after)
		}
	}
}

func TestB1311PackWhatsNewCap(t *testing.T) {
	root := t.TempDir()
	heading := "## what's new in code-forge 1.3.0 → 1.4.0\n"
	for _, body := range []string{strings.Repeat("- new flag\n", 100), strings.Repeat("界", 3000)} {
		path := b1311Write(t, root, ".code-forge/whats-new.md", "# what's new in code-forge 1.3.0 → 1.4.0\n"+body)
		got := b1311Pack(t, root, nil).Text
		_, section, found := strings.Cut(got, heading)
		section = strings.TrimSuffix(section, "\n")
		lines := len(strings.Split(section, "\n"))
		t.Logf("what's-new body bytes=%d lines=%d", len(section), lines)
		if !found || len(section) > 6144 || lines > 60 || !utf8.ValidString(section) || !strings.HasSuffix(section, "full notes: "+path) || section != whatsnew.Cap(body, path) {
			t.Fatalf("pack must carry exact capped body with absolute pointer: bytes=%d lines=%d section=%q", len(section), lines, section)
		}
	}
	// The digest's own cap does not bypass the whole pack's line budget.
	baseline := b1311Pack(t, t.TempDir(), nil)
	limit := baseline.Lines + 8
	cfg := map[string]any{"context": map[string]any{"max_lines": float64(limit)}}
	b1311Write(t, root, ".code-forge/whats-new.md", "# what's new in code-forge 1.3.0 → 1.4.0\n"+strings.Repeat("- changed\n", 40))
	r := b1311Pack(t, root, cfg)
	if r.Lines > limit || r.Cut == 0 || !strings.Contains(r.Text, heading) || !strings.Contains(r.Text, "[cut: ") {
		t.Fatalf("what's-new must count toward pack budget %d: lines=%d cut=%d\n%s", limit, r.Lines, r.Cut, r.Text)
	}
}
