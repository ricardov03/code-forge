package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1111OneCompilePerSide(t *testing.T) {
	for _, mode := range []string{"new-file", "new-api", "new-package", "inferred-variable"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RUN_ID", "")
			dir, base := redgreenRepo(t, redgreenBuggy)
			file := "sub/new_test.go"
			body := redgreenAssert
			switch mode {
			case "new-api":
				redgreenWrite(t, filepath.Join(dir, "sub/m.go"), redgreenFixed+"\nfunc Value() int{return 7}\n")
				body = `if Value()!=7 {t.Fatal("value")}`
			case "new-package":
				if err := os.MkdirAll(filepath.Join(dir, "sub/added"), 0755); err != nil {
					t.Fatal(err)
				}
				redgreenWrite(t, filepath.Join(dir, "sub/added/m.go"), "package m\nfunc Value() int{return 7}\n")
				file = "sub/added/new_test.go"
				body = `if Value()!=7 {t.Fatal("value")}`
			case "inferred-variable":
				redgreenWrite(t, filepath.Join(dir, "sub/m.go"), "package m\nimport \"bytes\"\nvar V=bytes.NewBufferString(\"seven\")\nfunc Add(a,b int)int{return a+b}\n")
				body = `if V==nil || V.String()!="seven" {t.Fatal("initializer")}`
			}
			redgreenWrite(t, filepath.Join(dir, file), strings.Replace(redgreenNewTest(body), redgreenOldTest, "package m\nimport \"testing\"\n", 1))
			realGo, err := exec.LookPath("go")
			if err != nil {
				t.Fatal(err)
			}
			shim := t.TempDir()
			log := filepath.Join(shim, "calls")
			script := "#!/bin/sh\nprintf '%s|%s\\n' \"$PWD\" \"$*\" >> '" + log + "'\nexec '" + realGo + "' \"$@\"\n"
			if err := os.WriteFile(filepath.Join(shim, "go"), []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
			code, out := redgreenRun(t, "--base", base, file)
			if code != 0 || !strings.Contains(out, "PROVEN") {
				t.Fatalf("proof lost assertion red: %d %s", code, out)
			}
			calls, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			sides := map[string]int{}
			for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
				cwd, argv, _ := strings.Cut(call, "|")
				if strings.HasPrefix(argv, "test ") {
					if !strings.Contains(" "+argv+" ", " -c ") || !strings.Contains(" "+argv+" ", " -vet=off ") {
						t.Errorf("proof rebuilt through go test runner/vet: %s", call)
					}
					sides[cwd]++
				}
				if strings.HasPrefix(argv, "list ") && strings.Contains(argv, "-export") && strings.Contains(argv, "./") {
					t.Errorf("extra package export compile: %s", call)
				}
			}
			if len(sides) != 2 {
				t.Fatalf("want base and tip builds, got %v\n%s", sides, calls)
			}
			for side, count := range sides {
				if count != 1 {
					t.Errorf("%s compiled %d times, want once (stub base included)", side, count)
				}
			}
		})
	}
}
