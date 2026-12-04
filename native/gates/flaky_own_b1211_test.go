package gates

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1211Repo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.invalid/m\n\ngo 1.22\n")
	write("a/old_test.go", "package a\n\nimport \"testing\"\n\nfunc TestOld(t *testing.T) {}\n")
	write("web/old.test.mjs", "")
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("-c", "user.name=F", "-c", "user.email=f@example.invalid", "commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	// The block: a committed changed test in b, an untracked new one in a.
	write("b/new_test.go", "package b\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n\ntype s struct{}\n\nfunc (s) TestMethod(t *testing.T) {}\n")
	git("add", ".")
	git("-c", "user.name=F", "-c", "user.email=f@example.invalid", "commit", "-qm", "block")
	write("a/added_test.go", "package a_test\n\nimport \"testing\"\n\nfunc TestAdded(t *testing.T) {}\n")
	write("web/new.test.mjs", "")
	return dir, base
}

// B1211: a Go test is the block's own when a test file changed or added
// since the base declares it as a top-level function in the failed package;
// a rerun test file is the block's own when it changed since the base.
func TestB1211OwnFlakyTests(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir, base := b1211Repo(t)
	for _, tc := range []struct {
		name        string
		names, pkgs []string
		want        []string
	}{
		{"committed change in its package", []string{"TestNew"}, []string{"example.invalid/m/b"}, []string{"TestNew"}},
		{"untracked external test package", []string{"TestAdded"}, []string{"example.invalid/m/a"}, []string{"TestAdded"}},
		{"same name in another package", []string{"TestNew"}, []string{"example.invalid/m/a"}, nil},
		{"test in an unchanged file", []string{"TestOld"}, []string{"example.invalid/m/a"}, nil},
		{"a method is not a test", []string{"TestMethod"}, []string{"example.invalid/m/b"}, nil},
		{"mixed", []string{"TestOld", "TestAdded"}, []string{"example.invalid/m/a"}, []string{"TestAdded"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := OwnFlakyGo(dir, base, tc.names, tc.pkgs); !reflect.DeepEqual(nilIfEmpty(got), tc.want) {
				t.Fatalf("own = %q, want %q", got, tc.want)
			}
		})
	}
	if got := OwnFlakyFiles(dir, base, []string{"web/old.test.mjs", "web/new.test.mjs"}); !reflect.DeepEqual(got, []string{"web/new.test.mjs"}) {
		t.Fatalf("own files = %q", got)
	}
	for _, bad := range []string{"", "-x", "0000000000000000000000000000000000000000"} {
		if got := OwnFlakyGo(dir, bad, []string{"TestNew"}, []string{"example.invalid/m/b"}); len(got) != 0 {
			t.Fatalf("base %q: own = %q, want none (B798 applies)", bad, got)
		}
	}
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}
