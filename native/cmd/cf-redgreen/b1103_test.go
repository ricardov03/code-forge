package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestB1103AddedAPI(t *testing.T) {
	dir, base := redgreenRepo(t, redgreenBuggy)
	redgreenWrite(t, filepath.Join(dir, "sub/m.go"), redgreenFixed+"\nfunc Sub(a, b int) int { return a - b }\n")
	redgreenWrite(t, filepath.Join(dir, "sub/m_test.go"), redgreenNewTest("if Sub(3, 2) != 1 { t.Fatal(\"sub\") }"))
	code, output := redgreenRun(t, "--base", base, "sub/m_test.go")
	if code != 0 || !strings.Contains(output, "PROVEN") || !strings.Contains(output, "stub") {
		t.Fatalf("added API must fail on stubs and pass on tip: %d %s", code, output)
	}
}
