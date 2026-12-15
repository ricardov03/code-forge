package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1330ChildLeavesNoB753Folder(t *testing.T) {
	if os.Getenv("B1330_TMPDIR_CHILD") == "1" {
		// Match CLI children that exit before b753Main can clean up.
		os.Exit(0)
	}

	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	pattern := filepath.Join(dir, "cf-b753-test-*")
	before, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool, len(before))
	for _, name := range before {
		known[filepath.Base(name)] = true
	}
	cmd := testexec.Command(t, os.Args[0], "-test.run=^TestB1330ChildLeavesNoB753Folder$")
	cmd.Env = append(reviewWaitTestEnv(t.TempDir()), "B1330_TMPDIR_CHILD=1")
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v: %s", err, out)
	}
	after, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	var added []string
	for _, name := range after {
		if !known[filepath.Base(name)] {
			added = append(added, filepath.Base(name))
		}
	}
	t.Logf("cf-b753-test folders: before=%d after=%d new=%d", len(before), len(after), len(added))
	if len(added) != 0 {
		t.Fatalf("child left %d new cf-b753-test folders, want 0: %v", len(added), added)
	}
}
