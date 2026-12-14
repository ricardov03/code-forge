package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

var b1324SourceCWD, b1324SourceCWDErr = os.Getwd()

// b1324ReleaseVersion keeps first-run maintenance in a private fixture. The
// source identity is inherited by test-binary children before their cwd changes.
func b1324ReleaseVersion(t *testing.T, dir, release string) {
	t.Helper()
	if b1324SourceCWDErr != nil {
		t.Fatal(b1324SourceCWDErr)
	}
	source := os.Getenv("B1324_SOURCE_CWD")
	if source == "" {
		source = b1324SourceCWD
	}
	t.Setenv("B1324_SOURCE_CWD", source)
	canonical := func(path string) string {
		t.Helper()
		path, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		path, err = filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	common := func(path string) string {
		t.Helper()
		gitDir := b460Git(t, path, "rev-parse", "--git-common-dir")
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(path, gitDir)
		}
		return canonical(gitDir)
	}
	dir = canonical(dir)
	sourceCommon := common(source)
	for _, root := range []string{canonical(b460Git(t, source, "rev-parse", "--show-toplevel")), filepath.Dir(sourceCommon)} {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("release-version fixture refuses source checkout: %s", dir)
		}
	}
	for ancestor := dir; ; ancestor = filepath.Dir(ancestor) {
		if _, err := os.Stat(filepath.Join(ancestor, ".git")); err == nil {
			if common(dir) == sourceCommon {
				t.Fatalf("release-version fixture refuses source checkout: %s", dir)
			}
			break
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	b460Chdir(t, dir)
	old := version
	t.Cleanup(func() { version = old })
	version = release
}

func TestB1324VersionTestsLeaveCheckoutStamp(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	b460Git(t, root, "init", "-q")
	b460Write(t, filepath.Join(root, ".code-forge.yml"), b572Config)
	b460Git(t, root, "add", ".code-forge.yml")
	b460Git(t, root, "commit", "-qm", "B1324 fixture")
	stamp := filepath.Join(root, ".code-forge", "last-version.json")
	const before = "{\"version\":\"1.5.0\",\"at\":\"2026-12-14T00:00:00Z\"}\n"
	b460Write(t, stamp, before)
	wt := filepath.Join(t.TempDir(), "B1324-worktree")
	b460Git(t, root, "worktree", "add", "--detach", wt)
	wt, err = filepath.EvalSymlinks(wt)
	if err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{root, wt} {
		t.Run(filepath.Base(cwd), func(t *testing.T) {
			b460Write(t, stamp, before)
			b460Chdir(t, cwd)
			oldVersion := version
			// Exercise the existing test's complete fixture path, including its
			// empty-stderr, Go-version and no-Node assertions.
			t.Run("context-pack", TestB690dContextPackNamesGoVersion)
			t.Run("first-run", func(t *testing.T) {
				fixture, _ := b1309Fixture(t)
				b1309Stamp(t, fixture, "1.5.0", "")
				if stderr := b1309Probe(t); stderr != "" {
					t.Fatalf("isolated first-run stderr=%q", stderr)
				}
			})
			if got := b1309Read(t, stamp); got != before {
				t.Errorf("source checkout stamp changed: got %q, want %q", got, before)
			}
			if got, err := os.Getwd(); err != nil || got != cwd {
				t.Errorf("fixture cwd not restored: got %q err=%v, want %q", got, err, cwd)
			}
			if version != oldVersion {
				t.Errorf("fixture version not restored: got %q, want %q", version, oldVersion)
			}
		})
	}
}

func TestB1324VersionHelperRefusesSourceCheckout(t *testing.T) {
	if dir := os.Getenv("B1324_REFUSE_DIR"); dir != "" {
		b1324ReleaseVersion(t, dir, "1.2.3")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Include the primary checkout, this linked worktree's package directory,
	// and a symlink to it. No verb may execute in these children.
	common := b460Git(t, b1324SourceCWD, "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(common) {
		common = filepath.Join(b1324SourceCWD, common)
	}
	link := filepath.Join(t.TempDir(), "B1324-source-link")
	if err := os.Symlink(b1324SourceCWD, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Dir(common), b1324SourceCWD, link} {
		cmd := testexec.Slow(t, exe, "-test.run=^TestB1324VersionHelperRefusesSourceCheckout$")
		cmd.Dir = b1324SourceCWD
		cmd.Env = append(os.Environ(), "B1324_REFUSE_DIR="+dir)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "release-version fixture refuses source checkout:") {
			t.Fatalf("helper did not fail for source directory %q: err=%v output=%s", dir, err, out)
		}
	}
}
