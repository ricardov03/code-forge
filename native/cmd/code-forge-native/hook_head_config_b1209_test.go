package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// b1209Strict commits a config whose context.rules names a tracked rules file
// that holds a strict rule, and returns the config text without that rule.
func b1209Strict(t *testing.T, f b1077Fixture) string {
	t.Helper()
	base, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(base)+"context:\n  rules:\n    - strict-rules.md\n")
	b460Write(t, filepath.Join(f.repo, "strict-rules.md"), "STRICT-RULE-B1209\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore", "strict-rules.md")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "strict rules")
	return string(base)
}

// TestB1209StagedConfigCannotDropHeadRule: a commit that stages a config
// edit deleting context.rules is still judged by HEAD's rule (B1209).
func TestB1209StagedConfigCannotDropHeadRule(t *testing.T) {
	f := b1077Setup(t)
	packets := b1196Recorder(t, f)
	relaxed := b1209Strict(t, f)
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), relaxed)
	b460Write(t, filepath.Join(f.repo, "calc.py"), "def add(a, b):\n    return a + b\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml", "calc.py")

	code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
	if code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("staged review: %d\n%s", code, text)
	}
	got, err := os.ReadFile(packets)
	if err != nil {
		t.Fatalf("the reviewer was never reached: %v", err)
	}
	if !strings.Contains(string(got), "STRICT-RULE-B1209") {
		t.Fatalf("the staged config dropped HEAD's rule from the review:\n%s", got)
	}
	if !strings.Contains(text, ".code-forge.yml") || !strings.Contains(text, "after it is committed") {
		t.Fatalf("no note that the staged config waits for its commit:\n%s", text)
	}

	t.Run("an unstaged config edit cannot drop it either", func(t *testing.T) {
		f.mustGit(t, f.repo, "reset", "-q", "--", ".code-forge.yml")
		if err := os.Remove(packets); err != nil {
			t.Fatal(err)
		}
		// B1234: drop the per-file pass cache, which would serve the same bytes.
		if code, common := f.git(t, f.repo, "rev-parse", "--path-format=absolute", "--git-common-dir"); code != 0 || !filepath.IsAbs(strings.TrimSpace(common)) {
			t.Fatalf("git common dir: %d %s", code, common)
		} else if err := os.RemoveAll(filepath.Join(strings.TrimSpace(common), "code-forge-hook", "review-cache")); err != nil {
			t.Fatal(err)
		}
		// B1235: a fresh, empty ledger, so the first review's approval cannot prove the repeat.
		if err := os.RemoveAll(filepath.Join(f.home, ".code-forge", "ledger")); err != nil {
			t.Fatal(err)
		}
		code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
		if code != 0 || !strings.Contains(text, `"ok":true`) {
			t.Fatalf("staged review: %d\n%s", code, text)
		}
		got, err := os.ReadFile(packets)
		if err != nil {
			t.Fatalf("the reviewer was never reached: %v", err)
		}
		if !strings.Contains(string(got), "STRICT-RULE-B1209") {
			t.Fatalf("the working-tree config dropped HEAD's rule:\n%s", got)
		}
	})
}

// TestB1209StagedRuleDeletionKeepsHeadRule: staging the deletion of a rules
// file that HEAD tracks does not remove the rule from the review (B1209).
func TestB1209StagedRuleDeletionKeepsHeadRule(t *testing.T) {
	f := b1077Setup(t)
	packets := b1196Recorder(t, f)
	b1209Strict(t, f)
	f.mustGit(t, f.repo, "rm", "-q", "strict-rules.md")
	b460Write(t, filepath.Join(f.repo, "calc.py"), "def add(a, b):\n    return a + b\n")
	f.mustGit(t, f.repo, "add", "calc.py")

	code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
	if code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("a staged rules deletion must be judged by HEAD's rules: %d\n%s", code, text)
	}
	got, err := os.ReadFile(packets)
	if err != nil {
		t.Fatalf("the reviewer was never reached: %v", err)
	}
	// The deleted file itself is skipped like any staged deletion (B1228);
	// HEAD's rule still judges the commit.
	if !strings.Contains(string(got), "## project rules\nSTRICT-RULE-B1209\n") {
		t.Fatalf("HEAD's rule is not in the review's project rules:\n%s", got)
	}
}

// TestB1209ConfigNotInHeadUsesWorkingTree: with no committed config the
// working-tree copy judges the commit, and a note says to commit it (B1209).
func TestB1209ConfigNotInHeadUsesWorkingTree(t *testing.T) {
	f := b1077Setup(t)
	b1196Recorder(t, f)
	f.mustGit(t, f.repo, "rm", "-q", "--cached", ".code-forge.yml")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "untrack config")
	b460Write(t, filepath.Join(f.repo, "calc.py"), "def add(a, b):\n    return a + b\n")
	f.mustGit(t, f.repo, "add", "calc.py")

	code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
	if code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("staged review without a committed config: %d\n%s", code, text)
	}
	if !strings.Contains(text, "not in HEAD") || !strings.Contains(text, "after it is committed") {
		t.Fatalf("no note that the config is not committed:\n%s", text)
	}
}

// TestB1209FirstCommitReadsWorkingTree: before the first commit there is no
// HEAD; the review config comes from the working tree with a note (B1209).
func TestB1209FirstCommitReadsWorkingTree(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("-c", "init.defaultBranch=main", "init", "-q")
	b460Write(t, filepath.Join(dir, ".code-forge.yml"), "version: 1\ncontext:\n  rules:\n    - rules.md\n")
	b460Write(t, filepath.Join(dir, "rules.md"), "FIRST-RULE-B1209\n")
	run("add", ".code-forge.yml", "rules.md")

	cfg, notes, err := stagedConfig(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := cfg["context"].(map[string]any)
	if rules, _ := ctx["rules"].([]any); len(rules) != 1 || rules[0] != "rules.md" {
		t.Fatalf("first commit config is not the working tree's: %#v", cfg)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "no HEAD") || !strings.Contains(notes[0], "working tree") {
		t.Fatalf("first commit note: %q", notes)
	}
	data, ok := stagedContextBytes(dir, "", "rules.md")
	if !ok || string(data) != "FIRST-RULE-B1209\n" {
		t.Fatalf("first commit rules: %q %v", data, ok)
	}
}
