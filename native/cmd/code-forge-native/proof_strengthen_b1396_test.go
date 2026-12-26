package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// b1396Value builds the message from two constants of two other files, so a
// --target list can show which file wins between equal ranks.
const b1396Value = "package value\n\nimport \"errors\"\n\nfunc Check(n int) error {\n\tif n < 0 {\n\t\treturn errors.New(head + tail)\n\t}\n\treturn nil\n}\n"

const b1396Head = "package value\n\nconst head = \"value must \"\n"

const b1396Tail = "package value\n\nconst tail = \"stay negative\"\n"

// b1396App only passes the imported package's error on. Its one mutant (the
// integer) breaks old and new test alike.
const b1396App = "package app\n\nimport value \"example.invalid/proof/lib\"\n\nfunc Run(n int) error { return value.Check(n + 0) }\n"

const b1396OldTest = "package app\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {\n\tif Run(-1) == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n}\n"

const b1396NewTest = "package app\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {\n\terr := Run(-1)\n\tif err == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n\tif err.Error() != \"value must stay negative\" {\n\t\tt.Fatalf(\"message: %v\", err)\n\t}\n}\n"

// b1396SameTest has the old checks only.
const b1396SameTest = "package app\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {\n\tgot := Run(-1)\n\tif got == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n}\n"

const b1396Test = "app/app_test.go"

// b1396Repo is a two-package module; extra adds files to the base commit.
func b1396Repo(t *testing.T, tipTest string, extra func(t *testing.T, repo string)) (home, repo string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	return b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0o644) }
		w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
		w("lib/value.go", b1396Value)
		w("lib/head.go", b1396Head)
		w("lib/tail.go", b1396Tail)
		w("app/app.go", b1396App)
		w(b1396Test, b1396OldTest)
		if extra != nil {
			extra(t, repo)
		}
		b827Commit(t, repo, "base")
		w(b1396Test, tipTest)
	})
}

func b1396Run(t *testing.T, home, repo string, extra ...string) (int, string, string) {
	t.Helper()
	return b827Call(t, home, repo, b827Args(b1396Test, append([]string{"--mechanism", "strengthen"}, extra...)...)...)
}

// b1396Restored: every file is back byte for byte and no journal is left, in
// the export and in the worktree.
func b1396Restored(t *testing.T, repo, tipTest string) {
	t.Helper()
	for _, dir := range []string{repo, filepath.Join(repo, ".code-forge", "export", "B1")} {
		for rel, body := range map[string]string{"lib/value.go": b1396Value, "lib/head.go": b1396Head, "lib/tail.go": b1396Tail, "app/app.go": b1396App, b1396Test: tipTest} {
			data, err := os.ReadFile(filepath.Join(dir, rel))
			if err != nil || string(data) != body {
				t.Fatalf("%s/%s not restored: %v %q", dir, rel, err, data)
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, proofJournalRel)); !os.IsNotExist(err) {
			t.Fatalf("journal left in %s: %v", dir, err)
		}
	}
}

func TestB1396TargetFindsWitnessInImportedPackage(t *testing.T) {
	t.Run("without-target", func(t *testing.T) {
		home, repo := b1396Repo(t, b1396NewTest, nil)
		code, stdout, stderr := b1396Run(t, home, repo)
		got := b1386Verdict(stdout)
		if code != 1 || got.Proven || got.Red != "NOT_RED" || got.Mutant != nil || got.Tried != 1 {
			t.Fatalf("without --target: exit=%d %s %s", code, stdout, stderr)
		}
	})
	t.Run("one-target", func(t *testing.T) {
		home, repo := b1396Repo(t, b1396NewTest, nil)
		code, stdout, stderr := b1396Run(t, home, repo, "--target", "lib/head.go")
		got := b1386Verdict(stdout)
		if code != 0 || !got.Proven || got.Red != "RED" || got.RedKind != "assertion" || got.Green != "GREEN" {
			t.Fatalf("with --target: exit=%d %s %s", code, stdout, stderr)
		}
		if got.Mutant == nil || got.Mutant.File != "lib/head.go" || got.Mutant.Line != 3 || got.Mutant.Before != `"value must "` || got.Mutant.After != `""` || got.Tried != 1 || got.Invalid != 0 {
			t.Fatalf("mutant: %+v %s", got.Mutant, stdout)
		}
		rows := b827Rows(t, home, repo)
		if len(rows) != 1 {
			t.Fatalf("rows: %v", rows)
		}
		if row := b1386Decode(t, rows[0]); !row.Proven || row.Mutant == nil || row.Mutant.File != "lib/head.go" || len(row.Covers) != 1 || row.Covers[0] != b1396Test {
			t.Fatalf("signed row: %s", rows[0])
		}
		b1396Restored(t, repo, b1396NewTest)
	})
	for _, c := range []struct{ name, targets, first string }{
		{"duplicate-tail-first", "lib/tail.go, lib/head.go ,lib/tail.go", "lib/tail.go"},
		{"duplicate-head-first", "lib/head.go,lib/tail.go,./lib/head.go", "lib/head.go"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo := b1396Repo(t, b1396NewTest, nil)
			code, stdout, stderr := b1396Run(t, home, repo, "--target", c.targets)
			got := b1386Verdict(stdout)
			if code != 0 || got.Mutant == nil || got.Mutant.File != c.first || got.Tried != 1 {
				t.Fatalf("order: exit=%d %s %s", code, stdout, stderr)
			}
			b1396Restored(t, repo, b1396NewTest)
		})
	}
	// One mutant per constant file: a file named twice counts once, and the
	// test package's own mutant is not tried.
	t.Run("duplicate-counts-once", func(t *testing.T) {
		home, repo := b1396Repo(t, b1396SameTest, nil)
		code, stdout, stderr := b1396Run(t, home, repo, "--target", "lib/head.go,lib/tail.go,lib/head.go")
		got := b1386Verdict(stdout)
		if code != 1 || got.Red != "NOT_RED" || got.Tried != 2 {
			t.Fatalf("duplicates: exit=%d %s %s", code, stdout, stderr)
		}
		b1396Restored(t, repo, b1396SameTest)
	})
}

// b1396Snapshot is every file and link of the worktree outside .git.
func b1396Snapshot(t *testing.T, repo string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(repo, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			to, err := os.Readlink(path)
			out[path] = "link " + to
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestB1396TargetRefusals(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.go")
	b462Write(t, outside, []byte(b1396Head), 0o644)
	extra := func(t *testing.T, repo string) {
		w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0o644) }
		w("lib/notes.txt", "notes\n")
		w("lib/gen.go", "// Code generated by hand. DO NOT EDIT.\n\npackage value\n")
		w("bad/broken.go", "package bad\n\nfunc {\n")
		w("other/go.mod", "module example.invalid/other\n\ngo 1.22\n")
		w("other/x.go", "package other\n")
		w("vendor/dep/dep.go", "package dep\n")
		w("lib/dir.go/inner.txt", "inner\n")
		for link, to := range map[string]string{"lib/link.go": "head.go", "lib/out.go": outside, "linkdir": "lib"} {
			if err := os.Symlink(to, filepath.Join(repo, link)); err != nil {
				t.Fatal(err)
			}
		}
	}
	const strengthen = "strengthen"
	for _, c := range []struct{ name, mechanism, target, want string }{
		{"no-mechanism", "", "lib/head.go", "--target needs --mechanism strengthen"},
		{"revert", "revert", "lib/head.go", "--target needs --mechanism strengthen"},
		{"empty", strengthen, "", "--target needs at least one file"},
		{"empty-item", strengthen, "lib/head.go,,lib/tail.go", "--target has an empty entry"},
		{"trailing-comma", strengthen, "lib/head.go, ", "--target has an empty entry"},
		{"missing", strengthen, "lib/head.go,lib/nope.go", "--target lib/nope.go is missing"},
		{"wrong-case", strengthen, "lib/Head.go", "--target lib/Head.go is missing"},
		{"dot-dot", strengthen, "../outside.go", "--target ../outside.go must be a repo-relative path inside the worktree"},
		{"dot-dot-middle", strengthen, "lib/../../outside.go", "--target lib/../../outside.go must be a repo-relative path inside the worktree"},
		{"absolute", strengthen, outside, "must be a repo-relative path inside the worktree"},
		{"symlink-outside", strengthen, "lib/out.go", "--target lib/out.go is a symlink or goes through one"},
		{"symlinked-file", strengthen, "lib/link.go", "--target lib/link.go is a symlink or goes through one"},
		{"symlinked-folder", strengthen, "linkdir/head.go", "--target linkdir/head.go is a symlink or goes through one"},
		{"test-file", strengthen, b1396Test, "--target app/app_test.go is a _test.go file"},
		{"not-go", strengthen, "lib/notes.txt", "--target lib/notes.txt is not a .go file"},
		{"trailing-slash", strengthen, "lib/head.go/", "--target lib/head.go/ is not a .go file"},
		{"folder", strengthen, "lib/dir.go", "--target lib/dir.go is not a regular file"},
		{"generated", strengthen, "lib/gen.go", "--target lib/gen.go is a generated file"},
		{"other-module", strengthen, "other/x.go", "--target other/x.go is in another Go module"},
		{"vendor", strengthen, "vendor/dep/dep.go", "--target vendor/dep/dep.go is under vendor/"},
		{"code-forge", strengthen, ".code-forge/x.go", "--target .code-forge/x.go cannot be under .code-forge/"},
		{"parse", strengthen, "bad/broken.go", "--target bad/broken.go cannot be parsed as Go"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo := b1396Repo(t, b1396NewTest, extra)
			b462Write(t, filepath.Join(repo, ".code-forge", "x.go"), []byte("package x\n"), 0o644)
			before := b1396Snapshot(t, repo)
			args := []string{"--target", c.target}
			if c.mechanism != "" {
				args = append(args, "--mechanism", c.mechanism)
			}
			code, stdout, stderr := b827Call(t, home, repo, b827Args(b1396Test, args...)...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, c.want) {
				t.Fatalf("refusal: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if after := b1396Snapshot(t, repo); !reflect.DeepEqual(before, after) {
				t.Fatalf("a refusal changed the worktree: %v\n%v", before, after)
			}
			if rows := b827Rows(t, home, repo); len(rows) != 0 {
				t.Fatalf("a refusal wrote rows: %v", rows)
			}
			if _, err := os.Lstat(filepath.Join(repo, ".code-forge", "export")); !os.IsNotExist(err) {
				t.Fatalf("a refusal made an export: %v", err)
			}
		})
	}
}

func TestB1396NoTargetUnchangedAndHint(t *testing.T) {
	const hint = "For behaviour in another package, name its files with --target <file.go>."
	for _, c := range []struct {
		name  string
		extra []string
		tried float64
		hint  bool
	}{
		{"end", nil, 1, true},
		{"cap", []string{"--max-mutants", "1"}, 1, true},
		{"end-with-target", []string{"--target", "lib/value.go"}, 2, false},
		{"cap-with-target", []string{"--target", "lib/value.go", "--max-mutants", "1"}, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tip := b1396SameTest
			home, repo := b1396Repo(t, tip, func(t *testing.T, repo string) {
				if c.name == "cap" {
					// A second product mutant in the test's folder, so the cap is reached.
					b462Write(t, filepath.Join(repo, "app", "more.go"), []byte("package app\n\nconst more = 1\n"), 0o644)
				}
			})
			code, stdout, stderr := b1396Run(t, home, repo, c.extra...)
			got := b1386Verdict(stdout)
			if code != 1 || got.Red != "NOT_RED" || got.Tried != c.tried {
				t.Fatalf("NOT_RED: exit=%d %s %s", code, stdout, stderr)
			}
			if strings.Contains(stderr, hint) != c.hint {
				t.Fatalf("hint wanted=%v: %q", c.hint, stderr)
			}
			if capped := strings.Contains(stderr, "stopped at the cap"); capped != strings.HasPrefix(c.name, "cap") {
				t.Fatalf("capped=%v: %q", capped, stderr)
			}
		})
	}
	// The mutants without --target and their order are as before: the whole
	// literal first and rejected, then its word-drop form.
	t.Run("same-mutants", b1386WordDrop)
}
