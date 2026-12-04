package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1145HookTimeoutDefault(t *testing.T) {
	var timeout helpRefFlag
	for _, flag := range helpRefFlags("hook install", helpCommandUsage("hook install")) {
		if flag.Name == "--max" {
			timeout = flag
		}
	}
	if timeout.Default != "300" || timeout.Type != "number" {
		t.Fatalf("hook timeout reference = %+v, want default 300 seconds (B1199)", timeout)
	}
	code, out, errs := runCaptured(t, "hook", "install", "--help")
	if code != 0 || errs != "" || !strings.Contains(out, "(default "+timeout.Default+")") {
		t.Fatalf("hook help disagrees with reference: exit=%d stdout=%s stderr=%s", code, out, errs)
	}
	f := b1077Setup(t)
	f.cf(t, "hook", "install")
	script, err := os.ReadFile(filepath.Join(f.repo, ".git", "hooks", "pre-commit"))
	if err != nil || !strings.Contains(string(script), " review --staged --max "+timeout.Default+"\n") {
		t.Fatalf("installed hook disagrees with reference: %s (%v)", script, err)
	}
}
