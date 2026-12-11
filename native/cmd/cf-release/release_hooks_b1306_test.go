package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1306DryRunOneHooksLine(t *testing.T) {
	for _, tc := range []struct {
		name, missing, refuse, want string
	}{
		{name: "both", want: "hooks: pre-commit passed, pre-push passed"},
		{name: "pre-commit-only", missing: "pre-push", want: "hooks: pre-commit passed, pre-push skipped (not installed)"},
		{name: "pre-push-only", missing: "pre-commit", want: "hooks: pre-commit skipped (not installed), pre-push passed"},
		{name: "pre-commit-refuses", refuse: "pre-commit"},
		{name: "pre-push-refuses", refuse: "pre-push"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, fixtureOpts{})
			log := filepath.Join(f.dir, "b1306-hooks.txt")
			for _, hook := range []string{"pre-commit", "pre-push"} {
				if hook == tc.missing {
					continue
				}
				body := "#!/bin/sh\necho " + hook + " >> \"$B1306_HOOK_LOG\"\n"
				if hook == tc.refuse {
					body += "echo 'B1306 " + hook + " refused' >&2\nexit 1\n"
				}
				path := filepath.Join(f.repo, ".git", "hooks", hook)
				f.write(path, body)
				if err := os.Chmod(path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			r := f.runGo(parityCase{args: []string{"release", "patch", "--dry-run", "--date", date}, env: map[string]string{"B1306_HOOK_LOG": log}})
			wantCode := 0
			if tc.refuse != "" {
				wantCode = 1
			}
			if r.code != wantCode {
				t.Fatalf("exit=%d want=%d\nstdout=%s\nstderr=%s", r.code, wantCode, r.stdout, r.stderr)
			}
			var lines []string
			for _, line := range strings.Split(r.stdout, "\n") {
				if strings.HasPrefix(line, "hooks:") {
					lines = append(lines, line)
				}
			}
			wantLines := 1
			if tc.refuse != "" {
				wantLines = 0 // The refusal is reported on stderr, without a partial success summary.
			}
			if len(lines) != wantLines {
				t.Fatalf("hooks summary lines=%d want=%d: %q", len(lines), wantLines, lines)
			}
			if tc.refuse == "" && lines[0] != tc.want {
				t.Fatalf("hooks summary=%q want=%q", lines[0], tc.want)
			}
			if tc.refuse != "" && !strings.Contains(r.stderr, "B1306 "+tc.refuse+" refused") {
				t.Fatalf("missing %s refusal: %s", tc.refuse, r.stderr)
			}
			var calls []string
			if tc.missing != "pre-commit" {
				calls = append(calls, "pre-commit")
			}
			if tc.missing != "pre-push" && tc.refuse != "pre-commit" {
				calls = append(calls, "pre-push")
			}
			got, err := os.ReadFile(log)
			if want := strings.Join(calls, "\n") + "\n"; err != nil || string(got) != want {
				t.Fatalf("hook calls=%q err=%v want=%q", got, err, want)
			}
		})
	}
}
