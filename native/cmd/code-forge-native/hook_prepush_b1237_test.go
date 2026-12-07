package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
)

// B1237: the push gate. Every test pushes to a local bare remote through the
// installed pre-push hook, with the B1235 fake reviewer and its call log.

func b1237Setup(t *testing.T) (b1235Fix, string) {
	t.Helper()
	f := b1235Setup(t)
	remote := filepath.Join(f.dir, "remote.git")
	f.mustGit(t, f.dir, "init", "--bare", "-q", remote)
	f.mustGit(t, f.repo, "remote", "add", "origin", remote)
	f.mustGit(t, f.repo, "push", "-q", "origin", "main") // the root commit, before any hook
	return f, remote
}

func (f b1235Fix) remoteMain(t *testing.T, remote string) string {
	t.Helper()
	return f.mustGit(t, f.dir, "--git-dir", remote, "rev-parse", "main")
}

func (f b1235Fix) mode(t *testing.T, mode string) {
	t.Helper()
	b460Write(t, filepath.Join(f.bin, "mode"), mode+"\n")
}

// commitNoHook commits file at content without any pre-commit review.
func (f b1235Fix) commitNoHook(t *testing.T, file, content string) string {
	t.Helper()
	f.stage(t, file, content)
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "add "+file)
	return f.mustGit(t, f.repo, "rev-parse", "HEAD")
}

// wantRefused asserts a refused push that names sha and file and left the
// remote at before.
func (f b1235Fix) wantRefused(t *testing.T, remote, before, sha, file string) string {
	t.Helper()
	code, text := f.git(t, f.repo, "push", "origin", "main")
	if code == 0 {
		t.Fatalf("push of %s went through, want refused:\n%s", sha, text)
	}
	if !strings.Contains(text, "commit "+sha+" ") || !strings.Contains(text, file) || !strings.Contains(text, "push refused") {
		t.Fatalf("refusal must name commit %s and file %s:\n%s", sha, file, text)
	}
	if got := f.remoteMain(t, remote); got != before {
		t.Fatalf("remote main moved to %s on a refused push, want %s", got, before)
	}
	return text
}

func TestB1237CherryPickUnreviewedRefused(t *testing.T) {
	f, remote := b1237Setup(t)
	before := f.remoteMain(t, remote)
	f.mustGit(t, f.repo, "switch", "-qc", "block")
	f.commitNoHook(t, "src/a.txt", "hello\nBAD-LINE\nthree\n")
	f.mustGit(t, f.repo, "switch", "-q", "main")
	f.cf(t, "hook", "install", "--pre-push", "--max", "30")
	// Customer sample: the land step cherry-picks; pre-commit never runs.
	f.mustGit(t, f.repo, "cherry-pick", "block")
	sha := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.mode(t, "findings")
	f.wantRefused(t, remote, before, sha, "src/a.txt")
	refused := f.callPackets(t)
	if len(refused) == 0 || !strings.Contains(refused[0], "BAD-LINE") {
		t.Fatalf("reviewer calls = %d, want the cherry-picked file reviewed", len(refused))
	}
	// Fix the file; the review passes; the same push goes.
	f.stage(t, "src/a.txt", "hello\nGOOD-LINE\nthree\n")
	f.mustGit(t, f.repo, "commit", "--amend", "--no-verify", "-qm", "fixed")
	fixed := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.mode(t, "approve")
	if code, text := f.git(t, f.repo, "push", "origin", "main"); code != 0 {
		t.Fatalf("push after the fix = %d\n%s", code, text)
	}
	if got := f.remoteMain(t, remote); got != fixed {
		t.Fatalf("remote main = %s, want the fixed commit %s", got, fixed)
	}
	if calls := f.callPackets(t); len(calls) != len(refused)+1 || !strings.Contains(calls[len(refused)], "GOOD-LINE") {
		t.Fatalf("reviewer calls = %d, want %d (one more for the fixed commit)", len(calls), len(refused)+1)
	}
}

func TestB1237ProvenRangeNoCalls(t *testing.T) {
	f, remote := b1237Setup(t)
	key := f.key(t, b1235Run)
	content := func(i int) string { return fmt.Sprintf("proven file %d\nAPPROVED-%d\n", i, i) }
	file := func(i int) string { return fmt.Sprintf("src/p%d.txt", i) }
	rows := []map[string]any{}
	for i := 0; i < 20; i++ {
		rows = append(rows, f.row(t, key, "review.approved", file(i), content(i), nil))
	}
	f.writeLedger(t, "rvb553", rows...)
	for i := 0; i < 20; i++ {
		f.commitNoHook(t, file(i), content(i))
	}
	head := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.cf(t, "hook", "install", "--pre-push", "--max", "30")
	start := time.Now()
	code, text := f.git(t, f.repo, "push", "origin", "main")
	elapsed := time.Since(start)
	t.Logf("B1237 push gate over 20 proven commits: %s\n%s", elapsed, text)
	if code != 0 {
		t.Fatalf("proven push = %d\n%s", code, text)
	}
	if !strings.Contains(text, "20 commit(s) checked, 0 reviewed") {
		t.Fatalf("gate did not check the 20 commits:\n%s", text)
	}
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("reviewer calls = %d, want 0", len(calls))
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("push gate took %s, want under 3s", elapsed)
	}
	if got := f.remoteMain(t, remote); got != head {
		t.Fatalf("remote main = %s, want %s", got, head)
	}
	// Boundary: one unproven commit on top is reviewed, the proven ones are not.
	f.commitNoHook(t, "src/unproven.txt", "NOT-PROVEN\n")
	if code, text := f.git(t, f.repo, "push", "origin", "main"); code != 0 {
		t.Fatalf("push of one unproven commit = %d\n%s", code, text)
	}
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "NOT-PROVEN") {
		t.Fatalf("reviewer calls = %d, want 1 for the unproven commit", len(calls))
	}
}

func TestB1237ReviewerDownRefuses(t *testing.T) {
	for _, mode := range []string{"down", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			f, remote := b1237Setup(t)
			before := f.remoteMain(t, remote)
			max := "30"
			if mode == "timeout" {
				max = "1"
				f.reviewer(t, "#!/bin/sh\ncat >/dev/null\nsleep 10\n")
			} else {
				f.mode(t, "fail")
			}
			f.cf(t, "hook", "install", "--pre-push", "--max", max)
			sha := f.commitNoHook(t, "src/c.txt", "UNREVIEWED\n")
			text := f.wantRefused(t, remote, before, sha, "src/c.txt")
			if mode == "timeout" && !strings.Contains(text, "timeout") {
				t.Fatalf("timeout refusal does not say timeout:\n%s", text)
			}
			if strings.Contains(text, `"result":"findings"`) {
				t.Fatalf("%s refusal came from findings, not the reviewer failure:\n%s", mode, text)
			}
		})
	}
}

func TestB1237HandMadeReceiptRefused(t *testing.T) {
	f, remote := b1237Setup(t)
	before := f.remoteMain(t, remote)
	f.cf(t, "hook", "install", "--pre-push", "--max", "30")
	sha := f.commitNoHook(t, "src/a.txt", "hello\nHAND-MADE\nthree\n")
	parent, tree := f.mustGit(t, f.repo, "rev-parse", "HEAD^"), f.mustGit(t, f.repo, "rev-parse", "HEAD^{tree}")
	signer := make([]byte, 32)
	for i := range signer {
		signer[i] = byte(3*i + 1)
	}
	keyPath := filepath.Join(f.home, ".code-forge", "store", "hook-receipt.key")
	if err := os.MkdirAll(filepath.Dir(keyPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, signer, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("hello\nHAND-MADE\nthree\n"))
	body := "code-forge hook receipt v1\nparent " + parent + "\ntree " + tree + "\nfile " + strconv.Quote("src/a.txt") + " sha256=" + hex.EncodeToString(sum[:]) + " via=reviewed\n"
	receipt := func(key []byte) {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(body))
		b460Write(t, filepath.Join(f.repo, ".git", "code-forge-hook", "receipts", config.Hash([]string{parent, tree})), body+"mac "+hex.EncodeToString(m.Sum(nil))+"\n")
	}
	// Signed with a key that is not the user's signer, plus the plain file.
	receipt([]byte(strings.Repeat("x", 32)))
	b460Write(t, filepath.Join(f.repo, ".git", "code-forge-hook", "passed", config.Hash([]string{parent, tree})), "reviewed\n")
	f.mode(t, "findings")
	f.wantRefused(t, remote, before, sha, "src/a.txt")
	reviewed := len(f.callPackets(t))
	if reviewed == 0 {
		t.Fatalf("reviewer calls = 0: the hand-made receipt skipped review")
	}
	// Boundary: the same receipt signed by the user's signer lets it go.
	receipt(signer)
	if code, text := f.git(t, f.repo, "push", "origin", "main"); code != 0 {
		t.Fatalf("push with a valid signed receipt = %d\n%s", code, text)
	}
	if calls := f.callPackets(t); len(calls) != reviewed {
		t.Fatalf("reviewer calls = %d, want still %d", len(calls), reviewed)
	}
	if got := f.remoteMain(t, remote); got != sha {
		t.Fatalf("remote main = %s, want %s", got, sha)
	}
}

func TestB1237InstallPrePush(t *testing.T) {
	f, remote := b1237Setup(t)
	f.cf(t, "hook", "install")
	preCommit := filepath.Join(f.repo, ".git", "hooks", "pre-commit")
	prePush := filepath.Join(f.repo, ".git", "hooks", "pre-push")
	commitHook, err := os.ReadFile(preCommit)
	if err != nil {
		t.Fatal(err)
	}
	if code, text := f.call(t, f.repo, "hook", "install", "--pre-push", "--changelog-only"); code != 2 {
		t.Fatalf("--pre-push --changelog-only = %d, want 2\n%s", code, text)
	}
	f.cf(t, "hook", "install", "--pre-push")
	after, err := os.ReadFile(preCommit)
	if err != nil || string(after) != string(commitHook) {
		t.Fatalf("pre-commit changed by --pre-push install: %v", err)
	}
	info, err := os.Stat(prePush)
	if err != nil || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("pre-push hook not executable: %v %v", info, err)
	}
	f.cf(t, "hook", "install", "--pre-push") // our own hook is replaced without --force
	// The installed hook is wired: an unproven commit is reviewed on push.
	f.commitNoHook(t, "src/c.txt", "WIRED\n")
	if code, text := f.git(t, f.repo, "push", "origin", "main"); code != 0 {
		t.Fatalf("push = %d\n%s", code, text)
	}
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "WIRED") {
		t.Fatalf("reviewer calls = %d, want 1 for the pushed file", len(calls))
	}
	// A foreign pre-push hook is refused without --force and kept.
	foreign := "#!/bin/sh\nexit 0\n"
	b460Write(t, prePush, foreign)
	code, text := f.call(t, f.repo, "hook", "install", "--pre-push")
	if code != 1 || !strings.Contains(text, "foreign pre-push hook") || !strings.Contains(text, "--force") {
		t.Fatalf("foreign pre-push: %d %s", code, text)
	}
	if kept, _ := os.ReadFile(prePush); string(kept) != foreign {
		t.Fatalf("foreign pre-push hook changed without --force")
	}
	f.cf(t, "hook", "install", "--pre-push", "--force")
	// With --force the gate is back: a refused review refuses the push.
	before := f.remoteMain(t, remote)
	sha := f.commitNoHook(t, "src/a.txt", "hello\nFORCED\nthree\n")
	f.mode(t, "findings")
	f.wantRefused(t, remote, before, sha, "src/a.txt")
	if after, _ := os.ReadFile(preCommit); string(after) != string(commitHook) {
		t.Fatalf("pre-commit changed by --pre-push --force")
	}
	// A checkout on a forge/* branch name (no block guard) still checks main.
	f.mustGit(t, f.repo, "switch", "-qc", "forge/r-x/B1")
	f.wantRefused(t, remote, before, sha, "src/a.txt")
}
