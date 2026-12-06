package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// b1243Sample is the B1233 research sample, kept here so this test builds on
// its own: the B1077 hook repo with n new Go files staged, an isolated HOME,
// the instant fake reviewer, and a git wrapper that logs each git call.
type b1243Sample struct {
	b1077Fixture
	gitLog string
	files  []string
}

func b1243Setup(t *testing.T, n int) b1243Sample {
	t.Helper()
	f := b1077Setup(t)
	s := b1243Sample{b1077Fixture: f, gitLog: filepath.Join(f.dir, "git.log")}
	approve := filepath.Join(f.dir, "approve")
	b460Write(t, filepath.Join(approve, "claude"), b553Claude)
	b460Write(t, filepath.Join(approve, "mode"), "approve")
	if err := os.Chmod(filepath.Join(approve, "claude"), 0755); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\nexec '"+approve+"/claude'\n")
	real, err := b1243RealGit()
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.bin, "git"), "#!/bin/sh\necho \"$PPID $*\" >> '"+s.gitLog+"'\nexec '"+real+"' \"$@\"\n")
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

// b1243RealGit is the first git on PATH, found before the wrapper goes in.
func b1243RealGit() (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path := filepath.Join(dir, "git")
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("git not on PATH")
}

var b1243Line = regexp.MustCompile(`(?m)^review: (\S+)  (.+)$`)

// b1243Approved counts the sample's files whose `review: <file>  <label>`
// line says approved.
func (s b1243Sample) b1243Approved(text string) int {
	labels := map[string]string{}
	for _, m := range b1243Line.FindAllStringSubmatch(text, -1) {
		labels[m[1]] = m[2]
	}
	n := 0
	for _, file := range s.files {
		if labels[file] == "approved" {
			n++
		}
	}
	return n
}

// b1243GitCalls runs `review --staged` on the sample with n new files and
// returns the git calls its git wrapper logged (every process of the review,
// the worker included).
func b1243GitCalls(t *testing.T, n int) int {
	t.Helper()
	s := b1243Setup(t, n)
	// the setup's own `git add` is not part of the review
	if err := os.Remove(s.gitLog); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	if approved := s.b1243Approved(text); code != 0 || approved != n {
		t.Fatalf("review --staged = %d, approved %d of %d files\n%s", code, approved, n, text)
	}
	data, err := os.ReadFile(s.gitLog)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

// Clause 1: the git calls of a staged review grow linearly with the file
// count. Each ticket used to read the diff of every other file of the block
// (ls-files, diff and moved-code peer diffs), so 3x the files made about 8x
// the calls; with the shared reads 3x the files makes at most 4.5x the calls
// and no file costs more than 60 git calls.
func TestB1243GitCallsGrowLinearly(t *testing.T) {
	small, large := 12, 36
	few := b1243GitCalls(t, small)
	many := b1243GitCalls(t, large)
	t.Logf("git calls: %d files = %d, %d files = %d", small, few, large, many)
	if ratio := float64(many) / float64(few); ratio > 4.5 {
		t.Fatalf("git calls grew %.2fx for 3x the files (%d files: %d calls, %d files: %d calls), want at most 4.5x", ratio, small, few, large, many)
	}
	if per := float64(many) / float64(large); per > 60 {
		t.Fatalf("%d files made %d git calls (%.1f per file), want at most 60 per file", large, many, per)
	}
}
