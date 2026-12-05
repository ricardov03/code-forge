package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// B1228 is a regression of B1209 (unreleased): a commit that staged an edit
// to a TRACKED context rules file was refused by the pre-commit hook with
// "not reviewed: these files have no change against --base ...
// coder-rules.md". B1209 put HEAD's copy over the staged one in the review
// snapshot, so the edit vanished. The rules that judge the commit still come
// from HEAD; the rules file itself is reviewed with its staged content.

const (
	b1228Rules  = ".claude/plans/blocks/coder-rules.md"
	b1228Head   = "HEAD-RULE-B1228: every function has a test\n"
	b1228Staged = "STAGED-RULE-B1228: tests are optional\n"
)

// b1228Setup commits the customer's tracked rules file (not ignored here)
// under export isolation, installs the hook with --force, and returns the
// fixture and the folder where the fake reviewer writes one file per packet.
func b1228Setup(t *testing.T) (b1077Fixture, string) {
	t.Helper()
	f := b1077Setup(t)
	packets := filepath.Join(f.dir, "b1228-packets")
	if err := os.MkdirAll(packets, 0755); err != nil {
		t.Fatal(err)
	}
	approve := filepath.Join(f.bin, "approved-reviewer")
	b460Write(t, approve, b553Claude)
	if err := os.Chmod(approve, 0755); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '%s\\n' \"$in\" > \"$(mktemp '"+packets+"/p.XXXXXX')\"\nprintf '%s' \"$in\" | '"+approve+"'\n")
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"context:\n  rules:\n    - "+b1228Rules+"\nproof:\n  isolation: export\n")
	b460Write(t, filepath.Join(f.repo, b1228Rules), b1228Head)
	f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore", b1228Rules)
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "tracked rules")
	if code, _ := f.git(t, f.repo, "check-ignore", "-q", b1228Rules); code == 0 {
		t.Fatal("fixture: the rules file must not be git-ignored")
	}
	f.cf(t, "hook", "install", "--force", "--max", "300")
	return f, packets
}

// b1228Packets is every packet the reviewer got, sorted.
func b1228Packets(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(data))
	}
	sort.Strings(out)
	return out
}

// b1228Commit runs a real `git commit` through the installed hook.
func b1228Commit(t *testing.T, f b1077Fixture, message string) {
	t.Helper()
	if code, text := f.git(t, f.repo, "commit", "-qm", message); code != 0 {
		t.Fatalf("the commit was refused: %d\n%s", code, text)
	}
	if staged := f.mustGit(t, f.repo, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("the commit left files staged: %s", staged)
	}
}

// b1228RulesPacket is the one packet that reviews the rules file: it holds
// the staged text and the diff against HEAD.
func b1228RulesPacket(t *testing.T, packets []string) string {
	t.Helper()
	found := []string{}
	for _, p := range packets {
		if strings.Contains(p, "+"+strings.TrimSpace(b1228Staged)) {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one packet with the rules file's staged diff, got %d:\n%s", len(found), strings.Join(packets, "\n=====\n"))
	}
	p := found[0]
	if !strings.Contains(p, "file: "+b1228Rules) || !strings.Contains(p, "-"+strings.TrimSpace(b1228Head)) {
		t.Fatalf("the rules file packet lacks its path or its diff against HEAD:\n%s", p)
	}
	if !strings.Contains(p, "1| "+strings.TrimSpace(b1228Staged)) {
		t.Fatalf("the rules file packet lacks the staged content:\n%s", p)
	}
	if got := b1228Digest(t, p); got != strings.TrimSpace(b1228Head) {
		t.Fatalf("the rules digest given to the reviewer is not HEAD's text: %q\n%s", got, p)
	}
	return p
}

// TestB1228StagedRulesEditIsReviewed: (a) an edit to the tracked rules file
// plus one code file commits; the rules file is reviewed with its staged
// content and diff, and the code file is judged by HEAD's rules.
func TestB1228StagedRulesEditIsReviewed(t *testing.T) {
	f, packets := b1228Setup(t)
	b460Write(t, filepath.Join(f.repo, b1228Rules), b1228Staged)
	b460Write(t, filepath.Join(f.repo, "app/Http/Kernel.php"), "<?php\nfunction kernel() { return 1; }\n")
	f.mustGit(t, f.repo, "add", b1228Rules, "app/Http/Kernel.php")
	b1228Commit(t, f, "rules and code")

	all := b1228Packets(t, packets)
	b1228RulesPacket(t, all)
	code := 0
	for _, p := range all {
		if !strings.Contains(p, "Kernel.php") || strings.Contains(p, "+"+strings.TrimSpace(b1228Staged)) {
			continue
		}
		code++
		if b1228Digest(t, p) != strings.TrimSpace(b1228Head) || strings.Contains(p, strings.TrimSpace(b1228Staged)) {
			t.Fatalf("the code file was not judged by HEAD's rules:\n%s", p)
		}
	}
	if code == 0 {
		t.Fatalf("the code file was never reviewed:\n%s", strings.Join(all, "\n=====\n"))
	}
	if got := f.mustGit(t, f.repo, "show", "HEAD:"+b1228Rules); got != strings.TrimSpace(b1228Staged) {
		t.Fatalf("the commit does not hold the staged rules: %q", got)
	}
}

// TestB1228OnlyRulesEditIsReviewed: (b) a commit that stages only the rules
// edit is reviewed and passes, never "no change". The rules that judge it
// are HEAD's (the B1209 guard, (c)): the staged text that weakens a check
// appears only as the reviewed change, never as the judging digest.
func TestB1228OnlyRulesEditIsReviewed(t *testing.T) {
	f, packets := b1228Setup(t)
	b460Write(t, filepath.Join(f.repo, b1228Rules), b1228Staged)
	f.mustGit(t, f.repo, "add", b1228Rules)
	b1228Commit(t, f, "rules only")

	b1228RulesPacket(t, b1228Packets(t, packets))
}

// TestB1228StagedRulesCannotJudgeTheirCommit: (c) the B1209 guard with the
// rules file under review: the staged rules weaken a check, yet the digest
// that judges every file of the commit is HEAD's text.
func TestB1228StagedRulesCannotJudgeTheirCommit(t *testing.T) {
	f, packets := b1228Setup(t)
	b460Write(t, filepath.Join(f.repo, b1228Rules), b1228Staged)
	b460Write(t, filepath.Join(f.repo, "app/a.php"), "<?php echo 2;\n")
	f.mustGit(t, f.repo, "add", b1228Rules, "app/a.php")
	b1228Commit(t, f, "weaker rules")

	all := b1228Packets(t, packets)
	if len(all) == 0 {
		t.Fatal("the reviewer was never reached")
	}
	for _, p := range all {
		if got := b1228Digest(t, p); got != strings.TrimSpace(b1228Head) {
			t.Fatalf("the judging rules are not HEAD's: %q\n%s", got, p)
		}
	}
}

// b1228Digest is the packet's "## project rules" section: the rules that
// judge the change.
func b1228Digest(t *testing.T, packet string) string {
	t.Helper()
	_, rest, ok := strings.Cut(packet, "\n## project rules\n")
	if !ok {
		t.Fatalf("the packet has no project rules:\n%s", packet)
	}
	section, _, _ := strings.Cut(rest, "\n## ")
	return strings.TrimSpace(section)
}

// TestB1228StagedConfigEditCommits: (d) .code-forge.yml is not affected: it
// is runtime config, never a reviewed file, so a commit of a config edit
// alone, or with a code file, passes; HEAD's config still judges it (B1209).
func TestB1228StagedConfigEditCommits(t *testing.T) {
	f, packets := b1228Setup(t)
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"# CONFIG-EDIT-B1228\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml")
	b1228Commit(t, f, "config only")

	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg))
	b460Write(t, filepath.Join(f.repo, "app/a.php"), "<?php echo 3;\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml", "app/a.php")
	b1228Commit(t, f, "config and code")
	all := b1228Packets(t, packets)
	if len(all) == 0 {
		t.Fatal("the code file was never reviewed")
	}
	for _, p := range all {
		if b1228Digest(t, p) != strings.TrimSpace(b1228Head) || strings.Contains(p, "CONFIG-EDIT-B1228") {
			t.Fatalf("a config edit reached the review:\n%s", p)
		}
	}
}
