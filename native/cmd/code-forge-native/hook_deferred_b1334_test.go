package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Variable initialization precedes the B1264 fixture's CLI init. These
// overrides exist only in our privately named test executable.
var b1334SlowTimings = func() bool {
	name := filepath.Base(os.Args[0])
	if (name == "b1334-slow-native" || name == "b1334-slow-expired-native") && len(os.Args) >= 3 && os.Args[1] == "hook" && os.Args[2] == "deferred-review" {
		started, rate := time.Now(), time.Duration(10)
		if name == "b1334-slow-expired-native" {
			rate = 2000
		}
		// Accelerate the existing review clock only in this private child;
		// production keeps its 30s/10m windows and real polling intervals.
		rvfNow = func() time.Time { return started.Add(time.Since(started) * rate) }
	}
	return true
}()

// Wait for either key so the old implementation fails on the receipt
// assertion, rather than timing out waiting for a state it never creates.
func b1334WaitReview(t *testing.T, f b1238Fix, tree string, parents ...string) hookDeferredState {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		for _, parent := range parents {
			path, _, lock, err := hookDeferredPaths(f.wt, parent, tree)
			if err != nil {
				t.Fatal(err)
			}
			if state, ok := hookDeferredRead(path); ok && state.State != "running" && !hookDeferredAlive(lock) {
				return state
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("background review did not finish: tree=%s parents=%v calls=%d", tree, parents, len(f.callPackets(t)))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestB1334AmendReviewsWholeCommit(t *testing.T) {
	for _, mode := range []string{"approve", "findings"} {
		t.Run(mode, func(t *testing.T) {
			f := b1238Setup(t, "60", "60")
			t.Setenv("HOME", f.home)
			cleanup := func() { b1113ReapFixture(t, f.home, f.binary) }
			t.Cleanup(cleanup)
			defer cleanup()
			parent := f.mustGit(t, f.wt, "rev-parse", "HEAD")
			if code, text, _ := f.commitIn(t, f.wt, "src/a.txt", "hello\nB1334-ORIGINAL\nthree\n"); code != 0 {
				t.Fatalf("original commit = %d\n%s", code, text)
			}
			original := f.mustGit(t, f.wt, "rev-parse", "HEAD")
			originalTree := f.mustGit(t, f.wt, "rev-parse", "HEAD^{tree}")
			if state := b1334WaitReview(t, f, originalTree, parent); state.State != "passed" {
				t.Fatalf("original review = %+v", state)
			}
			before := len(f.callPackets(t))
			f.mode(t, mode)
			// Hold the child's HEAD poll until an immediate push-gate wait
			// has exercised the still-live review under the replaced key.
			parentGate := filepath.Join(f.dir, "b1334-parent-gate")
			observed := filepath.Join(f.dir, "b1334-parent-observed")
			releaseParent := func() { _ = os.WriteFile(parentGate, []byte("go\n"), 0600) }
			t.Cleanup(releaseParent)
			defer releaseParent()
			b460Write(t, filepath.Join(f.bin, "git"), "#!/bin/sh\nif [ \"$1\" = show ] && [ \"$3\" = '--format=%H %T %P' ]; then\necho observed > '"+observed+"'\nwhile [ ! -f '"+parentGate+"' ]; do sleep 0.05; done\nfi\nexec /usr/bin/git \"$@\"\n")
			if err := os.Chmod(filepath.Join(f.bin, "git"), 0755); err != nil {
				t.Fatal(err)
			}
			// Git prepends its exec directory for hooks; put the controlled
			// Git wrapper first again inside this fixture's installed hook.
			hook := filepath.Join(f.repo, ".git", "hooks", "pre-commit")
			script, err := os.ReadFile(hook)
			if err != nil {
				t.Fatal(err)
			}
			b460Write(t, hook, strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\nPATH='"+f.bin+"':$PATH\nexport PATH\n", 1))
			// The shared fake reports findings in a.txt; this amend edits b.txt.
			b460Write(t, filepath.Join(f.bin, "approved-reviewer"), strings.ReplaceAll(strings.ReplaceAll(b553Claude, "src/a.txt", "src/b.txt"), "the line says world", "B1334-AMEND"))
			gate, ready := filepath.Join(f.dir, "b1334-gate"), filepath.Join(f.dir, "b1334-ready")
			releaseGate := func() { _ = os.WriteFile(gate, []byte("go\n"), 0600) }
			t.Cleanup(releaseGate)
			defer releaseGate()
			f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\necho ready > '"+ready+"'\nwhile [ ! -f '"+gate+"' ]; do sleep 0.05; done\nprintf '%s' \"$in\" | '"+filepath.Join(f.bin, "approved-reviewer")+"'\n")
			b460Write(t, filepath.Join(f.wt, "src/b.txt"), "one\nB1334-AMEND\n")
			f.mustGit(t, f.wt, "add", "src/b.txt")
			code, text := f.git(t, f.wt, "commit", "--amend", "--no-edit")
			if code != 0 || !strings.Contains(text, "the push gate waits for it") {
				t.Fatalf("amend did not defer: code=%d\n%s", code, text)
			}
			amended := f.mustGit(t, f.wt, "rev-parse", "HEAD")
			tree := f.mustGit(t, f.wt, "rev-parse", "HEAD^{tree}")
			if got := f.mustGit(t, f.wt, "rev-parse", "HEAD^"); got != parent || amended == original {
				t.Fatalf("amend: parent=%s want=%s old=%s new=%s", got, parent, original, amended)
			}
			// Verify that the recognition window actually reaches HEAD before
			// probing its lock handoff, rather than falling back immediately.
			for deadline := time.Now().Add(30 * time.Second); ; {
				if _, err := os.Stat(observed); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("initial recognition window expired without observing HEAD")
				}
				time.Sleep(100 * time.Millisecond)
			}
			earlyFound, _, earlyErr := hookDeferredWait(f.wt, hookPushCommit{sha: amended, parent: parent, tree: tree}, time.Now().Add(120*time.Millisecond))
			releaseParent()
			for deadline := time.Now().Add(90 * time.Second); ; {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("amended reviewer did not reach its gate")
				}
				time.Sleep(100 * time.Millisecond)
			}
			_, _, lock, err := hookDeferredPaths(f.wt, parent, tree)
			if err != nil {
				t.Fatal(err)
			}
			live := hookDeferredAlive(lock)
			found, _, waitErr := hookDeferredWait(f.wt, hookPushCommit{sha: amended, parent: parent, tree: tree}, time.Now().Add(120*time.Millisecond))
			releaseGate()
			state := b1334WaitReview(t, f, tree, parent, original)
			want := "passed"
			if mode == "findings" {
				want = "refused"
			}
			if state.State != want {
				t.Fatalf("amended review = %+v, want %s", state, want)
			}
			if valid := hookReceiptValid(f.wt, parent, tree); valid != (mode == "approve") {
				t.Fatalf("amended whole-commit receipt valid=%v, want %v: real parent=%s tree=%s reviewed parent=%s", valid, mode == "approve", parent, tree, state.Parent)
			}
			if state.Parent != parent {
				t.Fatalf("amended review = %+v, want real parent %s", state, parent)
			}
			if mode == "approve" {
				data, err := os.ReadFile(f.signedReceiptPath(parent, tree))
				if err != nil || strings.Count(string(data), "\nfile ") != 2 || !strings.Contains(string(data), `file "src/a.txt" `) || !strings.Contains(string(data), `file "src/b.txt" `) {
					t.Fatalf("whole amended receipt must cover both files: err=%v\n%s", err, data)
				}
			}
			if !live || !found || waitErr == nil || !strings.Contains(waitErr.Error(), "timeout waiting") {
				t.Fatalf("amended running review: live lock=%v found=%v wait error=%v, want live lock and a bounded wait", live, found, waitErr)
			}
			if !earlyFound || earlyErr == nil || !strings.Contains(earlyErr.Error(), "timeout waiting") {
				t.Fatalf("push before retarget: found=%v error=%v, want a bounded wait for the live replaced key", earlyFound, earlyErr)
			}
			if hookReceiptValid(f.wt, original, tree) {
				t.Fatal("amend left a receipt against the replaced commit")
			}
			calls := len(f.callPackets(t))
			if calls <= before || !strings.Contains(strings.Join(f.callPackets(t)[before:], "\n"), "B1334-AMEND") {
				t.Fatalf("amend reviewer calls=%d before=%d, want a review of B1334-AMEND", calls, before)
			}
			code, text = f.git(t, f.wt, "push", "origin", "feature")
			if mode == "approve" {
				if code != 0 || f.remoteRef(t, "feature") != amended {
					t.Fatalf("push of approved amend = %d\n%s", code, text)
				}
			} else if code == 0 || !strings.Contains(text, "push refused") || !strings.Contains(text, "a bug") || f.remoteRef(t, "feature") != "" {
				t.Fatalf("push of refused amend = %d\n%s", code, text)
			}
			if got := len(f.callPackets(t)); got != calls || strings.Contains(text, "reviewing commit") {
				t.Fatalf("push started another review: calls=%d want=%d\n%s", got, calls, text)
			}
			t.Logf("amend %s: background calls=%d; push added 0 calls", mode, calls-before)
		})
	}
}

func TestB1334NormalCommitUnchanged(t *testing.T) {
	f := b1238Setup(t, "60", "60")
	t.Setenv("HOME", f.home)
	cleanup := func() { b1113ReapFixture(t, f.home, f.binary) }
	t.Cleanup(cleanup)
	defer cleanup()
	parent := f.mustGit(t, f.wt, "rev-parse", "HEAD")
	code, text, _ := f.commitIn(t, f.wt, "src/a.txt", "hello\nB1334-NORMAL\nthree\n")
	if code != 0 || !strings.Contains(text, "the push gate waits for it") {
		t.Fatalf("normal commit did not defer: code=%d\n%s", code, text)
	}
	tree := f.mustGit(t, f.wt, "rev-parse", "HEAD^{tree}")
	state := b1334WaitReview(t, f, tree, parent)
	if state.State != "passed" || state.Parent != parent || !hookReceiptValid(f.wt, parent, tree) {
		t.Fatalf("normal commit: want valid receipt for previous HEAD %s and tree %s; state=%+v", parent, tree, state)
	}
	if calls := f.callPackets(t); len(calls) != 1 || !strings.Contains(calls[0], "B1334-NORMAL") {
		t.Fatalf("normal reviewer calls=%d, want 1 for B1334-NORMAL", len(calls))
	}
}

func TestB1334SlowEditorAmendStillReviewed(t *testing.T) {
	t.Run("after_fallback", func(t *testing.T) { b1334SlowEditorAmend(t, false) })
	t.Run("review_after_window", func(t *testing.T) { b1334SlowEditorAmend(t, true) })
}

func TestB1334LatePollDoesNotResurrectConsumedState(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(map[bool]string{false: "consumed", true: "replaced"}[replace], func(t *testing.T) {
			f := b1238Setup(t, "60", "60")
			t.Setenv("HOME", f.home)
			f.mustGit(t, f.wt, "commit", "--allow-empty", "-qm", "B1334 prior commit")
			f.binary = filepath.Join(filepath.Dir(f.binary), "b1334-slow-expired-native")
			b1264NativeFixture(t, &f.b1077Fixture)
			f.cf(t, "hook", "install", "--max", "60")
			cleanup := func() { b1113ReapFixture(t, f.home, f.binary) }
			t.Cleanup(cleanup)
			defer cleanup()
			parent := f.mustGit(t, f.wt, "rev-parse", "HEAD")
			b460Write(t, filepath.Join(f.wt, "src/a.txt"), "hello\nB1334-PENDING\nthree\n")
			f.mustGit(t, f.wt, "add", "src/a.txt")
			tree := f.mustGit(t, f.wt, "write-tree")
			path, _, lock, err := hookDeferredPaths(f.wt, parent, tree)
			if err != nil {
				t.Fatal(err)
			}
			gate, ready := filepath.Join(f.dir, "late-poll-gate"), filepath.Join(f.dir, "late-poll-ready")
			release := func() { _ = os.WriteFile(gate, []byte("go\n"), 0600) }
			t.Cleanup(release)
			defer release()
			// Hold the late HEAD read after the finished refusal is published.
			b460Write(t, filepath.Join(f.bin, "git"), "#!/bin/sh\nif [ \"$1\" = show ] && [ \"$3\" = '--format=%H %T %P' ]; then\ncase $(cat '"+path+"' 2>/dev/null) in *'\"state\":\"refused\"'*)\necho ready > '"+ready+"'\nwhile [ ! -f '"+gate+"' ]; do sleep 0.05; done ;; esac\nfi\nexec /usr/bin/git \"$@\"\n")
			if err := os.Chmod(filepath.Join(f.bin, "git"), 0755); err != nil {
				t.Fatal(err)
			}
			f.mode(t, "findings")
			cmd := b1264Command(t, f.binary, f.wt, f.env, "hook", "pre-commit", "--max", "60")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("start background review: %v\n%s", err, out)
			}
			for deadline := time.Now().Add(60 * time.Second); ; {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				if time.Now().After(deadline) {
					state, _ := hookDeferredRead(path)
					t.Fatalf("late poll did not reach gate: %+v", state)
				}
				time.Sleep(50 * time.Millisecond)
			}
			state, _ := hookDeferredRead(path)
			found, out, waitErr := hookDeferredWait(f.wt, hookPushCommit{parent: parent, tree: tree}, time.Now().Add(time.Second))
			if !found || waitErr == nil || !strings.Contains(out, "a bug") {
				t.Fatalf("consume refusal: found=%v err=%v out=%s", found, waitErr, out)
			}
			if replace {
				state.PID++
				state.Detail = "replacement review"
				if err := hookDeferredWrite(path, state); err != nil {
					t.Fatal(err)
				}
			}
			release()
			for deadline := time.Now().Add(30 * time.Second); hookDeferredAlive(lock); {
				if time.Now().After(deadline) {
					t.Fatal("late-poll child did not exit")
				}
				time.Sleep(50 * time.Millisecond)
			}
			got, exists := hookDeferredRead(path)
			if replace {
				if !exists || got.PID != state.PID || got.Detail != state.Detail || got.Settled {
					t.Fatalf("late poll overwrote another PID's state: got=%+v want=%+v", got, state)
				}
			} else if exists {
				t.Fatalf("late poll resurrected consumed refusal: %+v", got)
			} else if found, _, err := hookDeferredWait(f.wt, hookPushCommit{parent: parent, tree: tree}, time.Now()); found || err != nil {
				t.Fatalf("next push still sees consumed review: found=%v err=%v", found, err)
			}
		})
	}
}

func b1334SlowEditorAmend(t *testing.T, expired bool) {
	f := b1238Setup(t, "60", "60")
	t.Setenv("HOME", f.home)
	// A private test executable lets package-level timing seams reach the
	// detached child without adding a user-settable environment switch.
	f.binary = filepath.Join(filepath.Dir(f.binary), "b1334-slow-native")
	if expired {
		f.binary = filepath.Join(filepath.Dir(f.binary), "b1334-slow-expired-native")
	}
	b1264NativeFixture(t, &f.b1077Fixture)
	f.cf(t, "hook", "install", "--max", "60")
	f.cf(t, "hook", "install", "--pre-push", "--max", "60")
	cleanup := func() { b1113ReapFixture(t, f.home, f.binary) }
	t.Cleanup(cleanup)
	defer cleanup()
	parent := f.mustGit(t, f.wt, "rev-parse", "HEAD")
	if code, text, _ := f.commitIn(t, f.wt, "src/a.txt", "hello\nB1334-BEFORE-EDITOR\nthree\n"); code != 0 {
		t.Fatalf("original commit = %d\n%s", code, text)
	}
	original := f.mustGit(t, f.wt, "rev-parse", "HEAD")
	originalTree := f.mustGit(t, f.wt, "rev-parse", "HEAD^{tree}")
	if state := b1334WaitReview(t, f, originalTree, parent); state.State != "passed" {
		t.Fatalf("original review = %+v", state)
	}
	gate := filepath.Join(f.dir, "b1334-editor-gate")
	releaseEditor := func() { _ = os.WriteFile(gate, []byte("go\n"), 0600) }
	t.Cleanup(releaseEditor)
	defer releaseEditor()
	editor := filepath.Join(f.bin, "b1334-editor")
	b460Write(t, editor, "#!/bin/sh\nwhile [ ! -f '"+gate+"' ]; do sleep 0.05; done\n")
	if err := os.Chmod(editor, 0755); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "GIT_EDITOR="+editor)
	reviewGate, reviewReady := filepath.Join(f.dir, "b1334-review-gate"), filepath.Join(f.dir, "b1334-review-ready")
	releaseReview := func() { _ = os.WriteFile(reviewGate, []byte("go\n"), 0600) }
	t.Cleanup(releaseReview)
	defer releaseReview()
	if expired {
		f.reviewer(t, "#!/bin/sh\nin=$(cat)\necho ready > '"+reviewReady+"'\nwhile [ ! -f '"+reviewGate+"' ]; do sleep 0.05; done\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nprintf '%s' \"$in\" | '"+filepath.Join(f.bin, "approved-reviewer")+"'\n")
	}
	b460Write(t, filepath.Join(f.wt, "src/b.txt"), "one\nB1334-SLOW-EDITOR\n")
	f.mustGit(t, f.wt, "add", "src/b.txt")
	tree := f.mustGit(t, f.wt, "write-tree")
	cmd := b1264Command(t, "git", f.wt, f.env, "-c", "user.name=Hook", "-c", "user.email=hook@example.invalid", "-c", "commit.gpgsign=false", "commit", "--amend")
	t.Cleanup(func() { b1264Kill(cmd) })
	defer b1264Kill(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	path, _, lock, err := hookDeferredPaths(f.wt, original, tree)
	if err != nil {
		t.Fatal(err)
	}
	var fallback hookDeferredState
	for deadline := time.Now().Add(90 * time.Second); ; {
		fallback, _ = hookDeferredRead(path)
		_, readyErr := os.Stat(reviewReady)
		if expired && readyErr == nil || !expired && fallback.State == "passed" && hookReceiptValid(f.wt, original, tree) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fallback review did not pass while editor was open: %+v", fallback)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := f.mustGit(t, f.wt, "rev-parse", "HEAD"); got != original {
		t.Fatalf("editor did not hold the amend: HEAD=%s want=%s", got, original)
	}
	releaseEditor()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("slow-editor amend: %v", err)
	}
	releaseReview() // this review finishes after its shortened late window
	for deadline := time.Now().Add(90 * time.Second); !hookReceiptValid(f.wt, parent, tree); {
		if !hookDeferredAlive(lock) || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !hookReceiptValid(f.wt, parent, tree) {
		t.Fatalf("late-amend receipt valid=false for real parent=%s tree=%s after fallback review finished", parent, tree)
	}
	if !hookReceiptValid(f.wt, original, tree) {
		t.Fatal("late amend skipped the required original-pair fallback review")
	}
	state := b1334WaitReview(t, f, tree, parent)
	if state.State != "passed" || state.PID != fallback.PID {
		t.Fatalf("late amend must use the same detached child: fallback=%+v amended=%+v", fallback, state)
	}
	calls := len(f.callPackets(t))
	code, text := f.git(t, f.wt, "push", "origin", "feature")
	if code != 0 || len(f.callPackets(t)) != calls || strings.Contains(text, "reviewing commit") || f.remoteRef(t, "feature") != f.mustGit(t, f.wt, "rev-parse", "HEAD") {
		t.Fatalf("late-amend push must add zero reviewer calls: code=%d before=%d after=%d\n%s", code, calls, len(f.callPackets(t)), text)
	}
	t.Logf("slow-editor amend: same child pid=%d, push added 0 reviewer calls", state.PID)
}
