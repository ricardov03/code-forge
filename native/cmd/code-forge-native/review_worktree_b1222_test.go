package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// b1222Isolated commits proof.isolation: worktree and a tracked app/a.php
// holding "echo 2" (the customer's sample), then edits it to "echo 3".
func b1222Isolated(t *testing.T) (b1077Fixture, string) {
	t.Helper()
	f := b1077Setup(t)
	packets := b1196Recorder(t, f)
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"proof:\n  isolation: worktree\n")
	b460Write(t, filepath.Join(f.repo, "app/a.php"), "<?php echo 2;\n")
	f.mustGit(t, f.repo, "add", "-A")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "isolated")
	b460Write(t, filepath.Join(f.repo, "app/a.php"), "<?php echo 3;\n")
	return f, packets
}

// b1222Leftovers lists the worktrees and forge branches the repo holds.
func b1222Leftovers(t *testing.T, f b1077Fixture) string {
	t.Helper()
	return f.mustGit(t, f.repo, "worktree", "list", "--porcelain") + "\n--\n" + f.mustGit(t, f.repo, "branch", "--list", "forge/*")
}

func b1222Check(t *testing.T, f b1077Fixture, packets, before string, args ...string) {
	t.Helper()
	_ = os.Remove(packets)
	code, text := f.call(t, f.repo, append([]string{"review"}, append(args, "--json", "--max", "120")...)...)
	if code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("review %v: %d\n%s", args, code, text)
	}
	got, err := os.ReadFile(packets)
	if err != nil {
		t.Fatalf("the reviewer was never reached: %v\n%s", err, text)
	}
	if !strings.Contains(string(got), "echo 3") {
		t.Fatalf("the packet does not hold the change under review (echo 3):\n%s", got)
	}
	if !strings.Contains(string(got), "+<?php echo 3;") || !strings.Contains(string(got), "-<?php echo 2;") {
		t.Fatalf("the packet diff is not echo 2 -> echo 3:\n%s", got)
	}
	if after := b1222Leftovers(t, f); after != before {
		t.Fatalf("review %v left a worktree or branch behind:\nbefore:\n%s\nafter:\n%s", args, before, after)
	}
}

// TestB1222PlainReviewReadsWorkingTreeInWorktreeMode: with
// proof.isolation: worktree a review-only `review` judges the working-tree
// change and leaves no block worktree or forge branch behind (B1222).
func TestB1222PlainReviewReadsWorkingTreeInWorktreeMode(t *testing.T) {
	f, packets := b1222Isolated(t)
	before := b1222Leftovers(t, f)
	b1222Check(t, f, packets, before, "--files", "app/a.php")
}

// TestB1222StagedReviewReadsIndexInWorktreeMode: `review --staged` in
// worktree mode judges the staged content, not HEAD's (B1222).
func TestB1222StagedReviewReadsIndexInWorktreeMode(t *testing.T) {
	f, packets := b1222Isolated(t)
	f.mustGit(t, f.repo, "add", "app/a.php")
	before := b1222Leftovers(t, f)
	b1222Check(t, f, packets, before, "--staged")
}

// TestB1222FailedReviewLeavesNothingBehind: a review whose reviewer fails
// still leaves no block worktree or forge branch in worktree mode (B1222).
func TestB1222FailedReviewLeavesNothingBehind(t *testing.T) {
	f, _ := b1222Isolated(t)
	f.reviewer(t, "#!/bin/sh\ncat >/dev/null\necho 'reviewer down' >&2\nexit 1\n")
	before := b1222Leftovers(t, f)
	if code, text := f.call(t, f.repo, "review", "--files", "app/a.php", "--json", "--max", "60"); code == 0 {
		t.Fatalf("a failed reviewer passed the review:\n%s", text)
	}
	if after := b1222Leftovers(t, f); after != before {
		t.Fatalf("a failed review left a worktree or branch behind:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestB1222CoderBlockStillReviewsItsWorktree: a coder block opened in
// worktree mode keeps its worktree, and its review reads the block
// worktree's content, not the main working tree's (B1222 leaves it as is).
func TestB1222CoderBlockStillReviewsItsWorktree(t *testing.T) {
	f, packets := b1222Isolated(t)
	run := "r-b1222-coder"
	f.cf(t, "run", "start", "--cwd", ".", "--run", run)
	t.Cleanup(func() { f.call(t, f.repo, "run", "end", "--run", run) })
	acceptance := filepath.Join(f.dir, "acceptance.json")
	b460Write(t, acceptance, `[{"clause":"echo prints nine","tests":["review-only"]}]`)
	// A review-only marker for another block id changes nothing for B1.
	code, out, errText := b969Exec(t, f.repo, append(f.env, reviewOnlyBlockEnv+"=R-other"), f.binary, "block", "open", "B1", "--run", run, "--level", "L2", "--acceptance", acceptance, "--owned", "app/a.php", "--json")
	if code != 0 {
		t.Fatalf("block open: %d\n%s%s", code, out, errText)
	}
	tree := ""
	for _, line := range strings.Split(f.mustGit(t, f.repo, "worktree", "list", "--porcelain"), "\n") {
		if strings.HasPrefix(line, "worktree ") && strings.TrimPrefix(line, "worktree ") != f.repo {
			tree = strings.TrimPrefix(line, "worktree ")
		}
	}
	if tree == "" || f.mustGit(t, f.repo, "branch", "--list", "forge/"+run+"/B1") == "" {
		t.Fatalf("a coder block in worktree mode got no worktree or branch:\n%s", b1222Leftovers(t, f))
	}
	b460Write(t, filepath.Join(tree, "app/a.php"), "<?php echo 9;\n")
	queued := f.cf(t, "review-file", "app/a.php", "--block", "B1", "--run", run)
	ticket := ""
	if m := regexp.MustCompile(`"ticket":"([^"]+)"`).FindStringSubmatch(queued); m != nil {
		ticket = m[1]
	}
	if ticket == "" {
		t.Fatalf("no ticket: %s", queued)
	}
	f.cf(t, "review-file", "--wait", ticket, "--max", "120s")
	got, err := os.ReadFile(packets)
	if err != nil {
		t.Fatalf("the reviewer was never reached: %v", err)
	}
	if !strings.Contains(string(got), "echo 9") || strings.Contains(string(got), "echo 3") {
		t.Fatalf("the coder block review did not read its worktree (echo 9):\n%s", got)
	}
}
