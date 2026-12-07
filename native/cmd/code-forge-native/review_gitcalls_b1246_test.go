package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/worker"
)

// b1246Sample is the B1233 research sample, kept here so this file builds
// on its own: the B1077 hook repo with n new Go files staged, an isolated
// HOME, the instant fake reviewer behind a wrapper that logs each call, and
// a git wrapper that logs each git call with the pid of the process that
// ran it.
type b1246Sample struct {
	b1077Fixture
	calls, gitLog string
	files         []string
}

func b1246Setup(t *testing.T, n int) b1246Sample {
	t.Helper()
	f := b1077Setup(t)
	s := b1246Sample{b1077Fixture: f, calls: filepath.Join(f.dir, "calls"), gitLog: filepath.Join(f.dir, "git.log")}
	approve := filepath.Join(f.dir, "approve")
	findings := filepath.Join(f.dir, "findings")
	for dir, mode := range map[string]string{approve: "approve", findings: "findings"} {
		b460Write(t, filepath.Join(dir, "claude"), b553Claude)
		b460Write(t, filepath.Join(dir, "mode"), mode)
		if err := os.Chmod(filepath.Join(dir, "claude"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	// A packet that carries the marker goes to the findings fake.
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\necho call >> '"+s.calls+"'\ncase \"$in\" in\n*B1233-FINDING*) printf '%s' \"$in\" | '"+findings+"/claude' ;;\n*) printf '%s' \"$in\" | '"+approve+"/claude' ;;\nesac\n")
	real, err := b1246RealGit()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\necho \"$PPID $*\" >> '" + s.gitLog + "'\nexec '" + real + "' \"$@\"\n"
	b460Write(t, filepath.Join(f.bin, "git"), wrapper)
	if err := os.Chmod(filepath.Join(f.bin, "git"), 0755); err != nil {
		t.Fatal(err)
	}
	add := []string{"add", "--"}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("src/f%02d.go", i)
		b460Write(t, filepath.Join(f.repo, name), fmt.Sprintf("package src\n\nconst F%02d = %d\n", i, i))
		add = append(add, name)
		s.files = append(s.files, name)
	}
	f.mustGit(t, f.repo, add...)
	return s
}

// b1246RealGit is the first git on PATH, found before the wrapper goes in.
func b1246RealGit() (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path := filepath.Join(dir, "git")
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("git not on PATH")
}

func (s b1246Sample) reviewerCalls(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(s.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(data), "call\n")
}

var b1246Line = regexp.MustCompile(`(?m)^review: (\S+)  (.+)$`)

// b1246Labels is each file's `review: <file>  <label>` line.
func b1246Labels(text string) map[string]string {
	out := map[string]string{}
	for _, m := range b1246Line.FindAllStringSubmatch(text, -1) {
		out[m[1]] = m[2]
	}
	return out
}

func (s b1246Sample) approved(labels map[string]string) int {
	n := 0
	for _, file := range s.files {
		if labels[file] == "approved" {
			n++
		}
	}
	return n
}

// b1246Calls is the git log's argument lines with object ids and the
// sample's file names masked, so one kind of call counts as one key.
func b1246Calls(t *testing.T, s b1246Sample) []string {
	t.Helper()
	data, err := os.ReadFile(s.gitLog)
	if err != nil {
		t.Fatal(err)
	}
	sha := regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	names := []string{}
	for _, f := range s.files {
		names = append(names, regexp.QuoteMeta(f))
	}
	file := regexp.MustCompile(strings.Join(names, "|"))
	out := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		_, args, ok := strings.Cut(line, " ")
		if ok {
			out = append(out, file.ReplaceAllString(sha.ReplaceAllString(args, "<sha>"), "<file>"))
		}
	}
	return out
}

func b1246Count(calls []string, match func(string) bool) int {
	n := 0
	for _, c := range calls {
		if match(c) {
			n++
		}
	}
	return n
}

// Clause 1: in the 50-file staged review, the per-ticket change listing,
// the config read, the base check, the common-dir lookup and the per-file
// tree/blob reads each run at most 3 times in total, and the whole review
// makes at most 12 git calls per file.
func TestB1246StagedGitCallsShared(t *testing.T) {
	s := b1246Setup(t, 50)
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	if approved := s.approved(b1246Labels(text)); code != 0 || approved != 50 {
		t.Fatalf("review --staged = %d, approved %d of 50 files\n%s", code, approved, text)
	}
	// One reviewer call per file. The 10 s bound is TestB1233BatchQueue50Files'.
	if n := s.reviewerCalls(t); n != 50 {
		t.Errorf("reviewer calls = %d, want 50", n)
	}
	calls := b1246Calls(t, s)
	if n := b1246Count(calls, func(c string) bool { return strings.Contains(c, "<file>") }); n == 0 {
		t.Fatalf("no git call names a sample file; the log or its mask is wrong:\n%s", strings.Join(calls, "\n"))
	}
	limits := []struct {
		name  string
		runs  bool // the review must run it at least once
		match func(string) bool
	}{
		{"status --porcelain", true, func(c string) bool { return strings.HasPrefix(c, "status --porcelain") }},
		{"diff --name-only of the base", true, func(c string) bool { return c == "diff --name-only -z <sha>" }},
		{"ls-tree of the top folder (.code-forge.yml)", true, func(c string) bool {
			return c == "ls-tree -z --full-tree <sha>" || strings.HasSuffix(c, "-- .code-forge.yml")
		}},
		{"rev-parse --verify of the base", true, func(c string) bool { return c == "rev-parse --verify -q <sha>^{commit}" }},
		{"rev-parse --git-common-dir (main checkout)", true, func(c string) bool {
			return c == "rev-parse --path-format=absolute --git-common-dir"
		}},
		{"ls-tree of one file", false, func(c string) bool {
			return strings.HasPrefix(c, "ls-tree") && strings.HasSuffix(c, "-- <file>")
		}},
		{"cat-file blob", false, func(c string) bool { return strings.HasPrefix(c, "cat-file blob ") }},
		{"hash-object of a stored blob", false, func(c string) bool { return strings.HasPrefix(c, "hash-object") }},
	}
	for _, l := range limits {
		n := b1246Count(calls, l.match)
		if n > 3 {
			t.Errorf("%s ran %d times in a 50-file staged review, want at most 3", l.name, n)
		}
		if l.runs && n == 0 {
			t.Errorf("%s never ran; the matcher no longer matches the review's git call", l.name)
		}
	}
	// rev-parse --show-toplevel runs neither per file nor per ticket: the
	// 50-file review makes no more of them than a 3-file review.
	top := func(c string) bool {
		return strings.HasPrefix(c, "rev-parse") && strings.Contains(c, "--show-toplevel")
	}
	small := b1246Setup(t, 3)
	if code, text := small.call(t, small.repo, "review", "--staged", "--max", "300"); code != 0 || small.approved(b1246Labels(text)) != 3 {
		t.Fatalf("3-file review --staged = %d\n%s", code, text)
	}
	smallTop, bigTop := b1246Count(b1246Calls(t, small), top), b1246Count(calls, top)
	t.Logf("rev-parse --show-toplevel: 3 files %d, 50 files %d", smallTop, bigTop)
	if smallTop == 0 {
		t.Errorf("rev-parse --show-toplevel never ran in the 3-file review; the matcher no longer matches")
	}
	if bigTop > smallTop {
		t.Errorf("rev-parse --show-toplevel ran %d times for 50 files and %d for 3; it grows with files", bigTop, smallTop)
	}
	if len(calls) > 12*50 {
		t.Errorf("the 50-file staged review made %d git calls, want at most %d (12 per file)", len(calls), 12*50)
	}
}

// Clause 2a: a live working tree's change listing is never shared: an
// unstaged edit and a new untracked file made between two listings in one
// process are both seen. worker.ComputeFileSet is the worker's per-ticket
// listing (computeFileSet, the one each block-review ticket runs); it goes
// through review.SnapshotRead, whose store lives for the whole process. Two
// calls in this one test process are therefore the two tickets of a worker:
// a listing stored by the first call would be served to the second here.
func TestB1246LiveWorktreeNotShared(t *testing.T) {
	f := b1077Setup(t)
	base := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	before, ok, err := worker.ComputeFileSet(f.repo, base)
	if !ok || err != nil {
		t.Fatalf("first listing ok=%v err=%v", ok, err)
	}
	tracked := f.mustGit(t, f.repo, "ls-files", "-z")
	first, _, _ := strings.Cut(tracked, "\x00")
	if first == "" {
		t.Fatal("no tracked file to edit")
	}
	b460Write(t, filepath.Join(f.repo, first), "edited between two tickets\n")
	b460Write(t, filepath.Join(f.repo, "b1246-new.txt"), "new file\n")
	after, ok, err := worker.ComputeFileSet(f.repo, base)
	if !ok || err != nil {
		t.Fatalf("second listing ok=%v err=%v", ok, err)
	}
	for _, want := range []string{first, "b1246-new.txt"} {
		if slices.Contains(before, want) {
			t.Fatalf("%s listed before it changed: %v", want, before)
		}
		if !slices.Contains(after, want) {
			t.Errorf("%s changed between two listings but the second listing is %v", want, after)
		}
	}
}

// Clause 2b: a staged file changed between two staged reviews is reviewed
// with its new bytes. The first staged bytes carry the marker that routes a
// packet to the findings fake; the second staged bytes are clean. Any stored
// copy of the first bytes reaching the second packet (file text, tree blob or
// cache) brings the marker back and turns src/a.txt into a finding.
func TestB1246ChangedIndexMisses(t *testing.T) {
	s := b1246Setup(t, 3)
	b460Write(t, filepath.Join(s.repo, "src", "a.txt"), "hello\nWORLD B1233-FINDING\nthree\n")
	s.mustGit(t, s.repo, "add", "--", "src/a.txt")
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	labels := b1246Labels(text)
	if code == 0 || labels["src/a.txt"] != "1 finding" || s.approved(labels) != 3 {
		t.Fatalf("first review --staged = %d, src/a.txt = %q, approved %d of 3; want 1 finding on src/a.txt\n%s", code, labels["src/a.txt"], s.approved(labels), text)
	}
	before := s.reviewerCalls(t)
	b460Write(t, filepath.Join(s.repo, "src", "a.txt"), "hello\nworld, second staged bytes\nthree\n")
	s.mustGit(t, s.repo, "add", "--", "src/a.txt")
	code, text = s.call(t, s.repo, "review", "--staged", "--max", "300")
	labels = b1246Labels(text)
	if code != 0 || labels["src/a.txt"] != "approved" {
		t.Fatalf("second review --staged = %d, src/a.txt = %q; want the new clean staged bytes approved\n%s", code, labels["src/a.txt"], text)
	}
	if after := s.reviewerCalls(t); after-before < 1 {
		t.Fatalf("reviewer calls %d before and %d after the second review; want src/a.txt sent again", before, after)
	}
}

// Clause 3: a 10-file staged review gives the same result JSON and the same
// reviewer calls with sharing on and off (CODE_FORGE_GIT_SHARE=off), and
// the shared run makes fewer git calls.
func TestB1246SameResult(t *testing.T) {
	mask := regexp.MustCompile(`"(base|run|block)":"[^"]*"`)
	run := func(off bool) (string, int, int) {
		s := b1246Setup(t, 10)
		if off {
			s.b1077Fixture.env = append(slices.Clone(s.b1077Fixture.env), "CODE_FORGE_GIT_SHARE=off")
		}
		code, text := s.call(t, s.repo, "review", "--staged", "--json", "--max", "300")
		line := ""
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, `{"ok":`) {
				line = l
			}
		}
		if code != 0 || line == "" {
			t.Fatalf("review --staged --json (share off=%v) = %d\n%s", off, code, text)
		}
		return mask.ReplaceAllString(line, `"$1":"*"`), s.reviewerCalls(t), len(b1246Calls(t, s))
	}
	offJSON, offCalls, offGit := run(true)
	onJSON, onCalls, onGit := run(false)
	if onJSON != offJSON {
		t.Errorf("result JSON differs\nshared:   %s\nunshared: %s", onJSON, offJSON)
	}
	if onCalls != offCalls || onCalls != 10 {
		t.Errorf("reviewer calls shared %d, unshared %d, want 10 both", onCalls, offCalls)
	}
	if onGit >= offGit {
		t.Errorf("git calls shared %d, unshared %d; want fewer when shared", onGit, offGit)
	}
}

// Fix-2: git allows \x01 in a path. A changed tracked file named a\x01b.txt
// plus later-sorting changed files and an untracked file are all listed, in a
// live working tree and in an immutable review --staged snapshot (read twice,
// so the second listing comes from the shared store).
func TestB1246FileSetOddNames(t *testing.T) {
	odd := "a\x01b.txt"
	setup := func(t *testing.T, f b1077Fixture, repo string) []string {
		t.Helper()
		for _, name := range []string{odd, "m.txt", "z.txt"} {
			b460Write(t, filepath.Join(repo, name), "edited "+name+"\n")
		}
		b460Write(t, filepath.Join(repo, "u.txt"), "untracked\n")
		want := []string{odd, "m.txt", "u.txt", "z.txt"}
		slices.Sort(want)
		return want
	}
	check := func(t *testing.T, repo, base string, want []string) {
		t.Helper()
		got, ok, err := worker.ComputeFileSet(repo, base)
		if !ok || err != nil {
			t.Fatalf("ComputeFileSet ok=%v err=%v", ok, err)
		}
		got = slices.Clone(got)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("file set has %d files %q, want %d files %q", len(got), got, len(want), want)
		}
	}
	f := b1077Setup(t)
	if err := os.WriteFile(filepath.Join(f.repo, odd), []byte("one\n"), 0644); err != nil {
		t.Skipf("file system refuses a name with \\x01: %v", err)
	}
	b460Write(t, filepath.Join(f.repo, "m.txt"), "one\n")
	b460Write(t, filepath.Join(f.repo, "z.txt"), "one\n")
	f.mustGit(t, f.repo, "add", "-A")
	f.mustGit(t, f.repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "odd names")
	base := strings.TrimSpace(f.mustGit(t, f.repo, "rev-parse", "HEAD"))

	t.Run("snapshot", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("TMPDIR", tmp)
		snap := filepath.Join(tmp, "code-forge-staged-b1246", "repo")
		f.mustGit(t, f.repo, "clone", "-q", "--shared", "--no-checkout", f.repo, snap)
		f.mustGit(t, snap, "checkout", "-q", "--detach", base)
		b460Write(t, filepath.Join(snap, ".git", "info", "exclude"), ".code-forge/\n")
		if _, ok := review.StagedSnapshotKey(snap); !ok {
			t.Fatalf("%s is not taken as a staged snapshot", snap)
		}
		want := setup(t, f, snap)
		check(t, snap, base, want)
		check(t, snap, base, want)
	})
	t.Run("live", func(t *testing.T) {
		want := setup(t, f, f.repo)
		check(t, f.repo, base, want)
		check(t, f.repo, base, want)
	})
}
