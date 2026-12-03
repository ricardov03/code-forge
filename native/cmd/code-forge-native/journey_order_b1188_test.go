package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Exercise the existing journey itself, including its base version during
// fixture proof. A fixture-local git shim crosses a whole second BEFORE the
// README commit: gates-before-commit must fail, commit-before-gates must close.
func TestB1188JourneyCommitOrder(t *testing.T) {
	root := t.TempDir()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	marker := filepath.Join(root, "b1188-commit-second")
	shim := `#!/bin/sh
case " $* " in
*" B1: greet the reader "*)
    before=$(date +%s)
    while [ "$(date +%s)" -le "$before" ]; do sleep 0.05; done
    ` + quote(git) + ` "$@" || exit "$?"
    printf '%s\n' "$before" > ` + quote(marker) + `
    exec ` + quote(git) + ` log -1 --format=%ct >> ` + quote(marker) + `
    ;;
esac
exec ` + quote(git) + ` "$@"
`
	if err := os.WriteFile(filepath.Join(root, "git"), []byte(shim), 0755); err != nil {
		t.Fatal(err)
	}
	// exec.Command resolves the journey's explicit git calls from this PATH;
	// the CLI children keep their own isolated fixture PATH and real git.
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Run("crossSecond", TestB1071Journey)
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("README commit did not exercise git shim: %v", err)
	}
	seconds := strings.Fields(string(data))
	if len(seconds) != 2 {
		t.Fatalf("commit seconds = %q, want before and committed", data)
	}
	before, e1 := strconv.ParseInt(seconds[0], 10, 64)
	committed, e2 := strconv.ParseInt(seconds[1], 10, 64)
	if e1 != nil || e2 != nil || committed <= before {
		t.Fatalf("commit did not cross a second: before=%q committed=%q", seconds[0], seconds[1])
	}
	t.Logf("README commit crossed a second: %d -> %d", before, committed)
}
