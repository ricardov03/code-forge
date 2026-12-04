package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// b1196Recorder makes the fake reviewer log every packet and approve it.
func b1196Recorder(t *testing.T, f b1077Fixture) string {
	t.Helper()
	packets := filepath.Join(f.dir, "b1196-packets")
	approve := filepath.Join(f.bin, "approved-reviewer")
	b460Write(t, approve, b553Claude)
	if err := os.Chmod(approve, 0755); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '%s\\n' \"$in\" >> '"+packets+"'\nprintf '%s' \"$in\" | '"+approve+"'\n")
	return packets
}

// TestB1196StagedReviewReadsIgnoredContext is the customer's report (1.0.0):
// context.rules names a tracked and a git-ignored file; `review --staged`
// (the pre-commit hook) answered `unavailable: context-unreadable` for every
// commit until the ignored file was force-added.
func TestB1196StagedReviewReadsIgnoredContext(t *testing.T) {
	f := b1077Setup(t)
	packets := b1196Recorder(t, f)
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"context:\n  rules:\n    - tracked-rules.md\n    - ignored-rules.md\n")
	b460Write(t, filepath.Join(f.repo, ".gitignore"), ".code-forge/\nignored-rules.md\n")
	b460Write(t, filepath.Join(f.repo, "tracked-rules.md"), "TRACKED-RULE-B1196\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore", "tracked-rules.md")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "rules")
	b460Write(t, filepath.Join(f.repo, "ignored-rules.md"), "IGNORED-RULE-B1196\n")
	b460Write(t, filepath.Join(f.repo, "calc.py"), "def add(a, b):\n    return a + b\n")
	f.mustGit(t, f.repo, "add", "calc.py")
	if code, _ := f.git(t, f.repo, "check-ignore", "-q", "ignored-rules.md"); code != 0 {
		t.Fatal("fixture: ignored-rules.md is not git-ignored")
	}

	code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
	if code != 0 || !strings.Contains(text, `"ok":true`) || strings.Contains(text, "unavailable") {
		t.Fatalf("staged review with an ignored rules file: %d\n%s", code, text)
	}
	first, err := os.ReadFile(packets)
	if err != nil {
		t.Fatalf("the reviewer was never reached: %v", err)
	}
	if !strings.Contains(string(first), "IGNORED-RULE-B1196") || !strings.Contains(string(first), "TRACKED-RULE-B1196") {
		t.Fatalf("the packet lacks the rules files:\n%s", first)
	}
	if out := f.cf(t, "review", "--staged", "--json", "--max", "120"); !strings.Contains(out, `"source":"cache"`) {
		t.Fatalf("unchanged rules must hit the cache: %s", out)
	}

	t.Run("a context file change misses the cache", func(t *testing.T) {
		b460Write(t, filepath.Join(f.repo, "ignored-rules.md"), "IGNORED-RULE-B1196-EDITED\n")
		out := f.cf(t, "review", "--staged", "--json", "--max", "120")
		if strings.Contains(out, `"source":"cache"`) {
			t.Fatalf("edited ignored rules reused the cached approval: %s", out)
		}
		after, _ := os.ReadFile(packets)
		if !strings.Contains(string(after), "IGNORED-RULE-B1196-EDITED") {
			t.Fatalf("the new review did not read the edited rules:\n%s", after)
		}
	})

	t.Run("a missing context file names its path", func(t *testing.T) {
		if err := os.Remove(filepath.Join(f.repo, "ignored-rules.md")); err != nil {
			t.Fatal(err)
		}
		code, text := f.call(t, f.repo, "review", "--staged", "--max", "120")
		if code == 0 || !strings.Contains(text, "context-unreadable") || !strings.Contains(text, `"ignored-rules.md" does not exist`) {
			t.Fatalf("missing rules file: %d\n%s", code, text)
		}
		b460Write(t, filepath.Join(f.repo, "ignored-rules.md"), "IGNORED-RULE-B1196\n")
	})

	t.Run("a pathspec commit reviews only the named files", func(t *testing.T) {
		f.cf(t, "hook", "install", "--max", "120")
		if err := os.Remove(packets); err != nil {
			t.Fatal(err)
		}
		b460Write(t, filepath.Join(f.repo, "src/b.txt"), "OTHER-STAGED-B1196\n")
		f.mustGit(t, f.repo, "add", "src/b.txt")
		b460Write(t, filepath.Join(f.repo, "calc.py"), "def add(a, b):\n    return a + b  # PATHSPEC-B1196\n")
		if code, text := f.git(t, f.repo, "commit", "-qm", "pathspec", "--", "calc.py"); code != 0 {
			t.Fatalf("pathspec commit refused: %s", text)
		}
		content, err := os.ReadFile(packets)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "PATHSPEC-B1196") || strings.Contains(string(content), "OTHER-STAGED-B1196") || !strings.Contains(string(content), "IGNORED-RULE-B1196") {
			t.Fatalf("wrong pathspec packet:\n%s", content)
		}
		if staged := f.mustGit(t, f.repo, "diff", "--cached", "--name-only"); staged != "src/b.txt" {
			t.Fatalf("pathspec commit changed the index: %s", staged)
		}
	})
}
