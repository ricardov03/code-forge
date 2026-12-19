package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// B1380 (customer request): generated files such as Wayfinder route helpers
// are git-ignored, so a reviewer that asked for one with needs_file was
// refused ("gitignored") and the review ended needs_file-refused. With
// context.readable_ignored in HEAD's committed config, a matching ignored
// file is attached from the user's folder as context only. Each test runs
// the real binary in a linked worktree with a fake reviewer that asks for
// the file named in <dir>/b1380-request when the packet holds the
// NEEDS-B1380 marker and no attached files yet, and approves otherwise.

const (
	b1380Invoice = "resources/js/actions/App/Http/Controllers/InvoiceController.ts"
	b1380Need    = "NEEDS-B1380"
	b1380Globs   = "context:\n  readable_ignored:\n    - resources/js/actions/**\n    - routes/**\n    - wayfinder/**\n"
	b1380Ignore  = ".code-forge/\nresources/js/actions/\nroutes/\nwayfinder/\n"
)

// b1380Setup commits extra after the fixture's config plus a .gitignore of
// the reporter's generated folders, installs both hooks and swaps in the
// needs_file fake reviewer.
func b1380Setup(t *testing.T, extra string) b1238Fix {
	t.Helper()
	base, remote := b1237Setup(t)
	f := b1238Fix{b1235Fix: base, remote: remote, wt: filepath.Join(base.dir, "wt")}
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+extra)
	b460Write(t, filepath.Join(f.repo, ".gitignore"), b1380Ignore)
	f.mustGit(t, f.repo, "add", ".code-forge.yml", ".gitignore")
	f.mustGit(t, f.repo, "commit", "--no-verify", "-qm", "readable ignored config")
	f.mustGit(t, f.repo, "push", "-q", "origin", "main")
	f.cf(t, "hook", "install", "--max", "120")
	f.cf(t, "hook", "install", "--pre-push", "--max", "180")
	approve := filepath.Join(f.bin, "approved-reviewer")
	f.reviewer(t, `#!/bin/sh
in=$(cat)
printf '===CALL===\n%s\n' "$in" >> '`+f.calls+`'
heads=$(printf '%s\n' "$in" | grep -E '^@@ -[0-9]+(,[0-9]+)? \+[0-9]+(,[0-9]+)? @@' | sed -E 's/^(@@ -[0-9,]+ \+[0-9,]+ @@).*/\1/' | awk '!s[$0]++' | sed 's/.*/"&"/' | paste -sd, -)
if printf '%s\n' "$in" | grep -q '`+b1380Need+`' && ! printf '%s\n' "$in" | grep -q '^## attached files'; then
	req=$(cat '`+filepath.Join(f.dir, "b1380-request")+`')
	printf '%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":true,"summary":"need the generated file","reviewed_hunks":['"$heads"'],"findings":[],"needs_file":["'"$req"'"]},"usage":{"input_tokens":1000,"output_tokens":300}}'
	exit 0
fi
printf '%s' "$in" | '`+approve+`'
`)
	t.Cleanup(func() { b1265WaitNoWorkers(t, f.home, 15*time.Second) })
	return f
}

// b1380Request sets the paths the fake reviewer asks for with needs_file.
func (f b1238Fix) b1380Request(t *testing.T, rels ...string) {
	t.Helper()
	b460Write(t, filepath.Join(f.dir, "b1380-request"), strings.Join(rels, `","`)+"\n")
}

// b1380Ignored writes rel at content in dir and checks git ignores it.
func (f b1238Fix) b1380Ignored(t *testing.T, dir, rel, content string) {
	t.Helper()
	b460Write(t, filepath.Join(dir, rel), content)
	if code, _ := f.git(t, dir, "check-ignore", "-q", rel); code != 0 {
		t.Fatalf("fixture: %s is not git-ignored in %s", rel, dir)
	}
}

// b1380WantRead asserts the reviewer saw marker twice (the request, then the
// attached round) and that the second packet carries content as context.
func (f b1238Fix) b1380WantRead(t *testing.T, path, marker, content string) {
	t.Helper()
	packets := f.b1379Packets(t, marker)
	if len(packets) != 2 {
		t.Fatalf("%s: reviewer packets with %s = %d, want 2 (the needs_file request, then the attached round)", path, marker, len(packets))
	}
	if strings.Contains(packets[0], content) {
		t.Fatalf("%s: the first packet already holds the ignored file", path)
	}
	if !strings.Contains(packets[1], "### "+b1380Invoice+" (git-ignored, context only") || !strings.Contains(packets[1], content) {
		t.Fatalf("%s: the attached round lacks %s as git-ignored context:\n%s", path, b1380Invoice, packets[1])
	}
}

func TestB1380ReadableIgnoredReachesReviewer(t *testing.T) {
	f := b1380Setup(t, b1380Globs)
	f.mustGit(t, f.repo, "worktree", "add", "-q", "-b", "feature", f.wt, "main")
	const invoice = "export const INVOICE_B1380 = 'show'\n"
	f.b1380Ignored(t, f.wt, b1380Invoice, invoice)
	f.b1380Request(t, b1380Invoice)

	// review --staged in the user's folder (a linked worktree).
	f.b1379Stage(t, f.wt, "src/c.txt", b1380Need+" C\n")
	code, text := f.call(t, f.wt, "review", "--staged", "--json", "--max", "120")
	if code != 0 || !strings.Contains(text, `"ok":true`) || strings.Contains(text, "needs_file-refused") {
		t.Fatalf("review --staged with a readable ignored file = %d\n%s", code, text)
	}
	f.b1380WantRead(t, "review --staged", b1380Need+" C", invoice)
	if !strings.Contains(text, "note: read git-ignored context file "+b1380Invoice+" sha256:") {
		t.Fatalf("review --staged printed no note naming %s:\n%s", b1380Invoice, text)
	}
	f.mustGit(t, f.wt, "commit", "--no-verify", "-qm", "c")

	// pre-push: the review of an unreviewed commit.
	f.b1379Stage(t, f.wt, "src/b.txt", b1380Need+" B\n")
	f.mustGit(t, f.wt, "commit", "--no-verify", "-qm", "b")
	code, text = f.git(t, f.wt, "push", "origin", "feature")
	if code != 0 || strings.Contains(text, "needs_file-refused") {
		t.Fatalf("push with a readable ignored file = %d\n%s", code, text)
	}
	f.b1380WantRead(t, "pre-push review", b1380Need+" B", invoice)
	if !strings.Contains(text, "note: read git-ignored context file "+b1380Invoice+" sha256:") {
		t.Fatalf("the pre-push review printed no note naming %s:\n%s", b1380Invoice, text)
	}
	if got, want := f.remoteRef(t, "feature"), f.mustGit(t, f.wt, "rev-parse", "HEAD"); got != want {
		t.Fatalf("remote feature = %q, want %q", got, want)
	}
}

func TestB1380ReadableIgnoredRefusals(t *testing.T) {
	t.Run("routes/.env is secret-like", func(t *testing.T) {
		f := b1380Setup(t, b1380Globs)
		wt := f.b1379Worktree(t, "secret")
		const secret = "DB_PASSWORD=B1380-SECRET\n"
		f.b1380Ignored(t, wt, "routes/.env", secret)
		f.b1380Ignored(t, wt, b1380Invoice, "export const INVOICE_E_B1380 = 1\n")
		f.b1380Request(t, "routes/.env", b1380Invoice)
		f.b1379Stage(t, wt, "src/e.txt", b1380Need+" E\n")
		code, text := f.call(t, wt, "review", "--staged", "--json", "--max", "120")
		for _, p := range f.callPackets(t) {
			if strings.Contains(p, "B1380-SECRET") {
				t.Fatalf("the reviewer saw routes/.env (review = %d):\n%s", code, p)
			}
		}
		packets := f.b1379Packets(t, b1380Need+" E")
		if len(packets) != 2 || !strings.Contains(packets[1], "### routes/.env (refused: secret-like path)") || !strings.Contains(packets[1], "INVOICE_E_B1380") {
			t.Fatalf("routes/.env: want the attached round to refuse the secret-like path and attach %s (%d packets, review = %d)\n%s", b1380Invoice, len(packets), code, text)
		}
	})

	t.Run("a symlink or a folder leading outside under a glob", func(t *testing.T) {
		f := b1380Setup(t, b1380Globs)
		wt := f.b1379Worktree(t, "symlink")
		const target = "SYMLINK-TARGET-B1380\n"
		b460Write(t, filepath.Join(wt, ".code-forge", "target.txt"), target)
		if err := os.MkdirAll(filepath.Join(wt, "wayfinder"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(wt, ".code-forge", "target.txt"), filepath.Join(wt, "wayfinder", "index.ts")); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(f.dir, "outside")
		b460Write(t, filepath.Join(outside, "routes.ts"), "OUTSIDE-B1380\n")
		if err := os.Symlink(outside, filepath.Join(wt, "wayfinder", "out")); err != nil {
			t.Fatal(err)
		}
		f.b1380Ignored(t, wt, b1380Invoice, "export const INVOICE_S_B1380 = 1\n")
		f.b1380Request(t, "wayfinder/index.ts", "wayfinder/out/routes.ts", b1380Invoice)
		f.b1379Stage(t, wt, "src/s.txt", b1380Need+" S\n")
		code, text := f.call(t, wt, "review", "--staged", "--json", "--max", "120")
		for _, p := range f.callPackets(t) {
			if strings.Contains(p, "SYMLINK-TARGET-B1380") || strings.Contains(p, "OUTSIDE-B1380") {
				t.Fatalf("the reviewer saw a symlink's target or a file outside the repository (review = %d):\n%s", code, p)
			}
		}
		packets := f.b1379Packets(t, b1380Need+" S")
		if len(packets) != 2 || !strings.Contains(packets[1], "INVOICE_S_B1380") || strings.Contains(text, "note: read git-ignored context file wayfinder/") {
			t.Fatalf("a symlink or outside folder under a glob: want both skipped while %s is attached (%d packets, review = %d)\n%s", b1380Invoice, len(packets), code, text)
		}
	})

	t.Run("globs only in the staged or working config", func(t *testing.T) {
		f := b1380Setup(t, "")
		wt := f.b1379Worktree(t, "staged-config")
		const invoice = "export const INVOICE_STAGED_B1380 = 1\n"
		f.b1380Ignored(t, wt, b1380Invoice, invoice)
		f.b1380Request(t, b1380Invoice)
		cfg, err := os.ReadFile(filepath.Join(wt, ".code-forge.yml"))
		if err != nil {
			t.Fatal(err)
		}
		f.b1379Stage(t, wt, ".code-forge.yml", string(cfg)+b1380Globs)
		f.b1379Stage(t, wt, "src/w.txt", b1380Need+" W\n")
		code, text := f.call(t, wt, "review", "--staged", "--json", "--max", "120")
		for _, p := range f.callPackets(t) {
			if strings.Contains(p, "INVOICE_STAGED_B1380") {
				t.Fatalf("a staged-only readable_ignored let the reviewer read the ignored file (review = %d):\n%s", code, p)
			}
		}
		// B1384: HEAD's copy has no readable_ignored, so the ignored file is
		// not attached; the reviewer gets the does-not-exist reply instead
		// and the review goes on without the file.
		packets := f.b1379Packets(t, b1380Need+" W")
		if len(packets) != 2 || strings.Contains(text, "note: read git-ignored context file") {
			t.Fatalf("a staged-only readable_ignored: want two reviewer packets (the ask and the does-not-exist reply) and no ignored-file note, got %d packets, review = %d\n%s", len(packets), code, text)
		}
		if strings.Contains(packets[1], "(git-ignored, context only") || strings.Contains(packets[1], "INVOICE_STAGED_B1380") {
			t.Fatalf("a staged-only readable_ignored attached the ignored file in the reply packet:\n%s", packets[1])
		}
		reply := "## needs_file path does not exist\n- \"" + b1380Invoice + "\": this path does not exist"
		if !strings.Contains(packets[1], reply) {
			t.Fatalf("the reply packet lacks the does-not-exist reply for %s:\n%s", b1380Invoice, packets[1])
		}
		if code != 0 || !strings.Contains(text, `"ok":true`) || strings.Contains(text, "needs_file-refused") {
			t.Fatalf("a staged-only readable_ignored: the review must go on without the file and pass (review = %d):\n%s", code, text)
		}
	})
}

func TestB1380ReadableIgnoredCacheKey(t *testing.T) {
	t.Run("a changed ignored file is a new review", func(t *testing.T) {
		f := b1380Setup(t, b1380Globs)
		wt := f.b1379Worktree(t, "cache")
		f.b1380Ignored(t, wt, b1380Invoice, "export const V = 'one-B1380'\n")
		f.b1380Request(t, b1380Invoice)
		const marker = b1380Need + " K"
		f.b1379Stage(t, wt, "src/k.txt", marker+"\n")
		review := func(step string) {
			t.Helper()
			if code, text := f.call(t, wt, "review", "--staged", "--json", "--max", "120"); code != 0 || !strings.Contains(text, `"ok":true`) {
				t.Fatalf("%s: review --staged = %d\n%s", step, code, text)
			}
		}
		review("first")
		if n := len(f.b1379Packets(t, marker)); n != 2 {
			t.Fatalf("first review: packets with the marker = %d, want 2", n)
		}
		review("same bytes")
		if n := len(f.b1379Packets(t, marker)); n != 2 {
			t.Fatalf("same staged and ignored bytes: packets = %d, want still 2 (the pass reused)", n)
		}
		f.b1380Ignored(t, wt, b1380Invoice, "export const V = 'two-B1380'\n")
		review("changed ignored file")
		packets := f.b1379Packets(t, marker)
		if len(packets) != 4 {
			t.Fatalf("after the ignored file changed: packets = %d, want 4 (no cached approval reused)", len(packets))
		}
		if !strings.Contains(packets[3], "two-B1380") {
			t.Fatalf("the new review did not read the changed file:\n%s", packets[3])
		}
	})

	t.Run("without the key nothing changes", func(t *testing.T) {
		f := b1380Setup(t, "")
		wt := f.b1379Worktree(t, "plain")
		f.b1380Ignored(t, wt, b1380Invoice, "export const V = 'one'\n")
		const marker = "PLAIN-B1380"
		f.b1379Stage(t, wt, "src/p.txt", marker+"\n")
		for _, step := range []string{"first", "same bytes", "ignored file changed"} {
			if step == "ignored file changed" {
				f.b1380Ignored(t, wt, b1380Invoice, "export const V = 'two'\n")
			}
			if code, text := f.call(t, wt, "review", "--staged", "--json", "--max", "120"); code != 0 || !strings.Contains(text, `"ok":true`) {
				t.Fatalf("%s: review --staged = %d\n%s", step, code, text)
			}
			if n := len(f.b1379Packets(t, marker)); n != 1 {
				t.Fatalf("%s: packets with the marker = %d, want 1 (an ignored file outside readable_ignored is not part of the key)", step, n)
			}
		}
	})
}
