package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// b1254Fixture: an export-mode block B1 (no worktree) owning file, based on a
// commit holding baseText; a sibling then lands headText on HEAD; the
// checkout then holds checkout. otherOwns, when set, is a second open block
// B2 of the same run owning those files. The grant allows
// rebase:accept-landed.
func b1254Fixture(t *testing.T, file, baseText, headText, checkout string, otherOwns ...string) (f *b612Fixture, base, head string) {
	t.Helper()
	f = newB612Fixture(t, true)
	git := func(args ...string) string {
		out, err := testexec.Command(t, "git", append([]string{"-C", f.workspace, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	path := filepath.Join(f.workspace, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b1251Write(t, f.workspace, ".gitignore", ".code-forge/\n")
	b1251Write(t, filepath.Dir(path), filepath.Base(path), baseText)
	git("add", ".")
	git("commit", "-q", "-m", "base")
	base = git("rev-parse", "HEAD")
	b1251Write(t, filepath.Dir(path), filepath.Base(path), headText)
	git("add", ".")
	git("commit", "-q", "-m", "B2 lands")
	head = git("rev-parse", "HEAD")
	b1251Write(t, filepath.Dir(path), filepath.Base(path), checkout)
	b1251Patch(t, f.hvFixture, func(record map[string]any) {
		blocks := record["blocks"].(map[string]any)
		b1 := blocks["B1"].(map[string]any)
		b1["owned_files"] = []any{file}
		b1["base_sha"] = base
		b1["base_branch"] = "main"
		if len(otherOwns) > 0 {
			owns := []any{}
			for _, o := range otherOwns {
				owns = append(owns, o)
			}
			blocks["B2"] = map[string]any{"status": "open", "owned_files": owns, "owned_kinds": map[string]any{}, "attempt": 1, "acceptance": []any{map[string]any{"clause": "c2", "tests": []any{"t2"}}}}
		}
	})
	b1251Grant(t, f.hvFixture, "rebase:accept-landed")
	return f, base, head
}

// b1254MergeConflicts is whether git merge-file reports a conflict for the
// checkout against base and head (the case B1251's strict check refuses).
func b1254MergeConflicts(t *testing.T, f *b612Fixture, base, head, file string) bool {
	t.Helper()
	dir := t.TempDir()
	show := func(rev, name string) string {
		out, err := testexec.Command(t, "git", "-C", f.workspace, "show", rev+":"+file).Output()
		if err != nil {
			t.Fatalf("git show %s: %v", rev, err)
		}
		return b1251Write(t, dir, name, string(out))
	}
	data, err := os.ReadFile(filepath.Join(f.workspace, filepath.FromSlash(file)))
	if err != nil {
		t.Fatal(err)
	}
	current := b1251Write(t, dir, "current", string(data))
	err = testexec.Command(t, "git", "merge-file", "-p", current, show(base, "base"), show(head, "head")).Run()
	return err != nil
}

const (
	b1254ChangelogBase = "# Changelog\n\n## Unreleased\n\n### Added\n\n- old entry (B1).\n\n## 1.0.0\n"
	b1254ChangelogHead = "# Changelog\n\n## Unreleased\n\n### Added\n\n- old entry (B1).\n- landed entry (B2).\n\n## 1.0.0\n"
)

// B1254 clause 1: a shared file (CHANGELOG.md, or a Markdown file another
// block of the run owns) whose checkout holds every landed line next to the
// block's own adjacent insert passes although git merge-file conflicts; the
// base moves to HEAD with the signed block.rebase row.
func TestB1254SharedFileAdjacentInsertsPass(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	for _, c := range []struct {
		name, file string
		other      []string
	}{
		{"CHANGELOG.md", "CHANGELOG.md", nil},
		{"Markdown file another block owns", "docs/hook.md", []string{"docs/hook.md"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			checkout := "# Changelog\n\n## Unreleased\n\n### Added\n\n- old entry (B1).\n- landed entry (B2).\n- my entry (B1).\n\n## 1.0.0\n"
			// The checkout holds the landed line and its own adjacent line.
			f, base, head := b1254Fixture(t, c.file, b1254ChangelogBase, b1254ChangelogHead, checkout, c.other...)
			if !b1254MergeConflicts(t, f, base, head, c.file) {
				t.Fatal("fixture: git merge-file does not conflict, so the case proves nothing")
			}
			r := f.run("TestB1254SharedFileAdjacentInsertsPass", "agree", b1251Landed)
			if r.code != 0 || f.calls() != 1 || b1251Base(f.hvFixture) != head {
				t.Fatalf("exit %d out %q err %q calls %d", r.code, r.stdout, r.stderr, f.calls())
			}
			rows := b1251Events(f.hvFixture, "block.rebase")
			if len(rows) != 1 {
				t.Fatalf("block.rebase rows: %d %#v", len(rows), rows)
			}
			row := rows[0]
			files, _ := row["accepted_landed"].([]any)
			if row["export"] != true || len(files) != 1 || files[0] != c.file || row["old_base"] != base || row["new_base"] != head || row["by"] != "autopilot" {
				t.Fatalf("row %#v", row)
			}
			f.verified(row)
			if data, _ := os.ReadFile(filepath.Join(f.workspace, filepath.FromSlash(c.file))); string(data) != checkout {
				t.Fatalf("the checkout changed: %q", data)
			}
		})
	}
}

// b1254Refused checks a refusal: exit 1, owned-conflict naming file, no
// judge, no block.rebase row, base unchanged.
func b1254Refused(t *testing.T, f *b612Fixture, r hvResult, file, base string) {
	t.Helper()
	if r.code != 1 || !strings.Contains(r.stderr, "owned-conflict") || !strings.Contains(r.stderr, file) || f.calls() != 0 ||
		b1251Base(f.hvFixture) != base || len(b1251Events(f.hvFixture, "block.rebase")) != 0 {
		t.Fatalf("exit %d err %q calls %d base %v rows %d", r.code, r.stderr, f.calls(), b1251Base(f.hvFixture), len(b1251Events(f.hvFixture, "block.rebase")))
	}
}

// B1254 clause 2: a shared file whose checkout lacks one line HEAD added is
// refused with owned-conflict naming the file; the base stays.
func TestB1254SharedFileMissingLandedLineRefused(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	head := "# Changelog\n\n## Unreleased\n\n### Added\n\n- old entry (B1).\n- landed entry (B2).\n- landed entry (B3).\n\n## 1.0.0\n"
	// The checkout holds B2's landed line and its own, but not B3's.
	checkout := "# Changelog\n\n## Unreleased\n\n### Added\n\n- old entry (B1).\n- landed entry (B2).\n- my entry (B1).\n\n## 1.0.0\n"
	f, base, _ := b1254Fixture(t, "CHANGELOG.md", b1254ChangelogBase, head, checkout)
	r := f.run("TestB1254SharedFileMissingLandedLineRefused", "agree", b1251Landed)
	b1254Refused(t, f, r, "CHANGELOG.md", base)
}

// B1254 clause 3: a shared file whose checkout still holds a line HEAD
// removed is refused with owned-conflict naming the file; the base stays.
func TestB1254SharedFileLandedRemovalStillPresentRefused(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	// HEAD removed "- old entry (B1)." and added B2's line; the checkout has
	// B2's line and its own, but still the removed one.
	head := "# Changelog\n\n## Unreleased\n\n### Added\n\n- landed entry (B2).\n\n## 1.0.0\n"
	checkout := "# Changelog\n\n## Unreleased\n\n### Added\n\n- old entry (B1).\n- landed entry (B2).\n- my entry (B1).\n\n## 1.0.0\n"
	f, base, _ := b1254Fixture(t, "docs/hook.md", b1254ChangelogBase, head, checkout, "docs/hook.md")
	r := f.run("TestB1254SharedFileLandedRemovalStillPresentRefused", "agree", b1251Landed)
	b1254Refused(t, f, r, "docs/hook.md", base)
}

// B1254 clause 4: an owned code file (and a Markdown file no other block
// owns) with the same adjacent-insert pattern keeps the strict merge-file
// check and is refused with owned-conflict.
func TestB1254CodeFileKeepsStrictMergeCheck(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	baseText := "package a\n\nvar list = []string{\n\t\"old\",\n}\n"
	headText := "package a\n\nvar list = []string{\n\t\"old\",\n\t\"landed\",\n}\n"
	checkout := "package a\n\nvar list = []string{\n\t\"old\",\n\t\"landed\",\n\t\"mine\",\n}\n"
	for _, c := range []struct {
		name, file string
		other      []string
	}{
		{"Go file another block also owns", "src/list.go", []string{"src/list.go"}},
		{"Markdown file no other block owns", "docs/own.md", []string{"docs/other.md"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, base, head := b1254Fixture(t, c.file, baseText, headText, checkout, c.other...)
			if !b1254MergeConflicts(t, f, base, head, c.file) {
				t.Fatal("fixture: git merge-file does not conflict, so the case proves nothing")
			}
			r := f.run("TestB1254CodeFileKeepsStrictMergeCheck", "agree", b1251Landed)
			b1254Refused(t, f, r, c.file, base)
		})
	}
}
