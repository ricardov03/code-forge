package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Use the existing reviewer and packet log, routing only C to its finding
// response. The ledger is cleared between runs so only the per-file cache
// can account for an omitted reviewer call.
func b1369Setup(t *testing.T) b1234Fix {
	t.Helper()
	f := b1234Setup(t)
	f.env = append(f.env, "GOMAXPROCS=2")
	findings := filepath.Join(f.bin, "b1369-findings")
	b460Write(t, filepath.Join(findings, "mode"), "findings\n")
	b460Write(t, filepath.Join(findings, "claude"), strings.ReplaceAll(b553Claude, "src/a.txt", "src/c.txt"))
	if err := os.Chmod(filepath.Join(findings, "claude"), 0700); err != nil {
		t.Fatal(err)
	}
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nout=$(mktemp '"+f.calls+"/call.XXXXXX')\nprintf '%s' \"$in\" > \"$out\"\ncase \"$in\" in\n*B1369-FINDING*) printf '%s' \"$in\" | '"+findings+"/claude' ;;\n*) printf '%s' \"$in\" | '"+filepath.Join(f.bin, "approved-reviewer")+"' ;;\nesac\n")
	f.stage(t, "src/a.txt", b1234Staged)
	f.stage(t, "src/b.txt", "one\ntwo\n")
	f.stage(t, "src/c.txt", "hello\nB1369-FINDING\nthree\n")
	return f
}

func b1369Receipt(t *testing.T, f b1234Fix, want bool) {
	t.Helper()
	parent := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	tree := f.mustGit(t, f.repo, "write-tree")
	// Verify the signature using the fixture HOME, never the user's signer.
	t.Setenv("HOME", f.home)
	if got := hookReceiptValid(f.repo, parent, tree); got != want {
		t.Fatalf("signed receipt for parent=%s tree=%s valid=%v, want %v", parent, tree, got, want)
	}
	path, err := hookReceiptPath(f.repo, parent, tree)
	if err != nil {
		t.Fatal(err)
	}
	if !want {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("failed review left receipt %s: %v", path, err)
		}
	}
}

func b1369Calls(t *testing.T, f b1234Fix, a, b, c int) {
	t.Helper()
	for file, want := range map[string]int{"src/a.txt": a, "src/b.txt": b, "src/c.txt": c} {
		if got := f.reviewed(t, file); got != want {
			t.Errorf("%s reviewer calls=%d, want exactly %d", file, got, want)
		}
	}
}

func TestB1369PartialReviewKeepsApprovedFiles(t *testing.T) {
	t.Run("finding and changed bytes", func(t *testing.T) {
		f := b1369Setup(t)
		if code, text := f.staged(t, f.repo); code == 0 || !strings.Contains(text, `"result":"findings"`) {
			t.Fatalf("C's finding must refuse the staged review: exit=%d\n%s", code, text)
		}
		b1369Receipt(t, f, false)
		b1369Calls(t, f, 1, 1, 1)
		f.stage(t, "src/c.txt", "hello\nB1369-FIXED\nthree\n")
		f.pass(t)
		b1369Calls(t, f, 1, 1, 2)
		b1369Receipt(t, f, true)
		f.stage(t, "src/a.txt", b1234Staged+"changed approved bytes\n")
		f.pass(t)
		b1369Calls(t, f, 2, 1, 2)
		b1369Receipt(t, f, true)
	})

	t.Run("timeout during cleanup", func(t *testing.T) {
		f := b1369Setup(t)
		f.stage(t, "src/c.txt", "hello\nB1369-FIXED\nthree\n")
		// A completed review has printed its summary before cleanup. Keep
		// the child blocked opening a FIFO until the staged wrapper's own
		// --max deadline sends SIGTERM. No worker or sleep child is needed.
		fifo := filepath.Join(f.dir, "b1369-cleanup")
		if err := syscall.Mkfifo(fifo, 0600); err != nil {
			t.Fatal(err)
		}
		wrapper := filepath.Join(f.bin, "b1369-cleanup-child")
		body := `{"ok":false,"files":[{"file":"src/a.txt","result":"approved","reason":null,"findings":[]},{"file":"src/b.txt","result":"approved","reason":null,"findings":[]},{"file":"src/c.txt","result":"stopped","reason":"timeout","findings":[]}]}`
		b460Write(t, wrapper, "#!/bin/sh\nprintf '%s\\n' '"+body+"'\nread pending < '"+fifo+"'\n")
		if err := os.Chmod(wrapper, 0700); err != nil {
			t.Fatal(err)
		}
		binary := f.binary
		f.binary = wrapper
		code, text := b1369InProcess(t, f, "1")
		f.binary = binary
		if code == 0 || !strings.Contains(text, "timeout; commit refused") {
			t.Fatalf("cleanup deadline must refuse: exit=%d\n%s", code, text)
		}
		b1369Receipt(t, f, false)
		f.pass(t)
		b1369Calls(t, f, 0, 0, 1)
		b1369Receipt(t, f, true)
	})

	t.Run("uncertain outcomes stay pending", func(t *testing.T) {
		f := b1369Setup(t)
		wrapper := filepath.Join(f.bin, "b1369-uncertain-child")
		// Even a contradictory 'approved' label cannot hide findings, a
		// stop reason, or a second outcome for the same file.
		body := `{"ok":false,"files":[{"file":"src/a.txt","result":"approved","reason":null,"findings":[{"id":"unresolved"}]},{"file":"src/b.txt","result":"approved","reason":"timeout","findings":[]},{"file":"src/c.txt","result":"approved","reason":null,"findings":[]},{"file":"src/c.txt","result":"stopped","reason":"timeout","findings":[]}]}`
		b460Write(t, wrapper, "#!/bin/sh\nprintf '%s\\n' '"+body+"'\nexit 1\n")
		if err := os.Chmod(wrapper, 0700); err != nil {
			t.Fatal(err)
		}
		binary := f.binary
		f.binary = wrapper
		code, text := b1369InProcess(t, f, "30")
		f.binary = binary
		if code == 0 {
			t.Fatalf("uncertain review passed: %s", text)
		}
		b1369Receipt(t, f, false)
		if entries := f.cacheEntries(t); len(entries) != 0 {
			t.Fatalf("uncertain outcomes cached %d passes, want 0", len(entries))
		}
		f.stage(t, "src/c.txt", "hello\nB1369-FIXED\nthree\n")
		f.pass(t)
		b1369Calls(t, f, 1, 1, 1)
	})

	t.Run("excluded files never seed passes", func(t *testing.T) {
		f := b1369Setup(t)
		f.stage(t, "src/c.txt", "hello\nB1369-FIXED\nthree\n")
		f.stage(t, "go.sum", "example.com/x v1.0.0 h1:abc=\n")
		f.pass(t)
		if entries := f.cacheEntries(t); len(entries) != 3 {
			t.Fatalf("3 approved files plus excluded go.sum cached %d passes, want exactly 3", len(entries))
		}
		b1369Calls(t, f, 1, 1, 1)
		if calls := f.reviewed(t, "go.sum"); calls != 0 {
			t.Fatalf("excluded go.sum reviewer calls=%d, want 0", calls)
		}
	})
}

// Run only the staged parent in process, with a controlled review child.
func b1369InProcess(t *testing.T, f b1234Fix, max string) (int, string) {
	t.Helper()
	for _, kv := range f.env {
		key, value, _ := strings.Cut(kv, "=")
		t.Setenv(key, value)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(f.repo); err != nil {
		t.Fatal(err)
	}
	oldSelf, oldOut, oldErr := rvfSelf, safeStdout, safeStderr
	var out strings.Builder
	rvfSelf = func() (string, error) { return f.binary, nil }
	safeStdout, safeStderr = &out, &out
	defer func() {
		rvfSelf, safeStdout, safeStderr = oldSelf, oldOut, oldErr
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
	}()
	code := runReviewStaged(cliParsed{values: map[string]string{"max": max}, booleans: map[string]bool{"json": true}})
	return code, out.String()
}

func TestB1369PrePushReusesPartialPasses(t *testing.T) {
	f := b1369Setup(t)
	if code, text := f.staged(t, f.repo); code == 0 {
		t.Fatalf("C's finding passed: %s", text)
	}
	b1369Receipt(t, f, false)
	f.stage(t, "src/c.txt", "hello\nB1369-FIXED\nthree\n")
	parent := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	f.mustGit(t, f.repo, "commit", "-qm", "B1369 fixture")
	commit := hookPushCommit{sha: f.mustGit(t, f.repo, "rev-parse", "HEAD"), parent: parent, tree: f.mustGit(t, f.repo, "rev-parse", "HEAD^{tree}")}
	for _, kv := range f.env {
		key, value, _ := strings.Cut(kv, "=")
		t.Setenv(key, value)
	}
	oldSelf := rvfSelf
	rvfSelf = func() (string, error) { return f.binary, nil }
	t.Cleanup(func() { rvfSelf = oldSelf })
	if text, err := hookPushReview(f.repo, commit, 60); err != nil {
		t.Fatalf("pre-push snapshot review: %v\n%s", err, text)
	}
	b1369Calls(t, f, 1, 1, 2)
	if !hookReceiptValid(f.repo, parent, commit.tree) {
		t.Fatalf("pre-push left no verifying receipt for parent=%s tree=%s", parent, commit.tree)
	}
}
