package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B1221 is a customer report (1.1.0, a Laravel project): `.gitignore` holds
// `/.claude`, context.rules names .claude/plans/blocks/coder-rules.md, and
// proof.isolation is worktree. Every staged file answered
// `unavailable: context-unreadable (... does not exist)`: the review read the
// rules from the block worktree, which git builds without ignored files.
//
// Under worktree isolation the review-only flow then reviews the block
// worktree, which holds the base and not the change, so each file is
// "unchanged" and the reviewer is not called. That is B1222, a separate
// block; these tests check the context file under worktree isolation (no
// context-unreadable, the working-tree note) and the full approval with the
// rules in the packet under export isolation. The digest's working-tree
// fallback itself is checked in contextpack (TestB1221ReviewDigest...).

const b1221Rules = ".claude/plans/blocks/coder-rules.md"

const b1221Note = "note: " + b1221Rules + " is git-ignored; read from the working tree"

// b1221Setup commits the customer's config and .gitignore, writes the
// git-ignored rules file, and returns the fixture and its packet log.
func b1221Setup(t *testing.T, isolation string) (b1077Fixture, string) {
	t.Helper()
	f := b1077Setup(t)
	packets := b1196Recorder(t, f)
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"context:\n  rules:\n    - "+b1221Rules+"\nproof:\n  isolation: "+isolation+"\n")
	b460Write(t, filepath.Join(f.repo, ".gitignore"), "/.claude\n.code-forge/\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "config")
	b460Write(t, filepath.Join(f.repo, b1221Rules), "# rules: keep functions short RULE-B1221\n")
	if code, _ := f.git(t, f.repo, "check-ignore", "-q", b1221Rules); code != 0 {
		t.Fatal("fixture: the rules file is not git-ignored")
	}
	return f, packets
}

// b1221Check: the git-ignored rules file was read (no context-unreadable, no
// file left unavailable, one note); under export isolation the review
// approved and the packet holds the rules.
func b1221Check(t *testing.T, isolation, packets, text string, code int) {
	t.Helper()
	if strings.Contains(text, "context-unreadable") || strings.Contains(text, "does not exist") || strings.Contains(text, "  unavailable") {
		t.Fatalf("the review could not read the git-ignored rules file:\n%s", text)
	}
	if strings.Count(text, b1221Note) != 1 {
		t.Fatalf("want one note that the rules file is read from the working tree:\n%s", text)
	}
	if isolation != "export" {
		return
	}
	if code != 0 {
		t.Fatalf("review: %d\n%s", code, text)
	}
	got, err := os.ReadFile(packets)
	if err != nil {
		t.Fatalf("the reviewer was never reached: %v\n%s", err, text)
	}
	if !strings.Contains(string(got), "RULE-B1221") {
		t.Fatalf("the packet lacks the git-ignored rules:\n%s", got)
	}
}

// TestB1221IgnoredContextUnderEveryIsolation: (a) worktree isolation and
// (b) export isolation read the git-ignored rules, for `review --staged` and
// for plain review.
func TestB1221IgnoredContextUnderEveryIsolation(t *testing.T) {
	for _, isolation := range []string{"worktree", "export"} {
		t.Run(isolation+" staged", func(t *testing.T) {
			f, packets := b1221Setup(t, isolation)
			b460Write(t, filepath.Join(f.repo, "app/Http/Kernel.php"), "<?php\nfunction kernel() { return 1; }\n")
			f.mustGit(t, f.repo, "add", "app/Http/Kernel.php")
			code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "120")
			b1221Check(t, isolation, packets, text, code)
		})
		t.Run(isolation+" plain", func(t *testing.T) {
			f, packets := b1221Setup(t, isolation)
			code, text := f.call(t, f.repo, "review", "--base", "HEAD", "--json", "--max", "120")
			b1221Check(t, isolation, packets, text, code)
		})
	}
}

// TestB1221TrackedRulesJudgedByHead: (c) the B1209 guard with the
// customer's path: a tracked rules file edited in the working tree, or
// deleted in the staged commit, is judged by HEAD's copy, with no
// working-tree note.
func TestB1221TrackedRulesJudgedByHead(t *testing.T) {
	for _, isolation := range []string{"worktree", "export"} {
		t.Run(isolation, func(t *testing.T) {
			f, packets := b1221Setup(t, isolation)
			b460Write(t, filepath.Join(f.repo, ".gitignore"), ".code-forge/\n")
			b460Write(t, filepath.Join(f.repo, b1221Rules), "HEAD-RULE-B1221\n")
			f.mustGit(t, f.repo, "add", ".gitignore", b1221Rules)
			f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "track rules")
			b460Write(t, filepath.Join(f.repo, b1221Rules), "RELAXED-B1221\n")
			b460Write(t, filepath.Join(f.repo, "app/a.php"), "<?php echo 2;\n")
			f.mustGit(t, f.repo, "add", "app/a.php")
			judged := func(t *testing.T, minimum int) {
				t.Helper()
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
				if strings.Contains(text, "context-unreadable") || strings.Contains(text, "read from the working tree") {
					t.Fatalf("a tracked rules file is read from HEAD, not the working tree:\n%s", text)
				}
				if isolation != "export" {
					return
				}
				if code != 0 || !strings.Contains(text, `"ok":true`) {
					t.Fatalf("staged review: %d\n%s", code, text)
				}
				got, err := os.ReadFile(packets)
				if err != nil {
					t.Fatalf("the reviewer was never reached: %v", err)
				}
				if strings.Count(string(got), "## project rules\nHEAD-RULE-B1221\n") < minimum || strings.Contains(string(got), "RELAXED-B1221") {
					t.Fatalf("the commit was not judged by HEAD's rules:\n%s", got)
				}
				if err := os.Remove(packets); err != nil {
					t.Fatal(err)
				}
			}
			judged(t, 1)
			f.mustGit(t, f.repo, "rm", "-q", "-f", b1221Rules)
			judged(t, 1) // the deleted file is skipped like any deletion (B1228); HEAD's rule judges the rest
		})
	}
}

// TestB1221SymlinkOutsideRepoSaysWhy: (d) `.claude` is a symlink to a folder
// outside the repository. The file stays refused, with the true reason and
// one fix line instead of "does not exist".
func TestB1221SymlinkOutsideRepoSaysWhy(t *testing.T) {
	for _, isolation := range []string{"worktree", "export"} {
		t.Run(isolation, func(t *testing.T) {
			f, packets := b1221Setup(t, isolation)
			outside := filepath.Join(f.dir, "outside-claude")
			b460Write(t, filepath.Join(outside, "plans", "blocks", "coder-rules.md"), "OUTSIDE-RULE-B1221\n")
			if err := os.RemoveAll(filepath.Join(f.repo, ".claude")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(f.repo, ".claude")); err != nil {
				t.Fatal(err)
			}
			b460Write(t, filepath.Join(f.repo, "app/a.php"), "<?php echo 2;\n")
			f.mustGit(t, f.repo, "add", "app/a.php")

			for _, args := range [][]string{{"review", "--staged", "--max", "120"}, {"review", "--base", "HEAD", "--max", "120"}} {
				code, text := f.call(t, f.repo, args...)
				if code == 0 || strings.Count(text, `context.rules: "`+b1221Rules+`" leads outside the repository`) != 1 || strings.Contains(text, "does not exist") {
					t.Fatalf("%v: want the true reason once: %d\n%s", args, code, text)
				}
				if strings.Count(text, "fix: ") != 1 {
					t.Fatalf("%v: want one fix line:\n%s", args, text)
				}
			}
			if _, err := os.Stat(packets); err == nil {
				t.Fatal("a review ran with a rules file outside the repository")
			}
		})
	}
}

// TestB1221HookCommitOfManyFiles: (e) the customer's commit: `hook install
// --force`, then a real `git commit` of 24 staged files ends with no
// context-unreadable; under export isolation the commit lands.
func TestB1221HookCommitOfManyFiles(t *testing.T) {
	for _, isolation := range []string{"worktree", "export"} {
		t.Run(isolation, func(t *testing.T) {
			f, packets := b1221Setup(t, isolation)
			f.cf(t, "hook", "install", "--force", "--max", "300")
			for i := 0; i < 24; i++ {
				b460Write(t, filepath.Join(f.repo, fmt.Sprintf("app/Models/M%02d.php", i)), fmt.Sprintf("<?php\nclass M%02d {}\n", i))
			}
			f.mustGit(t, f.repo, "add", "app")
			code, text := f.git(t, f.repo, "commit", "-qm", "many files")
			b1221Check(t, isolation, packets, text, code)
			if isolation == "export" {
				if staged := f.mustGit(t, f.repo, "diff", "--cached", "--name-only"); staged != "" {
					t.Fatalf("the commit left files staged: %s", staged)
				}
			}
		})
	}
}

// TestB1221CoderBlockReviewInWorktree: (a) a coder block under worktree
// isolation is reviewed in its own git worktree, which holds no git-ignored
// files (this path stays after B1222); the review reads the rules file from
// the run's working tree and approves with the rules in the packet.
func TestB1221CoderBlockReviewInWorktree(t *testing.T) {
	f, packets := b1221Setup(t, "worktree")
	run := "r-b1221-coder"
	f.cf(t, "run", "start", "--cwd", ".", "--run", run)
	b460Write(t, filepath.Join(f.repo, ".code-forge", "b1221-acceptance.yml"), "- clause: coder block review\n  kind: human_check\n")
	f.cf(t, "block", "open", "B1", "--run", run, "--level", "L2", "--acceptance", ".code-forge/b1221-acceptance.yml", "--owned", "app/Models/User.php")
	tree := ""
	for _, line := range strings.Split(f.mustGit(t, f.repo, "worktree", "list", "--porcelain"), "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok && path != f.repo {
			tree = path
		}
	}
	if tree == "" {
		t.Fatal("block open made no worktree")
	}
	if _, err := os.Stat(filepath.Join(tree, b1221Rules)); !os.IsNotExist(err) {
		t.Fatalf("fixture: the block worktree holds the git-ignored rules file (%v)", err)
	}
	b460Write(t, filepath.Join(tree, "app/Models/User.php"), "<?php\nclass User {}\n")
	f.cf(t, "review-file", "app/Models/User.php", "--block", "B1", "--run", run)
	code, text := f.call(t, f.repo, "review-file", "--wait-block", "B1", "--run", run, "--max", "120s")
	if code != 0 || strings.Contains(text, "context-unreadable") || !strings.Contains(text, "approved") {
		t.Fatalf("coder block review in its worktree: %d\n%s", code, text)
	}
	got, err := os.ReadFile(packets)
	if err != nil || !strings.Contains(string(got), "RULE-B1221") {
		t.Fatalf("the reviewer did not get the git-ignored rules: %v\n%s", err, got)
	}
}
