package session

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testexec"
	"github.com/ricardov03/code-forge/native/testslot"
)

// B1415: the coder after a stopped coder is told which files it changed. The
// Exec seam plays each session on a temp git repository: no CLI, no model.

const (
	b1415Busy    = `{"is_error":true,"api_error_status":529,"result":"overloaded"}`
	b1415Limited = `{"is_error":true,"api_error_status":429,"result":"rate limited"}`
	b1415Prompt  = "code this\n"
)

func b1415Git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := testexec.Command(t, "git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func b1415Write(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func b1415Remove(t *testing.T, repo, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(repo, name)); err != nil {
		t.Fatal(err)
	}
}

// b1415Session is one played session: what it does in the tree, then its answer.
type b1415Session struct {
	do     func(repo string)
	stdout string // "" = it finishes its work
}

type b1415Seen struct{ path, prompt string }

type b1415Got struct {
	seen   []b1415Seen
	rows   []ledger.Object
	stderr string
	opts   Opts
}

// b1415Setup is a coder (claude, then grok) in a repository with some files
// that were already changed before it starts.
func b1415Setup(t *testing.T) (Opts, string) {
	t.Helper()
	b1394Probe(t, func() testslot.Resources { return testslot.Resources{} })
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	o, dir := testSetup(t)
	b1415Write(t, dir, map[string]string{"brief.md": b1415Prompt})
	repo := filepath.Join(dir, "repo")
	b1415Write(t, repo, map[string]string{".gitignore": "*.log\n", "a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "dirty.go": "d\n", "dirty2.go": "d\n", "sub/x.go": "x\n"})
	b1415Git(t, repo, "init", "-q")
	b1415Git(t, repo, "add", ".")
	b1415Git(t, repo, "commit", "-qm", "base")
	b1415Write(t, repo, map[string]string{"dirty.go": "owner\n", "dirty2.go": "owner\n", "notes.txt": "owner\n"})
	o.Role, o.Cwd = "coder", repo
	return o, repo
}

func b1415Play(t *testing.T, o Opts, sessions ...b1415Session) b1415Got {
	t.Helper()
	got := b1415Got{opts: o}
	var errText strings.Builder
	deps := Deps{Stderr: &errText, Sleep: func(float64) {}, Random: func() float64 { return 0.5 },
		WriteRow: func(row ledger.Object) error { got.rows = append(got.rows, row); return nil },
		Exec: func(e execOpts) execResult {
			n := len(got.seen)
			if n >= len(sessions) {
				t.Fatalf("session %d was not expected: %v", n, e.Argv)
			}
			path := e.Argv[len(e.Argv)-1]
			for i, a := range e.Argv {
				if a == "--prompt-file" {
					path = e.Argv[i+1]
				}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				data = e.Input
			}
			got.seen = append(got.seen, b1415Seen{path, string(data)})
			if path != o.PromptPath && err == nil {
				if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 || !strings.HasPrefix(path, o.RunRoot+string(filepath.Separator)) {
					t.Errorf("added prompt %s: %v %v", path, st, err)
				}
			}
			s := sessions[n]
			if s.do != nil {
				s.do(o.Cwd)
			}
			if s.stdout != "" {
				return execResult{Code: float64(1), Stdout: s.stdout}
			}
			return execResult{OK: true, Code: float64(0), Stdout: `{"text":"plain answer"}`}
		}}
	res, err := Spawn(o, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.seen) != len(sessions) || len(got.rows) != len(sessions) {
		t.Fatalf("%d sessions, %d rows, want %d: %v", len(got.seen), len(got.rows), len(sessions), res)
	}
	got.stderr = errText.String()
	return got
}

// b1415Named is the list of files a prompt names after its own text.
func b1415Named(t *testing.T, original, prompt string) []string {
	t.Helper()
	if !strings.HasPrefix(prompt, original) {
		t.Fatalf("the prompt does not start with its own text: %q", prompt)
	}
	var names []string
	for _, line := range strings.Split(strings.TrimPrefix(prompt, original), "\n") {
		if quoted, ok := strings.CutPrefix(line, "- "); ok {
			name, err := strconv.Unquote(quoted)
			if err != nil {
				t.Fatalf("a file name is not quoted: %q", line)
			}
			names = append(names, name)
		}
	}
	return names
}

func b1415Row(row ledger.Object) []string {
	list, _ := row.Get("leftover_files").([]any)
	var names []string
	for _, v := range list {
		names = append(names, v.(string))
	}
	return names
}

func (g b1415Got) told(t *testing.T, n int, original string, want ...string) {
	t.Helper()
	if names := b1415Named(t, original, g.seen[n].prompt); !reflect.DeepEqual(names, want) {
		t.Errorf("session %d is told %q, want %q", n, names, want)
	}
	if names := b1415Row(g.rows[n]); !reflect.DeepEqual(names, want) {
		t.Errorf("row %d records %q, want %q", n, names, want)
	}
	if want == nil && (g.seen[n].prompt != original || g.rows[n].Get("leftover_files") != nil || g.rows[n].Get("leftover_more") != nil) {
		t.Errorf("session %d changed: prompt %q row %v", n, g.seen[n].prompt, g.rows[n])
	}
}

func TestB1415NextRouteToldOfEdits(t *testing.T) {
	odd := "new\n- \"fake.go\".go"
	edit := func(repo string) {
		b1415Write(t, repo, map[string]string{"a.go": "half\n", "dirty.go": "owner and coder\n", "pkg/new.go": "n\n", odd: "o\n", "build.log": "ignored\n", ".code-forge/tmp/x": "s\n"})
		b1415Remove(t, repo, "b.go")
		b1415Write(t, repo, map[string]string{"c.go": "committed\n"})
		b1415Git(t, repo, "commit", "-qm", "half", "--", "c.go")
	}
	want := []string{"a.go", "b.go", "c.go", "dirty.go", odd, "pkg/new.go"}

	t.Run("prompt file, started in a subfolder", func(t *testing.T) {
		o, repo := b1415Setup(t)
		o.Cwd = filepath.Join(repo, "sub")
		g := b1415Play(t, o, b1415Session{do: func(string) { edit(repo) }, stdout: b1415Busy}, b1415Session{})
		g.told(t, 0, b1415Prompt)
		g.told(t, 1, b1415Prompt, want...)
		if g.stderr == "" || strings.Contains(g.stderr, "git") {
			t.Errorf("stderr %q", g.stderr)
		}
	})
	t.Run("block prompt text on codex", func(t *testing.T) {
		o, _ := b1415Setup(t)
		o.Cfg["levels"].(map[string]any)["L1"].(map[string]any)["fallback"] = []any{map[string]any{"provider": "openai", "model": "gpt-x"}}
		text := "block text without a last newline"
		o.CoderPrompt = &text
		g := b1415Play(t, o, b1415Session{do: edit, stdout: b1415Busy}, b1415Session{})
		g.told(t, 0, text)
		g.told(t, 1, text, want...)
	})
	t.Run("every stopped session, a retry too", func(t *testing.T) {
		o, _ := b1415Setup(t)
		g := b1415Play(t, o,
			b1415Session{do: func(repo string) { b1415Write(t, repo, map[string]string{"b.go": "1\n"}) }, stdout: b1415Limited},
			b1415Session{do: func(repo string) { b1415Write(t, repo, map[string]string{"a.go": "2\n"}) }, stdout: b1415Busy},
			b1415Session{stdout: b1415Limited},
			b1415Session{})
		g.told(t, 0, b1415Prompt)
		g.told(t, 1, b1415Prompt, "b.go")
		g.told(t, 2, b1415Prompt, "a.go", "b.go")
		g.told(t, 3, b1415Prompt, "a.go", "b.go")
		if g.seen[2].prompt != g.seen[3].prompt {
			t.Errorf("the note is not the same: %q then %q", g.seen[2].prompt, g.seen[3].prompt)
		}
	})
	t.Run("first commit of a repository", func(t *testing.T) {
		o, repo := b1415Setup(t)
		o.Cwd = filepath.Join(filepath.Dir(repo), "empty")
		b1415Write(t, o.Cwd, map[string]string{"old.go": "o\n"})
		b1415Git(t, o.Cwd, "init", "-q")
		g := b1415Play(t, o, b1415Session{do: func(repo string) {
			b1415Write(t, repo, map[string]string{"one.go": "1\n"})
			b1415Git(t, repo, "add", "one.go")
			b1415Git(t, repo, "commit", "-qm", "one")
		}, stdout: b1415Busy}, b1415Session{})
		g.told(t, 1, b1415Prompt, "one.go")
	})
	t.Run("a long list is cut", func(t *testing.T) {
		o, _ := b1415Setup(t)
		g := b1415Play(t, o, b1415Session{do: func(repo string) {
			files := map[string]string{}
			for i := range 60 {
				files[fmt.Sprintf("many/%02d.go", i)] = "m\n"
			}
			b1415Write(t, repo, files)
		}, stdout: b1415Busy}, b1415Session{})
		names := b1415Named(t, b1415Prompt, g.seen[1].prompt)
		if len(names) != 50 || names[49] != "many/49.go" || !reflect.DeepEqual(names, b1415Row(g.rows[1])) {
			t.Errorf("named %q, row %v", names, g.rows[1])
		}
		if g.rows[1].Get("leftover_more") != float64(10) || !strings.Contains(g.seen[1].prompt, "10 more") {
			t.Errorf("the rest is not counted: %v %q", g.rows[1].Get("leftover_more"), g.seen[1].prompt)
		}
	})
}

func TestB1415NoNewEditsNoNote(t *testing.T) {
	for name, do := range map[string]func(repo string){
		"nothing":            nil,
		"only an ignored":    func(repo string) { b1415Write(t, repo, map[string]string{"build.log": "x\n"}) },
		"same text again":    func(repo string) { b1415Write(t, repo, map[string]string{"dirty.go": "owner\n"}) },
		"a file only staged": func(repo string) { b1415Git(t, repo, "add", "notes.txt", "dirty2.go") },
	} {
		t.Run(name, func(t *testing.T) {
			o, _ := b1415Setup(t)
			g := b1415Play(t, o, b1415Session{do: do, stdout: b1415Busy}, b1415Session{})
			g.told(t, 1, b1415Prompt)
			if g.seen[1].path != o.PromptPath {
				t.Errorf("the prompt file is another one: %s", g.seen[1].path)
			}
			if strings.Contains(g.stderr, "git") {
				t.Errorf("stderr %q", g.stderr)
			}
		})
	}
}

// b1415Notes counts the stderr lines that are not the lines of every session.
func (g b1415Got) notes() int {
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(g.stderr), "\n") {
		if line != "" && !strings.HasPrefix(line, "level=") && !strings.HasPrefix(line, "rate-limited:") {
			n++
		}
	}
	return n
}

func TestB1415CheckNeverStopsSession(t *testing.T) {
	edit := func(repo string) { b1415Write(t, repo, map[string]string{"a.go": "half\n"}) }
	// brokenGit puts a git that fails first on PATH and returns its call log.
	brokenGit := func(t *testing.T) string {
		bin := t.TempDir()
		log := filepath.Join(bin, "calls")
		script := "#!/bin/sh\necho \"$@\" >> '" + log + "'\necho 'fatal: broken' >&2\necho 'more' >&2\nexit 3\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		return log
	}
	t.Run("another role", func(t *testing.T) {
		o, _ := b1415Setup(t)
		o.Role = "reviewer"
		log := brokenGit(t)
		g := b1415Play(t, o, b1415Session{do: edit, stdout: b1415Limited}, b1415Session{stdout: b1415Busy}, b1415Session{})
		for n := range g.seen {
			if g.rows[n].Get("leftover_files") != nil || strings.Contains(g.seen[n].prompt, "a.go") {
				t.Errorf("session %d changed: %q %v", n, g.seen[n].prompt, g.rows[n])
			}
		}
		if data, err := os.ReadFile(log); err == nil {
			t.Errorf("git was called: %s", data)
		}
		if g.notes() != 0 {
			t.Errorf("stderr %q", g.stderr)
		}
	})
	t.Run("not a git work tree", func(t *testing.T) {
		o, _ := b1415Setup(t)
		o.Cwd = t.TempDir()
		g := b1415Play(t, o, b1415Session{do: edit, stdout: b1415Limited}, b1415Session{stdout: b1415Busy}, b1415Session{})
		g.told(t, 1, b1415Prompt)
		g.told(t, 2, b1415Prompt)
		if g.notes() != 1 {
			t.Errorf("want one line on stderr: %q", g.stderr)
		}
	})
	t.Run("git fails", func(t *testing.T) {
		o, _ := b1415Setup(t)
		brokenGit(t)
		g := b1415Play(t, o, b1415Session{do: edit, stdout: b1415Busy}, b1415Session{})
		g.told(t, 1, b1415Prompt)
		if g.notes() != 1 {
			t.Errorf("want one line on stderr: %q", g.stderr)
		}
	})
	t.Run("git fails after the session", func(t *testing.T) {
		o, _ := b1415Setup(t)
		g := b1415Play(t, o, b1415Session{do: func(repo string) { edit(repo); brokenGit(t) }, stdout: b1415Busy}, b1415Session{})
		g.told(t, 1, b1415Prompt)
		if g.notes() != 1 {
			t.Errorf("want one line on stderr: %q", g.stderr)
		}
	})
	t.Run("no next session, no line", func(t *testing.T) {
		o, _ := b1415Setup(t)
		o.Cwd = t.TempDir()
		if g := b1415Play(t, o, b1415Session{do: edit}); g.notes() != 0 {
			t.Errorf("stderr %q", g.stderr)
		}
	})
}

func TestB1415PromptFileKept(t *testing.T) {
	o, _ := b1415Setup(t)
	edit := func(repo string) { b1415Write(t, repo, map[string]string{"a.go": "half\n"}) }
	g := b1415Play(t, o, b1415Session{do: edit, stdout: b1415Limited}, b1415Session{stdout: b1415Busy}, b1415Session{})
	if data, err := os.ReadFile(o.PromptPath); err != nil || string(data) != b1415Prompt {
		t.Errorf("the caller's prompt file changed: %q %v", data, err)
	}
	for n := 1; n < 3; n++ {
		if g.seen[n].path == o.PromptPath {
			t.Errorf("session %d has no prompt file of its own", n)
		} else if _, err := os.Stat(g.seen[n].path); !os.IsNotExist(err) {
			t.Errorf("the added prompt file is still there: %s %v", g.seen[n].path, err)
		}
	}
	if left, err := os.ReadDir(filepath.Join(o.RunRoot, "sessions")); err != nil || len(left) != 0 {
		t.Errorf("session folders left: %v %v", left, err)
	}
}
