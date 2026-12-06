package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/review"
)

// B1234: review --staged keeps a per-file pass cache in the git common dir.
// Every case runs the real binary in a temp repo with an isolated HOME and
// the instant fake reviewer; the reviewer's own call log (one packet file per
// call) counts the calls per staged file.

const b1234Staged = "hello\nWORLD\nthree\n" // the fixture's working copy of src/a.txt

type b1234Fix struct {
	b1077Fixture
	calls string
}

func b1234Setup(t *testing.T) b1234Fix {
	t.Helper()
	f := b1077Setup(t)
	calls := filepath.Join(f.dir, "calls")
	if err := os.MkdirAll(calls, 0o700); err != nil {
		t.Fatal(err)
	}
	approved := filepath.Join(f.bin, "approved-reviewer")
	b460Write(t, approved, b553Claude)
	if err := os.Chmod(approved, 0o755); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nout=$(mktemp '"+calls+"/call.XXXXXX')\nprintf '%s' \"$in\" > \"$out\"\nprintf '%s' \"$in\" | '"+approved+"'\n")
	return b1234Fix{f, calls}
}

// reviewed is the number of reviewer calls whose packet reviews path.
func (f b1234Fix) reviewed(t *testing.T, path string) int {
	t.Helper()
	entries, err := os.ReadDir(f.calls)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(f.calls, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "\nfile: "+path+"\n") {
			n++
		}
	}
	return n
}

func (f b1234Fix) staged(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	code, text := f.call(t, dir, append([]string{"review", "--staged", "--json", "--max", "60"}, args...)...)
	f.forgetLedger(t)
	return code, text
}

// forgetLedger drops the temp HOME's ledger after each review: its signed
// approval rows would let the proven-file skip (B1235) pass the same bytes
// whatever the per-file cache key says, and this test measures the cache.
func (f b1234Fix) forgetLedger(t *testing.T) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(f.home, ".code-forge", "ledger")); err != nil {
		t.Fatal(err)
	}
}

func (f b1234Fix) pass(t *testing.T, args ...string) string {
	t.Helper()
	code, text := f.staged(t, f.repo, args...)
	if code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("staged review %v = %d\n%s", args, code, text)
	}
	return text
}

// stage puts text in rel and stages it.
func (f b1234Fix) stage(t *testing.T, rel, text string) {
	t.Helper()
	b460Write(t, filepath.Join(f.repo, rel), text)
	f.mustGit(t, f.repo, "add", "--", rel)
}

// commitOnly commits rel with the given text and leaves the rest of the index as it is.
func (f b1234Fix) commitOnly(t *testing.T, rel, text string) {
	t.Helper()
	b460Write(t, filepath.Join(f.repo, rel), text)
	f.mustGit(t, f.repo, "add", "--", rel)
	f.mustGit(t, f.repo, "commit", "-qm", "only "+rel, "--", rel)
}

// cacheEntries lists the per-file cache entries under the git common dir.
func (f b1234Fix) cacheEntries(t *testing.T) []string {
	t.Helper()
	common := f.mustGit(t, f.repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return b1234JSONFiles(t, filepath.Join(common, "code-forge-hook", "review-cache"))
}

func b1234JSONFiles(t *testing.T, dir string) []string {
	t.Helper()
	out := []string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return filepath.SkipDir
		}
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".json") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestB1234FileCacheSharedAcrossWorktrees(t *testing.T) {
	f := b1234Setup(t)
	f.cf(t, "hook", "install")
	f.mustGit(t, f.repo, "add", "src/a.txt", "src/b.txt")
	f.pass(t)
	if a, b := f.reviewed(t, "src/a.txt"), f.reviewed(t, "src/b.txt"); a != 1 || b != 1 {
		t.Fatalf("main checkout review: src/a.txt %d calls, src/b.txt %d calls; want 1 and 1", a, b)
	}
	if entries := f.cacheEntries(t); len(entries) != 2 {
		t.Fatalf("per-file entries under the git common dir after 2 approved files: %d %v; want 2", len(entries), entries)
	}
	// A linked worktree on the same parent stages only src/a.txt with the
	// approved bytes: another index tree, so only the per-file cache can hit.
	wt := filepath.Join(f.dir, "wt")
	f.mustGit(t, f.repo, "worktree", "add", "-qb", "feature-x", wt, "HEAD")
	before := f.mustGit(t, wt, "rev-parse", "HEAD")
	b460Write(t, filepath.Join(wt, "src/a.txt"), b1234Staged)
	f.mustGit(t, wt, "add", "src/a.txt")
	// The hook's staged review ran in the worktree and passed from the cache.
	if code, text := f.git(t, wt, "commit", "-qm", "same bytes in a worktree"); code != 0 || !strings.Contains(text, "staged review approved (cache; no model calls)") {
		t.Fatalf("worktree commit through the hook = %d, want 0 and a cache pass\n%s", code, text)
	}
	if after := f.mustGit(t, wt, "rev-parse", "HEAD"); after == before {
		t.Fatalf("worktree commit did not move HEAD (%s)", after)
	}
	if a, b := f.reviewed(t, "src/a.txt"), f.reviewed(t, "src/b.txt"); a != 1 || b != 1 {
		t.Fatalf("worktree commit called the reviewer: src/a.txt %d calls, src/b.txt %d calls; want 1 and 1 (0 new)", a, b)
	}
	if entries := f.cacheEntries(t); len(entries) != 2 {
		t.Fatalf("per-file entries under the git common dir after the worktree hit: %d %v; want 2", len(entries), entries)
	}
	if local := b1234JSONFiles(t, filepath.Join(wt, ".code-forge", "review-cache")); len(local) != 0 {
		t.Fatalf("worktree kept its own cache entries: %v", local)
	}
}

func TestB1234FileCacheKeyFieldsMiss(t *testing.T) {
	// primed: src/a.txt staged and approved once.
	primed := func(t *testing.T, setup func(f b1234Fix)) b1234Fix {
		f := b1234Setup(t)
		if setup != nil {
			setup(f)
		}
		f.stage(t, "src/a.txt", b1234Staged)
		f.pass(t)
		if n := f.reviewed(t, "src/a.txt"); n != 1 {
			t.Fatalf("first review of src/a.txt: %d calls, want 1", n)
		}
		return f
	}
	once := func(t *testing.T, f b1234Fix, path string, want int) {
		t.Helper()
		if n := f.reviewed(t, path); n != want {
			t.Fatalf("%s: %d reviewer calls, want %d", path, n, want)
		}
	}

	t.Run("unrelated parent change hits", func(t *testing.T) {
		f := primed(t, nil)
		f.commitOnly(t, "src/c.txt", "unrelated\n")
		if text := f.pass(t); !strings.Contains(text, `"source":"cache"`) {
			t.Fatalf("same file key on another parent commit: %s", text)
		}
		once(t, f, "src/a.txt", 1)
	})
	t.Run("one changed byte", func(t *testing.T) {
		f := primed(t, nil)
		f.stage(t, "src/a.txt", "hello\nWORLD\nthreE\n")
		f.pass(t)
		once(t, f, "src/a.txt", 2)
	})
	t.Run("another path", func(t *testing.T) {
		f := primed(t, func(f b1234Fix) { f.commitOnly(t, "src/a2.txt", "hello\nworld\nthree\n") })
		f.stage(t, "src/a2.txt", b1234Staged)
		f.pass(t)
		once(t, f, "src/a2.txt", 1)
		once(t, f, "src/a.txt", 1)
	})
	t.Run("another hunk", func(t *testing.T) {
		f := primed(t, nil)
		f.commitOnly(t, "src/a.txt", "HELLO\nworld\nthree\n")
		f.stage(t, "src/a.txt", b1234Staged)
		f.pass(t)
		once(t, f, "src/a.txt", 2)
	})
	t.Run("lens", func(t *testing.T) {
		f := primed(t, nil)
		// The lens texts are built into the binary, so this case runs the
		// staged review in this process with one lens text changed; the
		// review itself still runs in the built binary.
		f.commitOnly(t, "src/c.txt", "unrelated\n")
		if code, text := b1234InProcess(t, f, ""); code != 0 || !strings.Contains(text, `"source":"cache"`) {
			t.Fatalf("in-process review with the same lenses = %d %s", code, text)
		}
		once(t, f, "src/a.txt", 1)
		lenses := t.TempDir()
		for _, name := range review.Lenses {
			text, err := review.LoadLens(name)
			if err != nil {
				t.Fatal(err)
			}
			if name == "quick" {
				text += "\n- One more rule.\n"
			}
			b460Write(t, filepath.Join(lenses, name+".md"), text)
		}
		if code, text := b1234InProcess(t, f, lenses); code != 0 || strings.Contains(text, `"source":"cache"`) {
			t.Fatalf("in-process review with a changed lens = %d %s", code, text)
		}
		once(t, f, "src/a.txt", 2)
	})
	t.Run("reviewer config in HEAD", func(t *testing.T) {
		f := primed(t, nil)
		cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
		if err != nil {
			t.Fatal(err)
		}
		f.commitOnly(t, ".code-forge.yml", strings.Replace(string(cfg), "min_tokens_out: 40", "min_tokens_out: 41", 1))
		f.pass(t)
		once(t, f, "src/a.txt", 2)
	})
	t.Run("rules file", func(t *testing.T) {
		f := primed(t, func(f b1234Fix) {
			cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
			if err != nil {
				t.Fatal(err)
			}
			f.commitOnly(t, "RULES.md", "Rule one.\n")
			f.commitOnly(t, ".code-forge.yml", string(cfg)+"context:\n  rules:\n    - RULES.md\n")
		})
		// Same bytes under the same HEAD rules on another parent: a hit.
		f.commitOnly(t, "src/c.txt", "unrelated\n")
		if text := f.pass(t); !strings.Contains(text, `"source":"cache"`) {
			t.Fatalf("same bytes and HEAD rules must hit: %s", text)
		}
		once(t, f, "src/a.txt", 1)
		f.commitOnly(t, "RULES.md", "Rule one.\nRule two.\n")
		f.pass(t)
		once(t, f, "src/a.txt", 2)
	})
	t.Run("intent and acceptance", func(t *testing.T) {
		f := primed(t, nil)
		f.pass(t, "--intent", "another intent")
		once(t, f, "src/a.txt", 2)
		acc := filepath.Join(f.dir, "acc.yml")
		b460Write(t, acc, "- clause: \"src/a.txt says WORLD\"\n  tests: [TestA]\n")
		f.pass(t, "--acceptance", acc)
		once(t, f, "src/a.txt", 3)
	})
}

// b1234InProcess runs review --staged in this process (lensDir "" keeps the
// built-in lenses); the child review is the built binary.
func b1234InProcess(t *testing.T, f b1234Fix, lensDir string) (int, string) {
	t.Helper()
	for _, kv := range f.env {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(f.repo); err != nil {
		t.Fatal(err)
	}
	oldSelf, oldLens, oldOut, oldErr := rvfSelf, review.LensDir, safeStdout, safeStderr
	var out, errOut bytes.Buffer
	rvfSelf = func() (string, error) { return f.binary, nil }
	if lensDir != "" {
		review.LensDir = func() (string, error) { return lensDir, nil }
	}
	safeStdout, safeStderr = &out, &errOut
	defer func() {
		rvfSelf, review.LensDir, safeStdout, safeStderr = oldSelf, oldLens, oldOut, oldErr
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
	}()
	code := runReviewStaged(cliParsed{values: map[string]string{"max": "60"}, multi: map[string][]string{}, booleans: map[string]bool{"json": true}})
	f.forgetLedger(t)
	return code, out.String() + errOut.String()
}

func TestB1234FileCachePassesOnly(t *testing.T) {
	f := b1234Setup(t)
	b460Write(t, filepath.Join(f.bin, "mode"), "findings\n")
	f.stage(t, "src/a.txt", b1234Staged)
	if code, text := f.staged(t, f.repo); code == 0 {
		t.Fatalf("a review with a finding passed: %s", text)
	}
	if n := f.reviewed(t, "src/a.txt"); n != 1 {
		t.Fatalf("review with a finding: %d calls, want 1", n)
	}
	if entries := f.cacheEntries(t); len(entries) != 0 {
		t.Fatalf("a review with a finding stored %d per-file entries: %v", len(entries), entries)
	}
	b460Write(t, filepath.Join(f.bin, "mode"), "approve\n")
	f.pass(t)
	if n := f.reviewed(t, "src/a.txt"); n != 2 {
		t.Fatalf("same bytes after a refused review: %d calls, want 2", n)
	}
	entries := f.cacheEntries(t)
	if len(entries) != 1 {
		t.Fatalf("approved review stored %d per-file entries, want 1: %v", len(entries), entries)
	}
	// Tamper with the stored approval: the next try (another parent, so the
	// whole-commit cache misses) must review the file again.
	data, err := os.ReadFile(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	var entry map[string]any
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatal(err)
	}
	from, ok := entry["from"].(map[string]any)
	if !ok {
		t.Fatalf("entry has no source row: %s", data)
	}
	from["base"] = strings.Repeat("0", 40)
	data, err = json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, entries[0], string(data))
	f.commitOnly(t, "src/c.txt", "unrelated\n")
	if text := f.pass(t); strings.Contains(text, `"source":"cache"`) {
		t.Fatalf("a tampered entry was a hit: %s", text)
	}
	if n := f.reviewed(t, "src/a.txt"); n != 3 {
		t.Fatalf("tampered entry: %d calls, want 3", n)
	}
	// The fresh approval replaced the tampered entry and hits again.
	f.commitOnly(t, "src/d.txt", "unrelated\n")
	if text := f.pass(t); !strings.Contains(text, `"source":"cache"`) {
		t.Fatalf("a fresh approval did not hit: %s", text)
	}
	if n := f.reviewed(t, "src/a.txt"); n != 3 {
		t.Fatalf("fresh approval: %d calls, want 3", n)
	}
}

func TestB1234FileCacheOffSwitch(t *testing.T) {
	f := b1234Setup(t)
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	f.commitOnly(t, ".code-forge.yml", strings.Replace(string(cfg), "min_tokens_out: 40", "min_tokens_out: 40\n  cache: false", 1))
	f.stage(t, "src/a.txt", b1234Staged)
	f.pass(t)
	f.pass(t)
	if n := f.reviewed(t, "src/a.txt"); n != 2 {
		t.Fatalf("review.cache: false, same repeat: %d calls, want 2", n)
	}
	if entries := f.cacheEntries(t); len(entries) != 0 {
		t.Fatalf("review.cache: false wrote %d per-file entries: %v", len(entries), entries)
	}
	// Boundary: the cache back on (HEAD's config) stores and hits.
	f.commitOnly(t, ".code-forge.yml", string(cfg))
	f.pass(t)
	if entries := f.cacheEntries(t); len(entries) != 1 {
		t.Fatalf("cache on: %d per-file entries, want 1: %v", len(entries), entries)
	}
	f.commitOnly(t, "src/c.txt", "unrelated\n")
	if text := f.pass(t); !strings.Contains(text, `"source":"cache"`) {
		t.Fatalf("cache on, another parent: %s", text)
	}
	if n := f.reviewed(t, "src/a.txt"); n != 3 {
		t.Fatalf("cache on: %d calls, want 3", n)
	}
}
