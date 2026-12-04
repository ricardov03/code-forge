package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1119MergePreservesParents(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := testexec.Command(t, "git", args...)
		c.Dir, c.Env = root, gitChildEnv()
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "fixture")
	git("config", "user.name", "Fixture")
	git("config", "user.email", "fixture@example.invalid")
	commit := func(body string, parents ...string) string {
		t.Helper()
		text := "# Changelog\n\n## [Unreleased]\n\n### Fixed\n\n" + body + "\n## [0.1.0]\n\n### Fixed\n\n- Released.\n"
		if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "CHANGELOG.md")
		args := []string{"commit-tree", git("write-tree"), "-m", "fixture"}
		for _, p := range parents {
			args = append(args, "-p", p)
		}
		return git(args...)
	}
	base := commit("- Old baseline (B100).\n")
	left := commit("- Old baseline (B100).\n- First parent's entry (B101).\n- No block id entry.\n", base)
	right := commit("- Old baseline (B100).\n- Second parent's entry (B102).\n", base)
	third := commit("- Old baseline (B100).\n- Third parent's entry (B103).\n", base)
	reused := commit("- Old baseline (B100).\n- New entry with reused id (B100).\n", base)
	for _, tc := range []struct {
		name, body string
		parents    []string
		code       int
		want       []string
	}{
		{"unchanged baseline id cannot hide loss", "- Old baseline (B100).\n- Second parent's entry (B102).\n", []string{reused, right}, 2, []string{"New entry with reused id"}},
		{"drops both parents", "- Old baseline (B100).\n", []string{left, right}, 2, []string{left, right, "First parent's entry", "Second parent's entry", "No block id entry"}},
		{"clean union", "- Old baseline (B100).\n- First parent's entry (B101).\n- No block id entry.\n- Second parent's entry (B102).\n", []string{left, right}, 0, nil},
		{"reword same id", "- Reworded first (B101).\n- No block id entry.\n- Reworded second (B102).\n", []string{left, right}, 0, nil},
		{"id mentioned in prose is not a reword", "- Refers to B101 while fixing another block (B999).\n- No block id entry.\n- Second parent's entry (B102).\n", []string{left, right}, 2, []string{"First parent's entry"}},
		{"octopus third parent", "- First parent's entry (B101).\n- No block id entry.\n- Second parent's entry (B102).\n", []string{left, right, third}, 2, []string{third, "Third parent's entry"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := commit(tc.body, tc.parents...)
			var out, stderr bytes.Buffer
			code := run(newApp(&out, &stderr), []string{"changelog-merge-check", ref}, root)
			if code != tc.code {
				t.Fatalf("exit=%d want=%d stderr=%s", code, tc.code, &stderr)
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("missing %q: %s", want, &stderr)
				}
			}
			if code == 0 && stderr.Len() != 0 {
				t.Fatalf("unexpected stderr: %s", &stderr)
			}
		})
	}
}
