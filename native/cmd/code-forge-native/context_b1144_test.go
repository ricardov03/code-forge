package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1144ScratchContextPack(t *testing.T) {
	for _, nearCheckout := range []bool{true, false} {
		name := "workspace checkout"
		if nearCheckout {
			name = "binary checkout"
		}
		t.Run(name, func(t *testing.T) {
			f := newContextFixture(t, b572Blocks, b572Config)
			checkout := f.workspace
			if nearCheckout {
				checkout = t.TempDir()
			}
			b1033File(t, checkout, "native/go.mod", "module example.com/checkout\n")
			b1033File(t, checkout, "package.json", `{"name":"@codedology/code-forge","version":"1.2.3-scratch"}`)
			base := t.TempDir()
			if nearCheckout {
				base = checkout
			}
			executable := filepath.Join(base, "scratch", "lane", "code-forge")
			b1033File(t, base, "scratch/lane/code-forge", "scratch executable")
			executable, err := filepath.EvalSymlinks(executable)
			if err != nil {
				t.Fatal(err)
			}
			contextExecutable = func() (string, error) { return executable, nil }
			code, out, errs := runCaptured(t, "context", "pack", "--run", "r-ctx", "--block", "B1")
			if code != 0 || errs != "" {
				t.Fatalf("scratch pack exit=%d stderr=%s", code, errs)
			}
			for _, want := range []string{"run code-forge verbs with exactly: " + executable + "\n", "version: 1.2.3-scratch\n", "## proof rule (code-forge)\n", "## forbidden\n"} {
				if !strings.Contains(out, want) {
					t.Errorf("pack lacks %q: %s", want, out)
				}
			}
			written, err := os.ReadFile(filepath.Join(f.tmp, "r-ctx", "context", "B1.md"))
			if err != nil || string(written) != out {
				t.Fatalf("published pack differs: %v", err)
			}
		})
	}
}
