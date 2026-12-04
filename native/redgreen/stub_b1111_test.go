package redgreen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1111StubTypeWithoutPackageBuild(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	base := filepath.Join(root, "base")
	tip := filepath.Join(root, "tip")
	write := func(dir, name, body string) {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{base, tip} {
		write(dir, "go.mod", "module example.invalid/stub\n\ngo 1.22\n")
		write(dir, "pkg/old.go", "package unit\nfunc Old() int{return 3}\n")
		write(dir, "pkg/added_test.go", "package unit\nimport \"testing\"\nfunc TestZero(t *testing.T){if V!=nil {t.Fatal(\"initializer survived\")}}\n")
	}
	write(tip, "pkg/added.go", "package unit\nimport \"bytes\"\nvar V=bytes.NewBufferString(\"must never execute on base\")\n")
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(root, "shim")
	if err := os.Mkdir(shim, 0755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(root, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\nexec '" + realGo + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	stubs, err := Prepare(base, tip, "./pkg")
	if err != nil {
		t.Fatal(err)
	}
	defer stubs.Cleanup()
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
		fields := strings.Fields(call)
		if len(fields) == 0 {
			continue
		}
		if fields[0] != "list" {
			t.Fatalf("Prepare compiled separately: %s", call)
		}
		exports := false
		packages := []string{}
		for _, arg := range fields[1:] {
			if strings.HasPrefix(arg, "-compiled") {
				t.Fatalf("Prepare requested compiled sources: %s", call)
			}
			if strings.HasPrefix(arg, "-export") {
				exports = true
			}
			if !strings.HasPrefix(arg, "-") {
				packages = append(packages, arg)
			}
		}
		if exports && (len(packages) != 1 || packages[0] != "bytes") {
			t.Fatalf("Prepare exported more than its import dependency: %s", call)
		}
	}
	// Inspect preparation independently, then execute the typed zero declaration.
	cmd := testexec.Slow(t, "go", "test", "-trimpath", "-p", "2", "-run", "^TestZero$", "-count=1", "./pkg")
	cmd.Dir = base
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("base did not have typed zero variable: %v %s", err, out)
	}

}
