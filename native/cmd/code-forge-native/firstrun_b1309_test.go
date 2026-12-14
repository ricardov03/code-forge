package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func b1309Write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func b1309Git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func b1309Fixture(t *testing.T) (string, string) {
	t.Helper()
	home, root, pkg := t.TempDir(), t.TempDir(), t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("CODE_FORGE_HOOK", "")
	oldRoot := upgradePackageRoot
	upgradePackageRoot = func() (string, bool) { return pkg, true }
	oldRoute, hadRoute := routes["b1309-probe"]
	routes["b1309-probe"] = func([]string) int { fmt.Fprintln(os.Stdout, `{"ok":true}`); return 0 }
	t.Cleanup(func() {
		upgradePackageRoot = oldRoot
		if hadRoute {
			routes["b1309-probe"] = oldRoute
		} else {
			delete(routes, "b1309-probe")
		}
	})
	b1309Git(t, root, "init", "-q")
	b1309Write(t, filepath.Join(root, ".code-forge.yml"), b791Fixed)
	b1309Write(t, filepath.Join(pkg, "CHANGELOG.md"), "## [Unreleased]\n- future\n## [1.5.0]\n- Use `code-forge doctor --quick`.\n## [1.4.0]\n- old\n")
	b1324ReleaseVersion(t, root, "1.5.0")
	return root, home
}

func b1309Stamp(t *testing.T, root, v, previous string) {
	t.Helper()
	b1309Write(t, filepath.Join(root, ".code-forge", "last-version.json"), fmt.Sprintf(`{"version":%q,"previous":%q,"at":"2026-12-01T00:00:00Z"}`, v, previous))
}

func b1309Read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func b1309Probe(t *testing.T) string {
	t.Helper()
	code, out, stderr := runCaptured(t, "b1309-probe", "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("verb exit=%d stdout=%q", code, out)
	}
	return stderr
}

func TestB1309NoticeOnce(t *testing.T) {
	root, home := b1309Fixture(t)
	b1309Stamp(t, root, "1.4.0", "")
	b1309Stamp(t, home, "1.4.0", "1.3.0")
	path := filepath.Join(root, ".code-forge", "whats-new.md")
	want := "code-forge updated 1.4.0 → 1.5.0: read " + path + "\n" + filepath.Join(root, ".code-forge.yml") + ": config ok\n"
	if got := b1309Probe(t); got != want {
		t.Fatalf("first command notice=%q, want exactly %q", got, want)
	}
	digest := b1309Read(t, path)
	if !strings.HasPrefix(digest, "# what's new in code-forge 1.4.0 → 1.5.0\n") || !strings.Contains(digest, "doctor --quick") || strings.Contains(digest, "future") {
		t.Fatalf("digest=%q", digest)
	}
	stampPath := filepath.Join(root, ".code-forge", "last-version.json")
	before := b1309Read(t, stampPath)
	var stamp struct{ Version, At string }
	if json.Unmarshal([]byte(before), &stamp) != nil || stamp.Version != version {
		t.Fatalf("stamp=%q", before)
	}
	if _, err := time.Parse(time.RFC3339, stamp.At); err != nil {
		t.Fatal(err)
	}
	if got := b1309Probe(t); got != "" {
		t.Fatalf("second notice=%q", got)
	}
	if got := b1309Read(t, stampPath); got != before {
		t.Fatal("same-version command rewrote stamp")
	}

	// Measure the added check on the fast path (brief rule 4: <20ms). Git must
	// not be spawned just to discover an ordinary checkout's unchanged stamp.
	fakeBin := t.TempDir()
	marker := filepath.Join(fakeBin, "b1309-git-called")
	t.Setenv("B1309_GIT_MARKER", marker)
	b1309Write(t, filepath.Join(fakeBin, "git"), "#!/bin/sh\nprintf x >> \"$B1309_GIT_MARKER\"\nexit 99\n")
	if err := os.Chmod(filepath.Join(fakeBin, "git"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)
	started := time.Now()
	for i := 0; i < 100; i++ {
		firstRunNotice([]string{"b1309-probe"}, io.Discard)
	}
	overhead := time.Since(started) / 100
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("fast path spawned git: %v", err)
	}
	t.Logf("same-version check overhead=%s (<20ms)", overhead)
	if overhead >= 20*time.Millisecond {
		t.Fatalf("same-version check adds %s, limit 20ms", overhead)
	}
	global := b1309Read(t, filepath.Join(home, ".code-forge", "last-version.json"))
	var g struct{ Version, Previous string }
	_ = json.Unmarshal([]byte(global), &g)
	if g.Version != version || g.Previous != "1.4.0" {
		t.Fatalf("global=%s", global)
	}
	for _, tc := range []struct{ global, previous, want string }{
		{"1.4.0", "", "1.4.0"}, {"1.5.0", "1.4.0", "1.4.0"}, {"1.5.0", "", "unknown"},
	} {
		if err := os.Remove(stampPath); err != nil {
			t.Fatal(err)
		}
		b1309Stamp(t, home, tc.global, tc.previous)
		want := "code-forge updated " + tc.want + " → 1.5.0: read " + path + "\n" + filepath.Join(root, ".code-forge.yml") + ": config ok\n"
		if got := b1309Probe(t); got != want {
			t.Fatalf("fallback notice=%q want=%q", got, want)
		}
	}
}

func TestB1309NoticeOnceParallel(t *testing.T) {
	if os.Getenv("B1309_CHILD") != "" {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		b1324ReleaseVersion(t, cwd, "1.5.0")
		upgradePackageRoot = func() (string, bool) { return os.Getenv("B1309_PACKAGE"), true }
		routes["b1309-probe"] = func([]string) int { return 0 }
		_, _ = io.ReadAll(os.Stdin)
		code, err := run([]string{"b1309-probe"})
		if err != nil || code != 0 {
			t.Fatalf("child exit=%d err=%v", code, err)
		}
		return
	}
	root, _ := b1309Fixture(t)
	b1309Stamp(t, root, "1.4.0", "")
	pkg, _ := upgradePackageRoot()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var commands []*exec.Cmd
	var gates []io.WriteCloser
	var outputs [2]bytes.Buffer
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestB1309NoticeOnceParallel$")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "B1309_CHILD=1", "B1309_PACKAGE="+pkg)
		cmd.Stderr = &outputs[i]
		// The helper route is installed here too because child init does not run the fixture.
		gate, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		defer cmd.Process.Kill()
		commands = append(commands, cmd)
		gates = append(gates, gate)
	}
	for _, gate := range gates {
		_ = gate.Close()
	}
	for _, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("child: %v; stderr=%s%s", err, &outputs[0], &outputs[1])
		}
	}
	want := "code-forge updated 1.4.0 → 1.5.0: read " + filepath.Join(root, ".code-forge", "whats-new.md") + "\n" + filepath.Join(root, ".code-forge.yml") + ": config ok\n"
	if got := outputs[0].String() + outputs[1].String(); got != want {
		t.Fatalf("parallel notice=%q, want exactly one %q", got, want)
	}
}

func TestB1309WorktreeSharesStamp(t *testing.T) {
	root, _ := b1309Fixture(t)
	b1309Stamp(t, root, "1.4.0", "")
	b1309Git(t, root, "add", ".code-forge.yml")
	b1309Git(t, root, "-c", "user.name=B1309", "-c", "user.email=b1309@example.invalid", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "fixture")
	wt := filepath.Join(t.TempDir(), "b1309-worktree")
	b1309Git(t, root, "worktree", "add", "--detach", wt)
	if err := os.Chdir(wt); err != nil {
		t.Fatal(err)
	}
	want := "code-forge updated 1.4.0 → 1.5.0: read " + filepath.Join(root, ".code-forge", "whats-new.md") + "\n" + filepath.Join(root, ".code-forge.yml") + ": config ok\n"
	if got := b1309Probe(t); got != want {
		t.Fatalf("worktree notice=%q want=%q", got, want)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	if got := b1309Probe(t); got != "" {
		t.Fatalf("main repeated notice=%q", got)
	}
	if _, err := os.Stat(filepath.Join(wt, ".code-forge", "last-version.json")); !os.IsNotExist(err) {
		t.Fatalf("worktree got its own stamp: %v", err)
	}
}

func TestB1309SkippedVerbs(t *testing.T) {
	root, home := b1309Fixture(t)
	b1309Stamp(t, root, "1.4.0", "")
	b1309Stamp(t, home, "1.4.0", "")
	projectPath := filepath.Join(root, ".code-forge", "last-version.json")
	globalPath := filepath.Join(home, ".code-forge", "last-version.json")
	projectBefore, globalBefore := b1309Read(t, projectPath), b1309Read(t, globalPath)

	// Isolate skip behaviour from the verbs' own side effects and restore even
	// when a captured command fails.
	savedHook, hadHook := routes["hook"]
	savedReview, hadReview := routes["review"]
	routes["hook"] = func([]string) int { return 0 }
	routes["review"] = routes["hook"]
	t.Cleanup(func() {
		if hadHook {
			routes["hook"] = savedHook
		} else {
			delete(routes, "hook")
		}
		if hadReview {
			routes["review"] = savedReview
		} else {
			delete(routes, "review")
		}
	})
	for _, args := range [][]string{nil, {"internal", "version"}, {"help"}, {"--help"}, {"-h"}, {"version"}, {"--version"}, {"-v"}, {"b1309-probe", "--help"}, {"hook", "check-changelog"}, {"hook", "pre-commit"}, {"hook", "pre-push"}, {"review", "--staged"}} {
		_, _, stderr := runCaptured(t, args...)
		if strings.Contains(stderr, "code-forge updated") {
			t.Fatalf("%v printed notice %q", args, stderr)
		}
		if b1309Read(t, projectPath) != projectBefore || b1309Read(t, globalPath) != globalBefore {
			t.Fatalf("%v changed stamp", args)
		}
	}
	version = "dev"
	if got := b1309Probe(t); got != "" {
		t.Fatalf("dev notice=%q", got)
	}
	b1324ReleaseVersion(t, root, "1.5.0")
	t.Setenv("CODE_FORGE_HOOK", "1")
	if got := b1309Probe(t); got != "" {
		t.Fatalf("hook env notice=%q", got)
	}
	if b1309Read(t, projectPath) != projectBefore || b1309Read(t, globalPath) != globalBefore {
		t.Fatal("dev or hook env changed stamp")
	}
	t.Setenv("CODE_FORGE_HOOK", "")
	if got := b1309Probe(t); !strings.Contains(got, "code-forge updated") {
		t.Fatalf("JSON command notice=%q", got)
	}
}

func TestB1309DowngradeAndNoProject(t *testing.T) {
	for _, project := range []bool{true, false} {
		t.Run(fmt.Sprint(project), func(t *testing.T) {
			root, home := b1309Fixture(t)
			target := root
			if !project {
				target = home
				if err := os.Chdir(t.TempDir()); err != nil {
					t.Fatal(err)
				}
			}
			b1309Stamp(t, target, "1.10.0", "")
			if got := b1309Probe(t); got != "code-forge downgraded 1.10.0 → 1.5.0\n" {
				t.Fatalf("downgrade=%q", got)
			}
			if _, err := os.Stat(filepath.Join(target, ".code-forge", "whats-new.md")); !os.IsNotExist(err) {
				t.Fatalf("downgrade wrote digest: %v", err)
			}
			if got := b1309Probe(t); got != "" {
				t.Fatalf("repeat downgrade=%q", got)
			}
			if !project {
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				b1324ReleaseVersion(t, cwd, "1.6.0")
				if got := b1309Probe(t); got != "code-forge updated 1.5.0 → 1.6.0\n" {
					t.Fatalf("global upgrade=%q", got)
				}
				if _, err := os.Stat(filepath.Join(home, ".code-forge", "whats-new.md")); !os.IsNotExist(err) {
					t.Fatalf("global wrote digest: %v", err)
				}
				if err := os.Remove(filepath.Join(home, ".code-forge", "last-version.json")); err != nil {
					t.Fatal(err)
				}
				if got := b1309Probe(t); got != "" {
					t.Fatalf("first global run=%q", got)
				}
				_ = b1309Read(t, filepath.Join(home, ".code-forge", "last-version.json"))
			}
		})
	}
}

func TestB1309InitAndSteps(t *testing.T) {
	root, home := b1309Fixture(t)
	path := filepath.Join(root, ".code-forge", "last-version.json")
	configFile := filepath.Join(root, ".code-forge.yml")
	if err := os.Remove(configFile); err != nil {
		t.Fatal(err)
	}
	b1309Stamp(t, home, "1.4.0", "")
	oldInit := routes["init"]
	routes["init"] = func([]string) int {
		return initSetupRun(initSetupResult{writeConfig: true, configFile: configFile, configText: "project:\n  slug: b1309\n", home: home, engine: "solo", jsonMode: true})(os.Stdout, os.Stderr)
	}
	t.Cleanup(func() { routes["init"] = oldInit })
	code, out, stderr := runCaptured(t, "init", "--json")
	if code != 0 || !json.Valid([]byte(out)) || stderr != "" {
		t.Fatalf("init exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("init did not create the current-version stamp: %v", readErr)
	}
	var stamp struct{ Version string }
	if err := json.Unmarshal(data, &stamp); err != nil || stamp.Version != version {
		t.Fatalf("init stamp=%+v err=%v", stamp, err)
	}
	if got := b1309Probe(t); got != "" {
		t.Fatalf("new project notice=%q", got)
	}
	oldSteps := firstRunSteps
	t.Cleanup(func() { firstRunSteps = oldSteps })
	calls := 0
	firstRunSteps = []firstRunStep{func(ctx firstRunCtx) []string {
		calls++
		if ctx.ProjectRoot != root || ctx.From != "1.4.0" || ctx.To != "1.5.0" || ctx.Stderr == nil {
			t.Errorf("step context=%+v", ctx)
		}
		return []string{"maintenance checked"}
	}}
	b1309Stamp(t, root, "1.4.0", "")
	if got := b1309Probe(t); !strings.HasSuffix(got, "\nmaintenance checked\n") || calls != 1 {
		t.Fatalf("steps=%d stderr=%q", calls, got)
	}
	if got := b1309Probe(t); got != "" || calls != 1 {
		t.Fatalf("repeat steps=%d stderr=%q", calls, got)
	}

	b1309Stamp(t, root, "1.10.0", "")
	if got := b1309Probe(t); got != "code-forge downgraded 1.10.0 → 1.5.0\n" || calls != 1 {
		t.Fatalf("downgrade steps=%d stderr=%q", calls, got)
	}
	outside := t.TempDir()
	if err := os.Chdir(outside); err != nil {
		t.Fatal(err)
	}
	b1309Stamp(t, home, "1.4.0", "")
	if got := b1309Probe(t); got != "code-forge updated 1.4.0 → 1.5.0\n" || calls != 1 {
		t.Fatalf("global steps=%d stderr=%q", calls, got)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	b1309Write(t, path, "{invalid json")
	if got := b1309Probe(t); got != "" || calls != 1 {
		t.Fatalf("I/O failure changed verb: steps=%d stderr=%q", calls, got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if got := b1309Probe(t); got != "" {
		t.Fatalf("unreadable stamp notice=%q", got)
	}
}
