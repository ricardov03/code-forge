package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB835PrecommitOnlyHardChecks(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\ngates:\n  test: [sh, -c, 'exit 9']\n  kinds: {code: []}\n  custom:\n    - {name: soft, argv: [sh, -c, 'touch soft-ran; exit 8']}\n    - {name: money-check, argv: [sh, -c, 'test -f pass'], hard: true, category: money}\n    - {name: migrate-check, argv: [sh, -c, 'touch migrations-ran'], hard: false, category: migrations}\n")
	code, out, e := runCaptured(t, "gates", "precommit", "--json")
	if code != 1 || !strings.Contains(out, "money-check") || !strings.Contains(e, "hard gate failed: money-check") || !strings.Contains(e, "migrate-check is a hard gate") {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if _, err := os.Stat(filepath.Join(repo, "soft-ran")); !os.IsNotExist(err) {
		t.Fatal("soft check ran")
	}
	if _, err := os.Stat(filepath.Join(repo, "migrations-ran")); err != nil {
		t.Fatal("protected category skipped", err)
	}
	writeHomeFile(t, repo, "pass", "ok")
	code, out, e = runCaptured(t, "gates", "precommit", "--json")
	if code != 0 || !strings.Contains(out, `"ok":true`) {
		t.Fatalf("%d %s %s", code, out, e)
	}
}
