package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1322AssertNoHomeCache(t *testing.T, home string) {
	t.Helper()
	if err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "go-build" {
			t.Errorf("fixture HOME created a Go build cache: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestB1322GoProofUsesHostBuildCache(t *testing.T) {
	t.Setenv("GOCACHE", "") // The red must remain visible when gates preset it.
	started := time.Now()
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		b462Write(t, filepath.Join(repo, "go.mod"), []byte("module fixture\n\ngo 1.22\n"), 0600)
		b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package value\nfunc Value() int { return 0 }\n"), 0600)
		b827Commit(t, repo, "base")
		b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package value\nfunc Value() int { return 1 }\n"), 0600)
		b462Write(t, filepath.Join(repo, "lib/value_test.go"), []byte("package value\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value() != 1 { t.Fatal(\"value\") } }\n"), 0600)
	})
	code, out, errs := b827Call(t, home, repo, b827Args("lib/value_test.go")...)
	var result struct{ Proven bool }
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || !result.Proven {
		t.Fatalf("proof = %d %s %s", code, out, errs)
	}
	b1322AssertNoHomeCache(t, home)
	t.Logf("Go proof took %.3f seconds", time.Since(started).Seconds())
}

func TestB1322LaneFixtureUsesHostBuildCache(t *testing.T) {
	t.Setenv("GOCACHE", "")
	started := time.Now()
	f, _, _ := b1010bLane(t)
	// Run the fixture's Go gate by name: TestUnrelated deliberately fails.
	gate := testexec.Slow(t, "go", "test", ".", "-run", "^TestLaneFeature$", "-count=1")
	gate.Dir = f.repo
	if out, err := gate.CombinedOutput(); err != nil {
		t.Fatalf("lane Go gate: %v %s", err, out)
	}
	code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-lane", "--json")
	if code != 0 || !strings.Contains(out, `"ready":true`) {
		t.Fatalf("ready = %d %s %s", code, out, errs)
	}
	b1322AssertNoHomeCache(t, f.home)
	t.Logf("lane ready took %.3f seconds", time.Since(started).Seconds())
}

func TestB1322ExplicitGoCacheWins(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("GOCACHE", cache)
	b1010bLane(t)
	if got := os.Getenv("GOCACHE"); got != cache {
		t.Fatalf("GOCACHE = %q, want explicit %q", got, cache)
	}
}

func TestB1322DamagedBinaryCopyStaysPrivate(t *testing.T) {
	first, second := b553Binary(t), b553Binary(t)
	before := b1010bRead(t, second)
	if err := os.WriteFile(first, []byte("damaged private copy"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, binary := range []string{second, b553Binary(t)} {
		if !bytes.Equal(before, b1010bRead(t, binary)) {
			t.Fatalf("damaging %s changed %s", first, binary)
		}
		if out, err := testexec.Slow(t, binary, "--version").CombinedOutput(); err != nil {
			t.Fatalf("private binary --version: %v %s", err, out)
		}
	}
}

func TestB1322BinaryBuildIgnoresFixtureHome(t *testing.T) {
	// Preserve the process-wide build for later tests, but exercise a fresh build.
	b511BuildNative(t)
	oldPath, oldErr := b511Build.path, b511Build.err
	b511Build.once = sync.Once{}
	b511Build.path, b511Build.err = "", ""
	t.Cleanup(func() {
		b511Build.path, b511Build.err = oldPath, oldErr
		b511Build.once = sync.Once{}
		b511Build.once.Do(func() {})
	})
	t.Setenv("GOCACHE", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	started := time.Now()
	b511BuildNative(t)
	// --version needs the package layout; run a private copy of the fresh build.
	bin := b553Binary(t)
	if out, err := testexec.Slow(t, bin, "--version").CombinedOutput(); err != nil {
		t.Fatalf("fresh binary --version: %v %s", err, out)
	}
	b1322AssertNoHomeCache(t, home)
	t.Logf("fresh binary build took %.3f seconds", time.Since(started).Seconds())
}

func TestB1322HelpSandboxUsesPrivateBinaryCopy(t *testing.T) {
	shared := b511BuildNative(t)
	t.Setenv("GOCACHE", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	started := time.Now()
	s := helpRefNewSandbox(t)
	if out, err := testexec.Slow(t, s.bin, "--version").CombinedOutput(); err != nil {
		t.Fatalf("sandbox binary --version: %v %s", err, out)
	}
	privateInfo, err := os.Lstat(s.bin)
	if err != nil {
		t.Fatal(err)
	}
	sharedInfo, err := os.Stat(shared)
	if err != nil {
		t.Fatal(err)
	}
	if !privateInfo.Mode().IsRegular() || os.SameFile(privateInfo, sharedInfo) {
		t.Fatalf("sandbox binary must be a private regular file: %s", privateInfo.Mode())
	}
	if !bytes.Equal(b1010bRead(t, s.bin), b1010bRead(t, shared)) {
		t.Fatal("sandbox binary differs from the shared build")
	}
	b1322AssertNoHomeCache(t, home)
	t.Logf("help sandbox took %.3f seconds", time.Since(started).Seconds())
}

func TestB1322BaselineFlowUsesHostBuildCache(t *testing.T) {
	data, err := os.ReadFile("testdata/b1031/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	if b1031SHA(data) != b1031SetSHA {
		t.Fatal("frozen baseline task set changed")
	}
	var set struct{ Tasks []b1031Task }
	if err := json.Unmarshal(data, &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Tasks) == 0 {
		t.Fatal("frozen baseline has no tasks")
	}
	// T03 has the smallest combined before/after/hidden-test source.
	task := set.Tasks[0]
	for _, candidate := range set.Tasks[1:] {
		if len(candidate.Before+candidate.After+candidate.HiddenTest) < len(task.Before+task.After+task.HiddenTest) {
			task = candidate
		}
	}
	bin := os.Getenv("CODE_FORGE_BASELINE_BINARY")
	if bin == "" {
		bin = b553Binary(t)
	}
	bin, err = filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCACHE", "")
	// Every TempDir of this test, including b1031Flow's root, is a sibling.
	tree, err := filepath.EvalSymlinks(filepath.Dir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	b1031Flow(t, bin, task)
	sawFlowHome := false
	if err := filepath.WalkDir(tree, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "home" {
			// The sibling repo identifies this as the flow's HOME.
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), "repo", "task_test.go")); err == nil {
				sawFlowHome = true
			}
		}
		if entry.IsDir() && entry.Name() == "go-build" {
			t.Errorf("baseline flow created a Go build cache in its temp tree: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !sawFlowHome {
		t.Fatal("cache walk did not visit the baseline flow HOME")
	}
	t.Logf("baseline flow %s took %.3f seconds", task.ID, time.Since(started).Seconds())
}
