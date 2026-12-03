package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1131InitUserConfigScope(t *testing.T) {
	for _, tc := range []struct {
		name, scope string
		existing    bool
		wantWrite   bool
	}{
		{"project preserves bytes", "-p", true, false},
		{"project leaves absent", "-p", false, false},
		{"implicit global preserves bytes", "", true, false},
		{"explicit global reports changes", "-g", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, cwd := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("PATH", b527Env(t))
			t.Setenv("CODE_FORGE_KEY_BACKEND", "file")
			for _, key := range []string{"CLAUDECODE", "CLAUDE_CODE", "CURSOR_AGENT", "AI_AGENT", "CODEX_SANDBOX", "CODEX_SANDBOX_NETWORK_DISABLED", "SOLO_MCP_PATH"} {
				t.Setenv(key, "")
			}
			userFile := filepath.Join(home, ".code-forge", "config.yml")
			original := "# keep formatting and comments\ntools: recommended\nkeys:\n  jev:\n    source: op # keep unless explicitly global\nsolo:\n  project_id: 9\n"
			if tc.existing {
				if err := initWriteText(userFile, original); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"--no-interaction", "--skip-doctor", "--no-jev", "--tools", "current", "--solo-project", "42"}
			if tc.scope != "" {
				args = append(args, tc.scope)
			}
			parsed, msg, hand := initParseArgs(args)
			if msg != "" || hand {
				t.Fatalf("parse: %s, hand=%v", msg, hand)
			}
			run, reason := initSetupPlan(parsed, home, cwd, false, false)
			if reason != 0 {
				t.Fatalf("setup handed over: %v", reason)
			}
			var out, stderr bytes.Buffer
			if code := run(&out, &stderr); code != 0 {
				t.Fatalf("init exit %d: %s", code, stderr.String())
			}
			if _, err := os.Stat(filepath.Join(cwd, ".code-forge.yml")); err != nil {
				t.Fatalf("project config missing: %v", err)
			}
			got, err := os.ReadFile(userFile)
			if !tc.wantWrite {
				if strings.Contains(out.String(), "user config:") {
					t.Errorf("project init reported a user change: %s", out.String())
				}
				if tc.existing && (err != nil || string(got) != original) {
					t.Fatalf("user config changed: %s (%v)", got, err)
				}
				if !tc.existing && !os.IsNotExist(err) {
					t.Fatalf("project init created user config: %s (%v)", got, err)
				}
				return
			}
			if err != nil || string(got) == original {
				t.Fatalf("explicit global did not update config: %s (%v)", got, err)
			}
			for _, value := range []string{"tools: current\n", "    source: none\n", "  project_id: 42\n"} {
				if !strings.Contains(string(got), value) {
					t.Errorf("saved user config lacks %q: %s", value, got)
				}
			}
			for _, key := range []string{"tools", "keys.jev.source", "solo.project_id"} {
				if line := "user config: " + key + " changed\n"; strings.Count(out.String(), line) != 1 {
					t.Errorf("expected one %q in %s", line, out.String())
				}
			}
		})
	}
}
