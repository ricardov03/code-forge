package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// B1379 (customer report, 1.5.0): a git-ignored context.rules file failed
// the pre-push review and the background commit review of a linked worktree
// with `context-unreadable (... does not exist)`, while `review --staged` in
// the same folder worked. Both reviews run `review --staged` in a throwaway
// worktree, which never holds a git-ignored file. Each test commits and
// pushes in real linked worktrees through the installed hooks, with the
// B1235 fake reviewer whose call log holds one packet per reviewer call.

const (
	b1379Rule = "IGNORED-RULE-B1379"
	b1379More = "MORE-RULE-B1379"
)

// b1379Setup commits a config whose context.rules names two git-ignored
// files (ignored-rules.md and ignored/more-rules.md), installs both hooks
// and returns the fixture; the main checkout holds no rules file.
func b1379Setup(t *testing.T) b1238Fix {
	t.Helper()
	base, remote := b1237Setup(t)
	f := b1238Fix{b1235Fix: base, remote: remote, wt: filepath.Join(base.dir, "wt")}
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"context:\n  rules:\n    - ignored-rules.md\n    - ignored/more-rules.md\n")
	b460Write(t, filepath.Join(f.repo, ".gitignore"), ".code-forge/\nignored-rules.md\nignored/\n")
	f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "rules config")
	f.mustGit(t, f.repo, "push", "-q", "origin", "main")
	f.cf(t, "hook", "install", "--max", "120")
	f.cf(t, "hook", "install", "--pre-push", "--max", "180")
	t.Cleanup(func() { b1265WaitNoWorkers(t, f.home, 15*time.Second) })
	return f
}

// b1379Worktree adds a linked worktree <dir>/<name> on a new branch from main.
func (f b1238Fix) b1379Worktree(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(f.dir, name)
	f.mustGit(t, f.repo, "worktree", "add", "-q", "-b", name, dir, "main")
	return dir
}

// b1379Rules writes both ignored rules files into dir.
func b1379Rules(t *testing.T, f b1238Fix, dir string) {
	t.Helper()
	b460Write(t, filepath.Join(dir, "ignored-rules.md"), b1379Rule+"\n")
	b460Write(t, filepath.Join(dir, "ignored", "more-rules.md"), b1379More+"\n")
	for _, rel := range []string{"ignored-rules.md", "ignored/more-rules.md"} {
		if code, _ := f.git(t, dir, "check-ignore", "-q", rel); code != 0 {
			t.Fatalf("fixture: %s is not git-ignored in %s", rel, dir)
		}
	}
}

func (f b1238Fix) b1379Stage(t *testing.T, dir, file, content string) {
	t.Helper()
	b460Write(t, filepath.Join(dir, file), content)
	f.mustGit(t, dir, "add", "--", file)
}

// b1379Packets is the reviewer packets that contain marker.
func (f b1238Fix) b1379Packets(t *testing.T, marker string) []string {
	t.Helper()
	out := []string{}
	for _, packet := range f.callPackets(t) {
		if strings.Contains(packet, marker) {
			out = append(out, packet)
		}
	}
	return out
}

// b1379WantRules asserts exactly one reviewer packet for the file holding
// marker, and that it carries both ignored rules texts.
func (f b1238Fix) b1379WantRules(t *testing.T, path, marker string) {
	t.Helper()
	packets := f.b1379Packets(t, marker)
	if len(packets) != 1 {
		t.Fatalf("%s: reviewer packets with %s = %d, want 1 (all calls = %d)", path, marker, len(packets), len(f.callPackets(t)))
	}
	if !strings.Contains(packets[0], b1379Rule) || !strings.Contains(packets[0], b1379More) {
		t.Fatalf("%s: the reviewer packet lacks the git-ignored rules (%s, %s):\n%s", path, b1379Rule, b1379More, packets[0])
	}
}

// b1379Settled waits up to 90 s for the background review of dir's HEAD
// commit to leave the running state.
func (f b1238Fix) b1379Settled(t *testing.T, dir string) hookDeferredState {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		state, ok := f.deferredState(t, dir)
		if ok && state.State != "running" && state.Finished != "" {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("background review of %s did not finish in 90s: %+v (found=%v)", dir, state, ok)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func b1379Log(state hookDeferredState) string {
	data, _ := os.ReadFile(state.Log)
	return string(data)
}

func TestB1379IgnoredRulesReachReviewerInAllPaths(t *testing.T) {
	f := b1379Setup(t)
	f.mustGit(t, f.repo, "worktree", "add", "-q", "-b", "feature", f.wt, "main")
	b1379Rules(t, f, f.wt)
	if _, err := os.Lstat(filepath.Join(f.repo, "ignored-rules.md")); !os.IsNotExist(err) {
		t.Fatalf("fixture: the rules file must be only in the linked worktree: %v", err)
	}

	// (c) review --staged in the user's folder.
	f.b1379Stage(t, f.wt, "src/c.txt", "C-LINE-B1379\n")
	code, text := f.call(t, f.wt, "review", "--staged", "--json", "--max", "120")
	if code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("review --staged with git-ignored rules = %d\n%s", code, text)
	}
	f.b1379WantRules(t, "review --staged", "C-LINE-B1379")
	f.mustGit(t, f.wt, "commit", "--no-verify", "-qm", "c")

	// (a) a commit in the linked worktree: the background review.
	code, text, _ = f.commitIn(t, f.wt, "src/a.txt", "A-LINE-B1379\n")
	if code != 0 {
		t.Fatalf("linked worktree commit = %d\n%s", code, text)
	}
	if state := f.b1379Settled(t, f.wt); state.State != "passed" {
		t.Fatalf("background review state = %q, want passed (%s)\n%s", state.State, state.Detail, b1379Log(state))
	}
	f.b1379WantRules(t, "background review", "A-LINE-B1379")

	// (b) a push: the pre-push review of an unreviewed commit.
	f.b1379Stage(t, f.wt, "src/b.txt", "B-LINE-B1379\n")
	f.mustGit(t, f.wt, "commit", "--no-verify", "-qm", "b")
	if code, text := f.git(t, f.wt, "push", "origin", "feature"); code != 0 {
		t.Fatalf("push with git-ignored rules = %d\n%s", code, text)
	}
	f.b1379WantRules(t, "pre-push review", "B-LINE-B1379")
	if got, want := f.remoteRef(t, "feature"), f.mustGit(t, f.wt, "rev-parse", "HEAD"); got != want {
		t.Fatalf("remote feature = %q, want %q", got, want)
	}
}

func TestB1379MissingAndSymlinkStillRefused(t *testing.T) {
	f := b1379Setup(t)

	t.Run("a truly missing rules file", func(t *testing.T) {
		wt := f.b1379Worktree(t, "missing")
		const missing = `"ignored-rules.md" does not exist`
		f.b1379Stage(t, wt, "src/m.txt", "M-LINE-B1379\n")
		code, text := f.call(t, wt, "review", "--staged", "--max", "120")
		if code == 0 || !strings.Contains(text, "context-unreadable") || !strings.Contains(text, missing) {
			t.Fatalf("review --staged, missing rules = %d, want context-unreadable %s\n%s", code, missing, text)
		}
		f.mustGit(t, wt, "commit", "--no-verify", "-qm", "m")
		code, text = f.git(t, wt, "push", "origin", "missing")
		if code == 0 || !strings.Contains(text, "context-unreadable") || !strings.Contains(text, missing) || !strings.Contains(text, "push refused") {
			t.Fatalf("push, missing rules = %d, want refused with context-unreadable %s\n%s", code, missing, text)
		}
		if code, text, _ := f.commitIn(t, wt, "src/n.txt", "N-LINE-B1379\n"); code != 0 {
			t.Fatalf("linked worktree commit (deferred) = %d\n%s", code, text)
		}
		state := f.b1379Settled(t, wt)
		log := b1379Log(state)
		if state.State != "refused" || !strings.Contains(log, "context-unreadable") || !strings.Contains(log, missing) {
			t.Fatalf("background review, missing rules: state %q, want refused with context-unreadable %s\n%s", state.State, missing, log)
		}
		if n := len(f.b1379Packets(t, "-LINE-B1379")); n != 0 {
			t.Fatalf("reviewer reached %d time(s) with a missing rules file, want 0", n)
		}
	})

	outside := filepath.Join(f.dir, "outside")
	b460Write(t, filepath.Join(outside, "more-rules.md"), b1379More+"\n")
	cases := []struct {
		name, want string
		plant      func(t *testing.T, wt string)
	}{
		{"a symlinked rules file", `context.rules: "ignored-rules.md" is a symlink`, func(t *testing.T, wt string) {
			b460Write(t, filepath.Join(wt, "ignored", "more-rules.md"), b1379More+"\n")
			b460Write(t, filepath.Join(wt, "ignored", "real-rules.md"), b1379Rule+"\n") // a target inside the folder: only the link itself is refused
			if err := os.Symlink(filepath.Join(wt, "ignored", "real-rules.md"), filepath.Join(wt, "ignored-rules.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{"a rules folder symlinked outside", `context.rules: "ignored/more-rules.md" leads outside the repository`, func(t *testing.T, wt string) {
			b460Write(t, filepath.Join(wt, "ignored-rules.md"), b1379Rule+"\n")
			if err := os.Symlink(outside, filepath.Join(wt, "ignored")); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			branch := []string{"symfile", "symdir"}[i]
			wt := f.b1379Worktree(t, branch)
			tc.plant(t, wt)
			before := len(f.callPackets(t))
			f.b1379Stage(t, wt, "src/s.txt", "S-LINE-B1379\n")
			code, text := f.call(t, wt, "review", "--staged", "--max", "120")
			if code == 0 || !strings.Contains(text, tc.want) {
				t.Fatalf("review --staged = %d, want refused with %s\n%s", code, tc.want, text)
			}
			if code, text := f.git(t, wt, "commit", "-qm", "s"); code == 0 || !strings.Contains(text, tc.want) {
				t.Fatalf("linked worktree commit = %d, want refused with %s\n%s", code, tc.want, text)
			}
			f.mustGit(t, wt, "commit", "--no-verify", "-qm", "s")
			code, text = f.git(t, wt, "push", "origin", branch)
			if code == 0 || !strings.Contains(text, tc.want) || !strings.Contains(text, "push refused") {
				t.Fatalf("push = %d, want refused with %s\n%s", code, tc.want, text)
			}
			if after := len(f.callPackets(t)); after != before {
				t.Fatalf("reviewer calls went from %d to %d past a refused rules file, want no call", before, after)
			}
		})
	}
}

// TestB1379SameContextKeyAcrossPaths: the per-file approval key (B1234,
// B1369) of the same staged bytes is the same in review --staged, the
// pre-push review and the background commit review, each run in its own
// linked worktree with the same git-ignored rules: a pass stored by one
// path is reused by the others with no reviewer call.
func TestB1379SameContextKeyAcrossPaths(t *testing.T) {
	f := b1379Setup(t)
	const keep, keepMark = "src/k.txt", "KEEP-LINE-B1379"

	// (c) review --staged approves k.txt and stores its per-file pass.
	staged := f.b1379Worktree(t, "staged")
	b1379Rules(t, f, staged)
	f.b1379Stage(t, staged, keep, keepMark+"\n")
	if code, text := f.call(t, staged, "review", "--staged", "--json", "--max", "120"); code != 0 || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("review --staged = %d\n%s", code, text)
	}
	if n := len(f.b1379Packets(t, keepMark)); n != 1 {
		t.Fatalf("review --staged reviewer packets with %s = %d, want 1", keepMark, n)
	}

	// (b) a push of the same k.txt bytes plus a new file.
	push := f.b1379Worktree(t, "pushed")
	b1379Rules(t, f, push)
	f.b1379Stage(t, push, keep, keepMark+"\n")
	f.b1379Stage(t, push, "src/b.txt", "PUSH-LINE-B1379\n")
	f.mustGit(t, push, "commit", "--no-verify", "-qm", "k and b")
	if code, text := f.git(t, push, "push", "origin", "pushed"); code != 0 {
		t.Fatalf("push = %d\n%s", code, text)
	}
	if n := len(f.b1379Packets(t, "PUSH-LINE-B1379")); n != 1 {
		t.Fatalf("pre-push reviewer packets with the new file = %d, want 1", n)
	}
	if n := len(f.b1379Packets(t, keepMark)); n != 1 {
		t.Fatalf("pre-push review re-reviewed %s: packets with it = %d, want still 1 (the review --staged pass reused)", keep, n)
	}

	// (a) a commit of the same k.txt bytes plus a new file in a linked worktree.
	bg := f.b1379Worktree(t, "background")
	b1379Rules(t, f, bg)
	f.b1379Stage(t, bg, keep, keepMark+"\n")
	if code, text, _ := f.commitIn(t, bg, "src/a.txt", "BG-LINE-B1379\n"); code != 0 {
		t.Fatalf("linked worktree commit = %d\n%s", code, text)
	}
	if state := f.b1379Settled(t, bg); state.State != "passed" {
		t.Fatalf("background review state = %q, want passed (%s)\n%s", state.State, state.Detail, b1379Log(state))
	}
	if n := len(f.b1379Packets(t, "BG-LINE-B1379")); n != 1 {
		t.Fatalf("background reviewer packets with the new file = %d, want 1", n)
	}
	if n := len(f.b1379Packets(t, keepMark)); n != 1 {
		t.Fatalf("background review re-reviewed %s: packets with it = %d, want still 1 (the stored pass reused)", keep, n)
	}
}
