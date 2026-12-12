package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1310Hook(t *testing.T, path, script string) {
	t.Helper()
	b1309Write(t, path, script)
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
}

func b1310Binary(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestB1310RepinKeepsMode(t *testing.T) {
	for _, max := range []string{"600", ""} {
		t.Run("max="+max, func(t *testing.T) {
			root, _ := b1309Fixture(t)
			// Resolve custom hooksPath from the main checkout, too.
			b1309Git(t, root, "config", "core.hooksPath", "custom-hooks")
			dir := filepath.Join(root, "custom-hooks")
			commit, push := filepath.Join(dir, "pre-commit"), filepath.Join(dir, "pre-push")
			old := "/b1310 old/bin/code'forge"
			b1310Hook(t, commit, hookScript(old, max))
			b1310Hook(t, push, hookPushScript(old, "900"))
			b1309Stamp(t, root, "1.4.0", "")
			stderr := b1309Probe(t)
			binary := b1310Binary(t)
			if got := b1309Read(t, commit); got != hookScript(binary, max) {
				t.Fatalf("pre-commit kept old pin or lost mode max=%q: %s", max, got)
			}
			if got := b1309Read(t, push); got != hookPushScript(binary, "900") {
				t.Fatalf("pre-push kept old pin or lost max: %s", got)
			}
			for _, name := range []string{"pre-commit", "pre-push"} {
				if strings.Count(stderr, "re-pinned "+name+" hook to "+binary) != 1 {
					t.Fatalf("expected one repin line per hook: %q", stderr)
				}
			}
			if strings.Index(stderr, "re-pinned pre-push") > strings.Index(stderr, ".code-forge.yml: config ok") {
				t.Fatalf("config check ran before hook maintenance: %q", stderr)
			}
			// Even on a later update an already-current hook stays byte-identical,
			// including local comments, and is not rewritten (mtime retained).
			before := hookScript(binary, max) + "# local comment\n"
			b1310Hook(t, commit, before)
			past := time.Unix(1234567890, 0)
			if err := os.Chtimes(commit, past, past); err != nil {
				t.Fatal(err)
			}
			b1309Stamp(t, root, "1.4.0", "")
			if out := b1309Probe(t); strings.Contains(out, "re-pinned") {
				t.Fatalf("already-current hook re-pinned: %q", out)
			}
			info, err := os.Stat(commit)
			if err != nil || !info.ModTime().Equal(past) || b1309Read(t, commit) != before {
				t.Fatalf("already-current hook rewritten: info=%v err=%v", info, err)
			}
		})
	}
}

func TestB1310ForeignHookUntouched(t *testing.T) {
	for _, ownHooks := range []bool{false, true} {
		t.Run("worktree-hooks="+map[bool]string{false: "gitdir", true: "core.hooksPath"}[ownHooks], func(t *testing.T) {
			root, _ := b1309Fixture(t)
			b1309Git(t, root, "add", ".code-forge.yml")
			b1309Git(t, root, "-c", "user.name=B1310", "-c", "user.email=b1310@example.invalid", "commit", "-qm", "fixture")
			wt := filepath.Join(t.TempDir(), "b1310-worktree")
			b1309Git(t, root, "worktree", "add", "--detach", wt)
			b1309Git(t, root, "config", "extensions.worktreeConfig", "true")
			gitdir, err := hookGitPath(wt, "--git-dir")
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(gitdir, "hooks")
			if ownHooks {
				dir = filepath.Join(wt, "b1310-hooks")
				b1309Git(t, wt, "config", "--worktree", "core.hooksPath", dir)
			}
			local := filepath.Join(dir, "pre-commit")
			localScript := hookScript("/b1310-old", "600")
			b1310Hook(t, local, localScript)
			foreign := filepath.Join(root, ".git", "hooks", "pre-commit")
			foreignScript := "#!/bin/sh\n# foreign hook\nexit 0\n"
			b1310Hook(t, foreign, foreignScript)
			push := filepath.Join(root, ".git", "hooks", "pre-push")
			b1310Hook(t, push, hookPushScript("/b1310-old", "700"))
			b1309Stamp(t, root, "1.4.0", "")
			if err := os.Chdir(wt); err != nil {
				t.Fatal(err)
			}
			b1309Probe(t)
			if b1309Read(t, foreign) != foreignScript || b1309Read(t, local) != localScript {
				t.Fatal("foreign or worktree hook was changed")
			}
			if got := b1309Read(t, push); got != hookPushScript(b1310Binary(t), "700") {
				t.Fatalf("main checkout pre-push not re-pinned from linked worktree: %s", got)
			}
		})
	}
}

func TestB1310ConfigDryRunPrinted(t *testing.T) {
	root, _ := b1309Fixture(t)
	file := filepath.Join(root, ".code-forge.yml")
	b1309Write(t, file, b791Old)
	b1309Stamp(t, root, "1.4.0", "")
	stderr := b1309Probe(t)
	for _, want := range []string{"would fix gates-extra-invariants", "dry run: nothing was written", "scripts/inv.sh"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("first-run config dry-run missing %q: %q", want, stderr)
		}
	}
	if b1309Read(t, file) != b791Old {
		t.Fatal("first-run config check wrote config")
	}
	if out := b1309Probe(t); out != "" {
		t.Fatalf("same-version maintenance repeated: %q", out)
	}
	// A broken config is reported without failing the routed verb or writing it.
	b1309Write(t, file, "project: [broken\n")
	b1309Stamp(t, root, "1.4.0", "")
	if out := b1309Probe(t); !strings.Contains(out, "does not load") || b1309Read(t, file) != "project: [broken\n" {
		t.Fatalf("broken-config maintenance: %q", out)
	}
}

func TestB1310RepinnedHookRuns(t *testing.T) {
	repo := b458Repo(t)
	root, _ := b1309Fixture(t)
	pkg, _ := upgradePackageRoot()
	b1309Write(t, filepath.Join(root, ".code-forge.yml"), b791Fixed)
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	binary := filepath.Join(pkg, "native", "bin", runtime.GOOS+"-"+arch, "code-forge-native")
	b1309Write(t, filepath.Join(pkg, "package.json"), `{"name":"@codedology/code-forge"}`)
	cmd := testexec.Slow(t, "go", "build", "-ldflags", "-X main.version=1.5.0", "-o", binary, "./cmd/code-forge-native")
	cmd.Dir = filepath.Join(repo, "native")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build affected CLI: %v: %s", err, out)
	}
	binary, err := filepath.EvalSymlinks(binary)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "CHANGELOG.md")
	b1309Write(t, file, b1293Log)
	b1309Git(t, root, "add", ".code-forge.yml", "CHANGELOG.md")
	b1309Git(t, root, "-c", "user.name=B1310", "-c", "user.email=b1310@example.invalid", "commit", "-qm", "base")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	b1310Hook(t, hook, hookScript("/b1310-gone-binary", ""))
	b1309Stamp(t, root, "1.4.0", "")
	cmd = testexec.Command(t, binary, "config", "fix", "--dry-run")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("first command: %v: %s", err, out)
	}
	if got := b1309Read(t, hook); got != hookScript(binary, "") {
		t.Fatalf("real CLI did not re-pin changelog-only hook: %s", got)
	}
	bad := strings.Replace(b1293Log, "- First release (B1).", "- First release (B1).\n- Late fix (B1310).", 1)
	b1309Write(t, file, bad)
	b1309Git(t, root, "add", "CHANGELOG.md")
	cmd = testexec.Command(t, "git", "-c", "user.name=B1310", "-c", "user.email=b1310@example.invalid", "commit", "-qm", "bad")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "put it under ## [Unreleased]") {
		t.Fatalf("re-pinned hook must refuse released-heading addition: %v: %s", err, out)
	}
	good := strings.Replace(b1293Log, "- Pending fix (B2).", "- Pending fix (B2).\n- New fix (B1310).", 1)
	b1309Write(t, file, good)
	b1309Git(t, root, "add", "CHANGELOG.md")
	b1309Git(t, root, "-c", "user.name=B1310", "-c", "user.email=b1310@example.invalid", "commit", "-qm", "good")
}
