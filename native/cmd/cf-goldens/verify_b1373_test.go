package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/testexec"
)

const (
	b1373Golden = "native/reader/testdata/text_golden.json"
	b1373Quiet  = "native/quiet/testdata/quiet_golden.json"
)

// The golden of reader is made from an embedded text and code of lib, from a
// fixture beside it and from a fixture of a package that it does not import.
// The golden of quiet has no input but its own test.
var b1373Files = map[string]string{
	"native/go.mod":                         "module example.test/m\n\ngo 1.22\n",
	"native/lib/lib.go":                     "package lib\n\nimport \"embed\"\n\n//go:embed texts/*.md\nvar texts embed.FS\n\nfunc Text() string {\n\tdata, _ := texts.ReadFile(\"texts/lens.md\")\n\treturn \"lib \" + string(data)\n}\n",
	"native/lib/lib_test.go":                "package lib\n\nimport \"testing\"\n\nfunc TestLib(t *testing.T) {}\n",
	"native/lib/notes.md":                   "notes\n",
	"native/lib/texts/lens.md":              "lens\n",
	"native/lib/texts/spare.md":             "spare\n",
	"native/far/testdata/far.txt":           "far\n",
	"native/far/testdata/other.txt":         "other\n",
	"native/other/other.go":                 "package other\n",
	"native/reader/testdata/case.txt":       "case\n",
	"native/reader/testdata/spare_case.txt": "spare\n",
	"docs/guide.md":                         "guide\n",
	"native/reader/reader_test.go": `package reader

import (
	"os"
	"path/filepath"
	"testing"

	"example.test/m/lib"
)

func TestTextGolden(t *testing.T) {
	near, _ := os.ReadFile("testdata/case.txt")
	far, _ := os.ReadFile("../far/testdata/far.txt")
	got := lib.Text() + string(near) + string(far)
	if out := os.Getenv("CODE_FORGE_GOLDEN_OUT"); out != "" {
		if got == "" || string(near) == "broken\n" {
			t.Fatal("the fixture is broken")
		}
		file := filepath.Join(out, "native/reader/testdata/text_golden.json")
		os.MkdirAll(filepath.Dir(file), 0755)
		if err := os.WriteFile(file, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
	}
}
`,
	"native/quiet/quiet_test.go": `package quiet

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQuietGolden(t *testing.T) {
	if out := os.Getenv("CODE_FORGE_GOLDEN_OUT"); out != "" {
		file := filepath.Join(out, "native/quiet/testdata/quiet_golden.json")
		os.MkdirAll(filepath.Dir(file), 0755)
		if err := os.WriteFile(file, []byte("quiet\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
}
`,
	b1373Golden: "lib lens\ncase\nfar\n",
	b1373Quiet:  "quiet\n",
}

type b1373Repo struct {
	t    *testing.T
	root string
	base string
}

func newB1373Repo(t *testing.T) *b1373Repo {
	t.Helper()
	r := &b1373Repo{t: t, root: t.TempDir()}
	r.git("init", "-q")
	r.commit(b1373Files)
	r.base = r.git("rev-parse", "HEAD")
	return r
}

func (r *b1373Repo) git(args ...string) string {
	r.t.Helper()
	cmd := testexec.Command(r.t, "git", args...)
	cmd.Dir = r.root
	cmd.Env = append(gitx.ChildEnv(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the files; an empty text deletes the file.
func (r *b1373Repo) commit(files map[string]string) {
	r.t.Helper()
	for name, text := range files {
		file := filepath.Join(r.root, name)
		if text == "" {
			if err := os.Remove(file); err != nil {
				r.t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "-qm", "change")
}

// verify checks the range from the first commit, then goes back to it.
func (r *b1373Repo) verify(files map[string]string) (string, error) {
	r.t.Helper()
	r.commit(files)
	var out bytes.Buffer
	err := goldenCommand(r.root, []string{"verify", "--changed-since", r.base}, &out)
	r.git("read-tree", "-u", "--reset", r.base)
	r.git("commit", "-qm", "back")
	return out.String(), err
}

func TestB1373ChangedInputMakesVerifyRegenerate(t *testing.T) {
	r := newB1373Repo(t)
	changedLib := strings.Replace(b1373Files["native/lib/lib.go"], `"lib "`, `"new "`, 1)
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string // text beside the name of the golden
	}{
		{"embedded text", map[string]string{"native/lib/texts/lens.md": "new\n"}, "line 1 differs"},
		{"code of an imported package", map[string]string{"native/lib/lib.go": changedLib}, "line 1 differs"},
		{"fixture beside the golden", map[string]string{"native/reader/testdata/case.txt": "new\n"}, "line 2 differs"},
		{"fixture of another package", map[string]string{"native/far/testdata/far.txt": "new\n"}, "line 3 differs"},
		{"deleted fixture", map[string]string{"native/reader/testdata/case.txt": ""}, "line 2 differs"},
		{"deleted embedded text", map[string]string{"native/lib/texts/lens.md": ""}, "line 1 differs"},
		{"renamed embedded text", map[string]string{"native/lib/texts/lens.md": "", "native/lib/texts/lens2.md": "lens\n"}, "line 1 differs"},
		{"golden and input", map[string]string{b1373Golden: "lib new\ncase\n", "native/lib/texts/lens.md": "new\n"}, "line 3 differs"},
		{"failed reader", map[string]string{"native/reader/testdata/case.txt": "broken\n"}, "the fixture is broken"},
		{"code that does not build", map[string]string{"native/lib/lib.go": changedLib + "\nvar x int = \"\"\n"}, "build failed"},
		{"last reader deleted", map[string]string{"native/quiet/quiet_test.go": ""}, "no test reads this golden"},
	} {
		t.Run(c.name, func(t *testing.T) {
			golden, other := b1373Golden, b1373Quiet
			if c.name == "last reader deleted" {
				golden, other = other, golden
			}
			sub := &b1373Repo{t: t, root: r.root, base: r.base}
			out, err := sub.verify(c.files)
			if err == nil {
				t.Fatalf("verify must fail; output: %s", out)
			}
			if !strings.Contains(err.Error(), golden) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error must name %s and say %q: %v", golden, c.want, err)
			}
			if strings.Contains(err.Error(), other) {
				t.Errorf("the error must not name %s: %v", other, err)
			}
		})
	}
	// A changed input that makes the same bytes is regenerated and passes.
	for name, files := range map[string]map[string]string{
		"same output": {"native/lib/texts/spare.md": "new\n"},
		"module file": {"native/go.mod": b1373Files["native/go.mod"] + "// changed\n"},
	} {
		want := "1 files equal"
		if name == "module file" {
			want = "2 files equal"
		}
		if out, err := r.verify(files); err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: want %q, got %v: %s", name, want, err, out)
		}
	}
	// One failed package does not hide the result of the other one.
	_, err := r.verify(map[string]string{"native/reader/testdata/case.txt": "broken\n", b1373Quiet: "edited\n"})
	if err == nil || !strings.Contains(err.Error(), "the fixture is broken") || !strings.Contains(err.Error(), b1373Quiet+" line 1 differs") {
		t.Errorf("verify must name both goldens: %v", err)
	}
}

func TestB1373UnrelatedChangeSkipsAndUnknownFails(t *testing.T) {
	r := newB1373Repo(t)
	for name, text := range map[string]string{
		"docs/guide.md":                 "new\n",
		"native/lib/notes.md":           "new\n",
		"native/lib/lib_test.go":        b1373Files["native/lib/lib_test.go"] + "// changed\n",
		"native/other/other.go":         "package other\n\nvar X = 1\n",
		"native/far/testdata/other.txt": "",
	} {
		if out, err := r.verify(map[string]string{name: text}); err != nil || !strings.Contains(out, "nothing to verify") {
			t.Errorf("%s is no input of a golden: %v: %s", name, err, out)
		}
	}
	// The code already imports a package that does not exist, so Go cannot list
	// the packages. No change can be called unrelated then.
	r.commit(map[string]string{"native/lib/gone.go": "package lib\n\nimport \"example.test/m/gone\"\n"})
	r.base = r.git("rev-parse", "HEAD")
	out, err := r.verify(map[string]string{"docs/guide.md": "new\n"})
	if err == nil || !strings.Contains(err.Error(), "read the inputs of "+b1373Golden) || !strings.Contains(err.Error(), "example.test/m/gone") || strings.Contains(out, "nothing to verify") {
		t.Errorf("unreadable dependencies must be an error that names the golden and the cause: %v: %s", err, out)
	}
}
