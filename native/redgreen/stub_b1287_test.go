package redgreen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1287MixedConstGroup(t *testing.T) {
	b1287ConstFixture(t,
		`const ( A = "a"; B = "b" )
func Value() string { return A }`,
		`const ( A = "a"; B = "b"; C = "c" )
func Value() string { return C }`,
		`if A != "a" || B != "b" || C != "c" { t.Fatal("constant values changed") }
if Value() != C { t.Fatal("base implementation retained") }`,
		[]string{"pkg.C"}, "base implementation retained")
}

func TestB1287IotaConstGroup(t *testing.T) {
	b1287ConstFixture(t,
		`type Kind int
const ( X Kind = iota; Y )`,
		`type Kind int
const ( X Kind = iota; Y; Z )`,
		`var value any = Z
got, ok := value.(Kind)
if !ok || got != 2 || X != 0 || Y != 1 { t.Fatalf("Z=%T(%v), X=%v, Y=%v", value, value, X, Y) }
t.Logf("Z=%T(%v)", value, value)`,
		[]string{"pkg.Z"}, "")
}

func TestB1287AllAddedConstGroup(t *testing.T) {
	b1287ConstFixture(t,
		`func Old() {}`,
		`func Old() {}
const ( _ = iota; First; Second )`,
		`if First != 1 || Second != 2 { t.Fatalf("First=%v, Second=%v", First, Second) }`,
		[]string{"pkg.First", "pkg.Second"}, "")
}

func b1287ConstFixture(t *testing.T, baseSource, tipSource, body string, symbols []string, baseFailure string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	base, tip := filepath.Join(root, "base"), filepath.Join(root, "tip")
	write := func(dir, name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{base, tip} {
		write(dir, "go.mod", "module example.invalid/b1287\n\ngo 1.22\n")
		write(dir, "pkg/const_test.go", "package unit\nimport \"testing\"\nfunc TestB1287Fixture(t *testing.T) {\n"+body+"\n}\n")
	}
	write(base, "pkg/const.go", "package unit\n"+baseSource+"\n")
	write(tip, "pkg/const.go", "package unit\n"+tipSource+"\n")
	stubs, err := Prepare(base, tip, "./pkg")
	if err != nil {
		t.Fatalf("Prepare mixed/added const group: %v", err)
	}
	t.Cleanup(stubs.Cleanup)
	if !reflect.DeepEqual(stubs.Symbols, symbols) {
		t.Fatalf("stubbed_symbols=%v, want exactly %v", stubs.Symbols, symbols)
	}
	for _, dir := range []string{base, tip} {
		cmd := testexec.Slow(t, "go", "test", "-trimpath", "-p", "2", "-run", "^TestB1287Fixture$", "-count=1", "-v", "./pkg")
		cmd.Dir = dir
		cmd.Env = GoEnv(os.Environ())
		out, err := cmd.CombinedOutput()
		if dir == base && baseFailure != "" {
			if err == nil || !strings.Contains(string(out), "--- FAIL: TestB1287Fixture") || !strings.Contains(string(out), baseFailure) {
				t.Fatalf("base must build and fail its behavior assertion: err=%v\n%s", err, out)
			}
		} else if err != nil {
			t.Fatalf("%s constants did not retain tip type/value: %v\n%s", filepath.Base(dir), err, out)
		}
		t.Logf("%s: %s", filepath.Base(dir), out)
	}
}
