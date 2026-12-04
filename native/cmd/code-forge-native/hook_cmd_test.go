package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/refguard"
)

type b1077Fixture struct {
	b553Fix
	binary string
	env    []string
}

func b1077Setup(t *testing.T) b1077Fixture {
	t.Helper()
	f := b553Fixture(t, "approve")
	binary := b553Binary(t)
	// All child CLIs are isolated from the lane run, global git settings and keys.
	env := append(b553Env(f), "CODE_FORGE_RUN_ID=", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "CODE_FORGE_NODE=/nonexistent", "GIT_TERMINAL_PROMPT=0")
	b460Write(t, filepath.Join(f.repo, ".gitignore"), ".code-forge/\n")
	t.Cleanup(func() { b553Reap(t, f) })
	return b1077Fixture{f, binary, env}
}
func (f b1077Fixture) call(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	code, out, err := b969Exec(t, dir, f.env, append([]string{f.binary}, args...)...)
	text := out + err
	if len(args) > 0 && args[0] == "review" {
		for _, id := range b553RunRe.FindAllString(text, -1) {
			if pids := b884Workers(id); len(pids) > 0 {
				t.Errorf("staged review left workers for %s: %v", id, pids)
			}
		}
	}
	return code, text
}
func (f b1077Fixture) cf(t *testing.T, args ...string) string {
	t.Helper()
	code, text := f.call(t, f.repo, args...)
	if code != 0 {
		t.Fatalf("%v = %d\n%s", args, code, text)
	}
	return text
}
func (f b1077Fixture) git(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	code, out, err := b969Exec(t, dir, f.env, append([]string{"git", "-c", "user.name=Hook", "-c", "user.email=hook@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	return code, strings.TrimSpace(out + err)
}
func (f b1077Fixture) mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	code, text := f.git(t, dir, args...)
	if code != 0 {
		t.Fatalf("git %v = %d\n%s", args, code, text)
	}
	return text
}
func (f b1077Fixture) reviewer(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(f.bin, "claude")
	b460Write(t, path, body)
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
}

func TestB1169HookFixtureLowDisk(t *testing.T) {
	f := b1169LowDiskHookFixture(t)
	f.cf(t, "run", "start", "--cwd", ".", "--run", "r-b1169-isolated")
	f.cf(t, "run", "end", "--run", "r-b1169-isolated")
}

func TestB1077HookInstallAndSkip(t *testing.T) {
	f := b1077Setup(t)
	hook := filepath.Join(f.repo, ".git/hooks/pre-commit")
	b460Write(t, hook, "#!/bin/sh\nexit 19\n")
	if code, text := f.call(t, f.repo, "hook", "install"); code != 1 || !strings.Contains(text, "--force") {
		t.Fatalf("foreign hook: %d %s", code, text)
	}
	before, _ := os.ReadFile(hook)
	if string(before) != "#!/bin/sh\nexit 19\n" {
		t.Fatalf("foreign hook changed: %q", before)
	}
	f.cf(t, "hook", "install", "--force")
	f.cf(t, "hook", "install")
	info, err := os.Stat(hook)
	if err != nil || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("hook executable: %v %v", info, err)
	}
	// A real guarded block checkout shares the hook, but must never call a model.
	tree := filepath.Join(f.dir, "block")
	f.mustGit(t, f.repo, "worktree", "add", "-qb", "forge/r-hook/B1", tree, "HEAD")
	if _, err := refguard.Install(tree, "main", "forge/r-hook/B1", "forge/{run}/{block}"); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\necho called > '"+filepath.Join(f.dir, "unexpected-model")+"'\nexit 9\n")
	b460Write(t, filepath.Join(tree, "src/a.txt"), "block change\n")
	f.mustGit(t, tree, "add", "src/a.txt")
	f.mustGit(t, tree, "commit", "-qm", "block commit")
	if code, text := f.call(t, tree, "review", "--staged", "--json"); code != 0 || strings.TrimSpace(text) != `{"ok":true,"staged":true,"skipped":"block_worktree"}` {
		t.Fatalf("block staged review: %d %s", code, text)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "unexpected-model")); !os.IsNotExist(err) {
		t.Fatalf("block hook invoked reviewer: %v", err)
	}
}

func TestB1077StagedReviewAndCache(t *testing.T) {
	f := b1077Setup(t)
	if out := strings.TrimSpace(f.cf(t, "review", "--staged", "--json")); out != `{"ok":true,"staged":true,"nothing_to_review":true}` {
		t.Fatalf("empty staged review: %s", out)
	}
	packets := filepath.Join(f.dir, "packets")
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '%s\\n' \"$in\" >> '"+packets+"'\nprintf '%s' \"$in\" | '"+filepath.Join(f.bin, "approved-reviewer")+"'\n")
	b460Write(t, filepath.Join(f.bin, "approved-reviewer"), b553Claude)
	if err := os.Chmod(filepath.Join(f.bin, "approved-reviewer"), 0755); err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, "src/a.txt"), "hello\nINDEX-ONLY\nthree\n")
	f.mustGit(t, f.repo, "add", "src/a.txt")
	b460Write(t, filepath.Join(f.repo, "src/a.txt"), "hello\nUNSTAGED-PRIVATE\nthree\n")
	if out := f.cf(t, "review", "--staged", "--json", "--max", "30"); !strings.Contains(out, `"ok":true`) {
		t.Fatalf("review: %s", out)
	}
	first, err := os.ReadFile(packets)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), "INDEX-ONLY") || strings.Contains(string(first), "UNSTAGED-PRIVATE") {
		t.Fatalf("wrong staged packet: %s", first)
	}
	// An exact authenticated cache hit must not even start a reviewer/worker.
	f.reviewer(t, "#!/bin/sh\necho unexpected >> '"+packets+"'\nexit 7\n")
	start := time.Now()
	if out := f.cf(t, "review", "--staged", "--json"); !strings.Contains(out, `"source":"cache"`) {
		t.Fatalf("cache: %s", out)
	}
	elapsed := time.Since(start)
	t.Logf("B1077 cached pass: %s, no model calls", elapsed)
	second, _ := os.ReadFile(packets)
	if string(first) != string(second) {
		t.Fatalf("cache invoked model: %s", second)
	}
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// B1209: HEAD's committed config judges the commit, so an unstaged budget
	// edit changes nothing: the cached approval stands and a note says why.
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"budget:\n  usd: 10\n")
	code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "30")
	afterBudget, _ := os.ReadFile(packets)
	if code != 0 || !strings.Contains(text, `"source":"cache"`) || !strings.Contains(text, ".code-forge.yml differs from HEAD") || string(afterBudget) != string(second) {
		t.Fatalf("an unstaged config edit changed the staged review: %d %s\n%s", code, text, afterBudget)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg))
	// New staged bytes cannot reuse the old approval.
	b460Write(t, filepath.Join(f.repo, "src/a.txt"), "changed again\n")
	f.mustGit(t, f.repo, "add", "src/a.txt")
	code, text = f.call(t, f.repo, "review", "--staged", "--max", "30")
	afterIndex, _ := os.ReadFile(packets)
	if code == 0 || strings.Contains(text, `"source":"cache"`) || strings.Count(string(afterIndex), "unexpected") <= strings.Count(string(afterBudget), "unexpected") {
		t.Fatalf("changed index did not call model: %d %s\n%s", code, text, afterIndex)
	}

	t.Run("flag-like staged path fails closed", func(t *testing.T) {
		b460Write(t, filepath.Join(f.repo, "--intent"), "must not become a flag\n")
		f.mustGit(t, f.repo, "add", "--", "--intent")
		code, text := f.call(t, f.repo, "review", "--staged", "--max", "30")
		if code != 2 || !strings.Contains(text, `unsupported staged path: "--intent"`) {
			t.Fatalf("flag-like path: %d %s", code, text)
		}
		after, _ := os.ReadFile(packets)
		if string(after) != string(afterIndex) {
			t.Fatalf("unsupported path reached a reviewer: %s", after)
		}
	})
	t.Run("staged runtime symlinks cannot write outside snapshot", func(t *testing.T) {
		isolated := b1077Setup(t)
		outsideConfig := filepath.Join(isolated.dir, "outside-config")
		outsideState := filepath.Join(isolated.dir, "outside-state")
		if err := os.MkdirAll(outsideState, 0700); err != nil {
			t.Fatal(err)
		}
		b460Write(t, outsideConfig, "preserve this config\n")
		b460Write(t, filepath.Join(outsideState, "marker"), "preserve this state\n")
		for _, entry := range []struct{ path, target string }{{".code-forge.yml", outsideConfig}, {".code-forge", outsideState}} {
			source := filepath.Join(isolated.dir, "link-blob")
			b460Write(t, source, entry.target)
			blob := isolated.mustGit(t, isolated.repo, "hash-object", "-w", source)
			isolated.mustGit(t, isolated.repo, "update-index", "--add", "--cacheinfo", "120000,"+blob+","+entry.path)
		}
		isolated.mustGit(t, isolated.repo, "add", "src/a.txt")
		if out := isolated.cf(t, "review", "--staged", "--json", "--max", "30"); !strings.Contains(out, `"ok":true`) {
			t.Fatalf("symlink snapshot: %s", out)
		}
		data, err := os.ReadFile(outsideConfig)
		if err != nil || string(data) != "preserve this config\n" {
			t.Fatalf("snapshot followed config symlink: %q %v", data, err)
		}
		entries, err := os.ReadDir(outsideState)
		if err != nil || len(entries) != 1 || entries[0].Name() != "marker" {
			t.Fatalf("snapshot wrote behind state symlink: %v %v", entries, err)
		}
	})
	t.Run("partial commit uses Git temporary index", func(t *testing.T) {
		partial := b1077Setup(t)
		packet := filepath.Join(partial.dir, "partial-packets")
		b460Write(t, filepath.Join(partial.bin, "approved-reviewer"), b553Claude)
		if err := os.Chmod(filepath.Join(partial.bin, "approved-reviewer"), 0755); err != nil {
			t.Fatal(err)
		}
		partial.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '%s\\n' \"$in\" >> '"+packet+"'\nprintf '%s' \"$in\" | '"+filepath.Join(partial.bin, "approved-reviewer")+"'\n")
		partial.cf(t, "hook", "install")
		b460Write(t, filepath.Join(partial.repo, "src/b.txt"), "OTHER-STAGED-CHANGE\n")
		partial.mustGit(t, partial.repo, "add", "src/b.txt")
		b460Write(t, filepath.Join(partial.repo, "src/a.txt"), "PARTIAL-COMMIT\n")
		partial.mustGit(t, partial.repo, "commit", "--only", "src/a.txt", "-qm", "partial")
		content, err := os.ReadFile(packet)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "PARTIAL-COMMIT") || strings.Contains(string(content), "OTHER-STAGED-CHANGE") {
			t.Fatalf("wrong partial-commit packet: %s", content)
		}
		if staged := partial.mustGit(t, partial.repo, "diff", "--cached", "--name-only"); staged != "src/b.txt" {
			t.Fatalf("partial commit changed original index: %s", staged)
		}
	})
}

func TestB1077HookTimeoutAndFindings(t *testing.T) {
	for _, mode := range []string{"timeout", "findings"} {
		t.Run(mode, func(t *testing.T) {
			f := b1077Setup(t)
			max := "1"
			if mode == "findings" {
				max = "30"
			}
			f.cf(t, "hook", "install", "--max", max)
			if mode == "timeout" {
				f.reviewer(t, "#!/bin/sh\ncat >/dev/null\nsleep 10\n")
			} else {
				b460Write(t, filepath.Join(f.bin, "mode"), "findings\n")
			}
			f.mustGit(t, f.repo, "add", "src/a.txt")
			before := f.mustGit(t, f.repo, "rev-parse", "HEAD")
			code, text := f.git(t, f.repo, "commit", "-qm", "must refuse")
			if code == 0 {
				t.Fatalf("%s allowed commit: %s", mode, text)
			}
			want := "timeout"
			if mode == "findings" {
				want = `"result":"findings"`
			}
			if !strings.Contains(text, want) {
				t.Fatalf("%s failed for the wrong reason: %s", mode, text)
			}
			if after := f.mustGit(t, f.repo, "rev-parse", "HEAD"); after != before {
				t.Fatalf("failed hook moved HEAD: %s -> %s", before, after)
			}
		})
	}
}

func TestB1077BypassBinnacle(t *testing.T) {
	f := b1077Setup(t)
	f.cf(t, "hook", "install")
	f.mustGit(t, f.repo, "add", "src/a.txt")
	f.mustGit(t, f.repo, "commit", "-qm", "reviewed commit")
	reviewed := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.mustGit(t, f.repo, "commit", "--allow-empty", "-qm", "reviewed empty commit")
	b460Write(t, filepath.Join(f.repo, "src/a.txt"), "bypassed\n")
	f.mustGit(t, f.repo, "add", "src/a.txt")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "bypass")
	bypass := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	tree := filepath.Join(f.dir, "audit-block")
	f.mustGit(t, f.repo, "worktree", "add", "-qb", "forge/r-audit/B1", tree, "HEAD")
	laneFix := f.b553Fix
	laneFix.repo = tree
	t.Cleanup(func() { b553Reap(t, laneFix) })
	if _, err := refguard.Install(tree, "main", "forge/r-audit/B1", "forge/{run}/{block}"); err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(tree, "block-audit.txt"), "block reviewed elsewhere\n")
	f.mustGit(t, tree, "add", "block-audit.txt")
	f.mustGit(t, tree, "commit", "-qm", "block reviewed elsewhere")
	f.mustGit(t, f.repo, "merge", "--ff-only", "forge/r-audit/B1")
	f.cf(t, "run", "start", "--cwd", ".", "--run", "r-b1077-audit")
	bin := f.cf(t, "autopilot", "binnacle", "--run", "r-b1077-audit", "--json")
	var doc struct {
		Found []struct {
			Title string `json:"title"`
		} `json:"found"`
	}
	if err := json.Unmarshal([]byte(bin), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Found) != 1 || !strings.Contains(doc.Found[0].Title, bypass) || strings.Contains(doc.Found[0].Title, reviewed) {
		t.Fatalf("binnacle must list only bypass %s: %s", bypass, bin)
	}
	f.cf(t, "run", "end", "--run", "r-b1077-audit")
	f.cf(t, "run", "start", "--cwd", ".", "--run", "r-b1077-audit-next")
	bin = f.cf(t, "autopilot", "binnacle", "--run", "r-b1077-audit-next", "--json")
	doc.Found = nil
	if err := json.Unmarshal([]byte(bin), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Found) != 0 {
		t.Fatalf("audit repeated a prior commit: %s", bin)
	}
	f.cf(t, "run", "end", "--run", "r-b1077-audit-next")
	// A disappeared checkpoint must not wedge every future audit.
	b460Write(t, filepath.Join(f.repo, ".git/code-forge-hook/last-run"), strings.Repeat("0", 40)+"\n")
	if out := f.cf(t, "run", "start", "--cwd", ".", "--run", "r-b1077-audit-recover"); !strings.Contains(out, "checkpoint no longer resolves") {
		t.Fatalf("checkpoint recovery: %s", out)
	}
	f.cf(t, "run", "end", "--run", "r-b1077-audit-recover")
}
