package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testexec"
)

// B1380 block path: a block review runs in a linked worktree, which git
// builds without ignored files; a needs_file request for a file matching
// context.readable_ignored is read from the main checkout, as context only.
// A symlink under a glob is refused, and without the key nothing changes.

const (
	b1380Body   = "export const ROUTES_B1380 = 1"
	b1380Target = "B1380_SYMLINK_TARGET"
)

// b1380Block is a main checkout holding the ignored wayfinder/routes.ts and
// a linked block worktree that changed notes.txt and holds a symlink
// wayfinder/link.ts; it returns the worktree.
func b1380Block(t *testing.T) string {
	t.Helper()
	main := buildRepo(t, fixture{Commit: map[string]string{".gitignore": "wayfinder/\n", "notes.txt": "before\n"}})
	wt := filepath.Join(t.TempDir(), "block")
	cmd := testexec.Command(t, "git", "-c", "user.name=t", "-c", "user.email=t@t", "worktree", "add", "-q", "-b", "blk", wt, "HEAD")
	cmd.Dir = main
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + main}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git worktree add: %v %s", err, out)
	}
	wt, _ = filepath.EvalSymlinks(wt)
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(main, "wayfinder", "routes.ts"), b1380Body+"\n")
	write(filepath.Join(wt, "notes.txt"), "after\n")
	write(filepath.Join(wt, "target.txt"), b1380Target+"\n")
	if err := os.MkdirAll(filepath.Join(wt, "wayfinder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(wt, "target.txt"), filepath.Join(wt, "wayfinder", "link.ts")); err != nil {
		t.Fatal(err)
	}
	return wt
}

func b1380Engine(t *testing.T, wt string, globs []any, script []any) engineRun {
	t.Helper()
	useRepoLenses(t)
	cfg := baseCfg()
	if globs != nil {
		cfg["context"] = map[string]any{"readable_ignored": globs}
	}
	risk := 1.0
	run := runEngine(t, Input{RepoRoot: wt, File: "notes.txt", Cfg: cfg, Risk: &risk, WorkDir: filepath.Join(t.TempDir(), "b1380-work")}, script, true)
	if run.err != nil {
		t.Fatal(run.err)
	}
	return run
}

func TestB1380BlockReviewReadsIgnoredFromMainCheckout(t *testing.T) {
	wt := b1380Block(t)
	run := b1380Engine(t, wt, []any{"wayfinder/**"}, []any{b1367Needs("wayfinder/routes.ts", "wayfinder/link.ts"), okSession()})
	if len(run.spawns) != 2 || run.result.Get("approved") != true {
		t.Fatalf("want 2 calls and approval, got %d: %s", len(run.spawns), mustJSON(t, run.result))
	}
	prompt := run.spawns[1].Get("text").(string)
	if !strings.Contains(prompt, "### wayfinder/routes.ts (git-ignored, context only") || !strings.Contains(prompt, "1| "+b1380Body) {
		t.Fatalf("the main checkout's ignored file was not attached as context: %s", prompt)
	}
	if strings.Contains(prompt, b1380Target) {
		t.Fatalf("a symlink under a glob was followed: %s", prompt)
	}
	sessions := run.result.Get("sessions").([]any)
	got := mustJSON(t, sessions[0].(ledger.Object).Get("needs_file_ignored"))
	if !strings.HasPrefix(got, `["wayfinder/routes.ts sha256:`) || strings.Contains(got, "link.ts") {
		t.Fatalf("needs_file_ignored = %s, want only wayfinder/routes.ts with its hash", got)
	}

	t.Run("without the key", func(t *testing.T) {
		run := b1380Engine(t, b1380Block(t), nil, []any{b1367Needs("wayfinder/routes.ts"), okSession()})
		// Without the key the ignored file is unreadable, so it counts as a
		// missing path: B1384 replies "does not exist" and the review goes on.
		if len(run.spawns) != 2 || run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
			t.Fatalf("want 2 calls and the second call's approval, got %d: %s", len(run.spawns), mustJSON(t, run.result))
		}
		prompt := run.spawns[1].Get("text").(string)
		if strings.Contains(prompt, "(git-ignored, context only") || strings.Contains(prompt, b1380Body) {
			t.Fatalf("the ignored file was attached without context.readable_ignored: %s", prompt)
		}
		if !strings.Contains(prompt, `- "wayfinder/routes.ts": `+needsFileDoesNotExist) {
			t.Fatalf("second prompt lacks the does-not-exist reply for wayfinder/routes.ts: %s", prompt)
		}
		sessions := run.result.Get("sessions").([]any)
		if got := sessions[0].(ledger.Object).Get("needs_file_ignored"); got != nil {
			if list, ok := got.([]any); !ok || len(list) != 0 {
				t.Fatalf("needs_file_ignored = %s, want absent or empty", mustJSON(t, got))
			}
		}
	})
}
