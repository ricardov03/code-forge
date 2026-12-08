package main

import (
	"github.com/ricardov03/code-forge/native/worker"

	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/diskguard"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/testexec"
	"github.com/ricardov03/code-forge/native/testslot"
)

// B553: `code-forge review` with a file to review runs the whole flow in Go
// (run start → block open → review-file → review-file --wait → block stop →
// run end) with a fake claude on PATH, a temp HOME, a temp
// CODE_FORGE_TMP_ROOT and CODE_FORGE_NODE naming no program, so a hand-over
// anywhere (this verb or one of its children) fails the test. When node is
// on PATH each case also runs through Node (CODE_FORGE_NATIVE=0) on a twin
// fixture and the two must match.
//
// Masks (the only ones): run ids `r-<yyyymmdd>-<hhmmss>-<hex>` and block ids
// `R-<yyyymmdd>-<hhmmss>-<hex>` (a time and random bytes). Commits carry a
// fixed date, so the base sha is compared as is.

var (
	b553RunRe   = regexp.MustCompile(`r-[0-9]{8}-[0-9]{6}-[0-9a-f]+`)
	b553BlockRe = regexp.MustCompile(`R-[0-9]{8}-[0-9]{6}-[0-9a-f]{4}`)
)

func b553Mask(s string) string {
	return b553BlockRe.ReplaceAllString(b553RunRe.ReplaceAllString(s, "<RUN>"), "<BLOCK>")
}

const b553Claude = `#!/bin/sh
in=$(cat)
heads=$(printf '%s\n' "$in" | grep -E '^@@ -[0-9]+(,[0-9]+)? \+[0-9]+(,[0-9]+)? @@' | sed -E 's/^(@@ -[0-9,]+ \+[0-9,]+ @@).*/\1/' | awk '!s[$0]++' | sed 's/.*/"&"/' | paste -sd, -)
case $(cat "$(dirname "$0")/mode") in
approve) printf '%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":true,"summary":"fake review","reviewed_hunks":['"$heads"'],"findings":[]},"usage":{"input_tokens":1000,"output_tokens":300}}' ;;
findings) printf '%s' '{"type":"result","is_error":false,"result":"done","structured_output":{"passed":false,"summary":"fake review","reviewed_hunks":['"$heads"'],"findings":[{"id":"F1","file":"src/a.txt","line_start":2,"line_end":2,"severity":"warning","category":"correctness","claim":"a bug","evidence":"the line says world","fix":"remove it"}]},"usage":{"input_tokens":1000,"output_tokens":300}}' ;;
fail) echo boom >&2; exit 3 ;;
silent) exit 1 ;;
esac
`

const b553Config = `version: 1
project:
  slug: rvb553
provider: anthropic
levels:
  L0:
    model: claude-haiku-4-5-20251001
  L1:
    model: claude-sonnet-5
  L2:
    model: claude-opus-5-5
  L3:
    model: claude-fable-5-1
review:
  min_tokens_out: 40
# Temporary review/journey repos must not depend on the host's free disk.
land:
  min_free_gb: 0
worker:
  idle_exit_minutes: 0.1
`

// b553Binary is the test-built binary placed as a package would hold it
// (<pkg>/native/bin/<platform>/code-forge-native), the package's src, bin and
// package.json linked from this repository: the Go worker reads its lenses
// and schema there, and a hand-over runs <pkg>/bin/code-forge.mjs.
func b553Binary(t *testing.T) string {
	t.Helper()
	built := b511BuildNative(t)
	pkg, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(pkg, "native", "bin", "test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "code-forge-native")
	// a copy: the built binary is shared by every test of this process (B909)
	data, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"src", "bin", "package.json"} {
		if err := os.Symlink(filepath.Join(b458Repo(t), name), filepath.Join(pkg, name)); err != nil {
			t.Fatal(err)
		}
	}
	b1113FixtureWorkers(t, "", bin)
	return bin
}

type b553Fix struct{ dir, home, tmp, bin, repo string }

// b553Fixture: a repo with src/a.txt and src/b.txt committed (fixed date)
// then changed, an untracked .env, a fake claude in mode.
func b553Fixture(t *testing.T, mode string) b553Fix {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := b553Fix{dir, filepath.Join(dir, "home"), filepath.Join(dir, "tmp"), filepath.Join(dir, "bin"), filepath.Join(dir, "repo")}
	for _, d := range []string{f.home, f.tmp, f.bin, filepath.Join(f.repo, "src")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string, mode os.FileMode) {
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(f.bin, "claude"), b553Claude, 0o755)
	write(filepath.Join(f.bin, "mode"), mode+"\n", 0o644)
	write(filepath.Join(f.repo, ".code-forge.yml"), b553Config, 0o644)
	write(filepath.Join(f.repo, "src", "a.txt"), "hello\nworld\nthree\n", 0o644)
	write(filepath.Join(f.repo, "src", "b.txt"), "one\n", 0o644)
	git := func(args ...string) {
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = f.repo
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + f.home, "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("-c", "init.defaultBranch=main", "init", "-q")
	b828Exclude(t, f.repo) // B828: run start refuses while git would see .code-forge/
	git("add", "-A")
	git("-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false", "commit", "-qm", "base")
	write(filepath.Join(f.repo, "src", "a.txt"), "hello\nWORLD\nthree\n", 0o644)
	write(filepath.Join(f.repo, "src", "b.txt"), "one\ntwo\n", 0o644)
	write(filepath.Join(f.repo, ".env"), "API_KEY=x\n", 0o644)
	t.Cleanup(func() { b553Reap(t, f) })
	return f
}

type b553Side struct {
	code     int
	out, err string
	tmp      []string // the temp root's entries, masked
	home     []string // files under HOME, masked (no hand-over log, no native.lock)
	handover []string
}

func b553Env(f b553Fix, extra ...string) []string {
	env := []string{"PATH=" + f.bin + ":/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + f.home, "TMPDIR=" + f.tmp, "CODE_FORGE_TMP_ROOT=" + f.tmp,
		"CODE_FORGE_KEY_BACKEND=file", "CODE_FORGE_KEY_JEV=", procguard.Env + "=" + os.Getenv(procguard.Env)}
	token, _ := testslot.ProcessStart(os.Getpid())
	env = append(env, "CODE_FORGE_REVIEW_OWNER_PID="+strconv.Itoa(os.Getpid()), "CODE_FORGE_REVIEW_OWNER_TOKEN="+token, "CODE_FORGE_OWNER_GRACE=1s")
	if start := filelock.ProcessStartTime(os.Getpid()); start != nil {
		env = append(env, "CODE_FORGE_REVIEW_OWNER_START_TIME="+*start)
	}
	return append(env, extra...)
}

func b553Run(t *testing.T, f b553Fix, argv []string, env []string) b553Side {
	t.Helper()
	cmd := testexec.Command(t, argv[0], argv[1:]...)
	cmd.Dir = f.repo
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	s := b553Side{}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		s.code = exit.ExitCode()
	}
	b553Reap(t, f)
	s.out, s.err = b553Mask(stdout.String()), b553Mask(stderr.String())
	entries, _ := os.ReadDir(f.tmp)
	for _, e := range entries {
		s.tmp = append(s.tmp, b553Mask(e.Name()))
	}
	_ = filepath.WalkDir(f.home, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(f.home, path)
		if strings.Contains(rel, "native/handovers") || filepath.Base(rel) == "native.lock" {
			return nil
		}
		s.home = append(s.home, b553Mask(rel))
		return nil
	})
	sort.Strings(s.home)
	s.handover = b460Handovers(t, f.home)
	return s
}

// b553Reap also finds workers that already withdrew their announcement.
// The HOME is private to this fixture, and signals still pass procguard.
// Shared stop/wait implementation: native/cmd/code-forge-native/fixture_worker_b1113_test.go.
func b553Reap(t *testing.T, f b553Fix) {
	t.Helper()
	b1113ReapFixture(t, f.home, "")
}

func b553Go(t *testing.T, bin string, mode string, args []string, extra ...string) (b553Fix, b553Side) {
	t.Helper()
	f := b553Fixture(t, mode)
	env := b553Env(f, append([]string{"CODE_FORGE_HANDOVER_LOG=1", "CODE_FORGE_NODE=" + filepath.Join(f.dir, "missing-node")}, extra...)...)
	return f, b553Run(t, f, append([]string{bin, "review"}, args...), env)
}

func b553Base(t *testing.T, f b553Fix) string {
	t.Helper()
	cmd := testexec.Command(t, "git", "rev-parse", "HEAD")
	cmd.Dir = f.repo
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestB553ReviewFlowGo(t *testing.T) {
	bin := b553Binary(t)
	findingsText := "src/a.txt  1 finding\n\nfix list: src/a.txt\n  F1 · warning · lines 2-2\n    claim: a bug\n    fix:   remove it\n\ntotals: 1 file · 0 approved · 1 with findings (1 finding) · 0 stopped · 0 unavailable\n"
	cases := []struct {
		name, mode string
		args       []string
		code       int
		out        func(base string) string
		err        string
	}{
		{"one file passes", "approve", []string{"--files", "src/a.txt", "--max", "60", "--keep-run"}, 0,
			func(string) string {
				return "src/a.txt  approved\n\ntotals: 1 file · 1 approved · 0 with findings (0 findings) · 0 stopped · 0 unavailable\n"
			},
			"review: base %s (HEAD (uncommitted changes)) · 1 file · run <RUN>\nreview: src/a.txt  approved\n"},
		{"findings", "findings", []string{"--files", "src/a.txt", "--max", "60", "--keep-run"}, 1,
			func(string) string { return findingsText },
			"review: base %s (HEAD (uncommitted changes)) · 1 file · run <RUN>\nreview: src/a.txt  1 finding\n"},
		{"provider fails", "fail", []string{"--files", "src/a.txt", "--max", "60", "--keep-run"}, 1,
			func(string) string {
				return "src/a.txt  unavailable: exit\n\ntotals: 1 file · 0 approved · 0 with findings (0 findings) · 0 stopped · 1 unavailable\n"
			},
			"review: base %s (HEAD (uncommitted changes)) · 1 file · run <RUN>\nreview: src/a.txt  unavailable: exit\nreview: src/a.txt  provider stderr: boom\n" + b876Next},
		{"json", "findings", []string{"--files", "src/a.txt", "--json", "--max", "60", "--keep-run"}, 1,
			func(base string) string {
				return `{"ok":false,"base":"` + base + `","base_from":"HEAD (uncommitted changes)","run":"<RUN>","block":"<BLOCK>","files":[{"file":"src/a.txt","result":"findings","reason":null,"findings":[{"id":"F1","severity":"warning","lines":"2-2","claim":"a bug","fix":"remove it"}]}],"skipped":[],"totals":{"files":1,"approved":0,"unchanged":0,"with_findings":1,"findings":1,"stopped":0,"unavailable":0}}` + "\n"
			},
			"review: base %s (HEAD (uncommitted changes)) · 1 file · run <RUN>\nreview: src/a.txt  1 finding\n"},
		{"skipped plus reviewed", "approve", []string{"--files", "src/a.txt", ".env", "--max", "60", "--keep-run"}, 0,
			func(string) string {
				return "src/a.txt  approved\n\ntotals: 1 file · 1 approved · 0 with findings (0 findings) · 0 stopped · 0 unavailable\n"
			},
			"review: skipped .env (secret-like name, never sent to a reviewer)\nreview: base %s (HEAD (uncommitted changes)) · 1 file · run <RUN>\nreview: src/a.txt  approved\n"},
		{"intent", "approve", []string{"--files", "src/a.txt", "--intent", "say hi", "--max", "60", "--keep-run"}, 0,
			func(string) string {
				return "src/a.txt  approved\n\ntotals: 1 file · 1 approved · 0 with findings (0 findings) · 0 stopped · 0 unavailable\n"
			},
			"review: base %s (HEAD (uncommitted changes)) · 1 file · run <RUN>\nreview: src/a.txt  approved\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, g := b553Go(t, bin, c.mode, c.args)
			base := b553Base(t, f)
			wantErr := strings.Replace(c.err, "%s", base[:12], 1) + "review: run <RUN> kept (--keep-run): reuse it with --run <RUN>; end it with `code-forge run end --run <RUN>`\n"
			if g.code != c.code || g.out != c.out(base) || g.err != wantErr {
				t.Fatalf("go = %d\n%q\n%q\nwant %d\n%q\n%q", g.code, g.out, g.err, c.code, c.out(base), wantErr)
			}
			if len(g.handover) != 0 {
				t.Fatalf("hand-overs: %v", g.handover)
			}
			// the review's temp root is gone; the run root of the ended run stays, as with Node
			if strings.Join(g.tmp, ",") != "<RUN>" {
				t.Fatalf("temp root entries = %v", g.tmp)
			}
		})
	}
}

// Node's refusals before the run: Go answers them the same, with nothing
// written and nothing handed over.
func TestB553ReviewRefusalsGo(t *testing.T) {
	bin := b553Binary(t)
	t.Run("acceptance not a list", func(t *testing.T) {
		f := b553Fixture(t, "approve")
		file := filepath.Join(f.dir, "acc.json")
		if err := os.WriteFile(file, []byte(`{"clause":"x"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		env := b553Env(f, "CODE_FORGE_HANDOVER_LOG=1", "CODE_FORGE_NODE="+filepath.Join(f.dir, "missing-node"))
		s := b553Run(t, f, []string{bin, "review", "--files", "src/a.txt", "--acceptance", file}, env)
		if s.code != 2 || s.out != "" || s.err != "review: --acceptance "+file+": must be a non-empty list of {clause, tests: [test ids…]}\n" || len(s.handover) != 0 || len(s.tmp) != 0 {
			t.Fatalf("got %+v", s)
		}
	})
	t.Run("acceptance unreadable", func(t *testing.T) {
		f := b553Fixture(t, "approve")
		file := filepath.Join(f.dir, "none.json")
		env := b553Env(f, "CODE_FORGE_HANDOVER_LOG=1", "CODE_FORGE_NODE="+filepath.Join(f.dir, "missing-node"))
		s := b553Run(t, f, []string{bin, "review", "--files", "src/a.txt", ".env", "--acceptance", file}, env)
		if s.code != 2 || s.out != "" || s.err != "review: --acceptance "+file+": not a readable YAML or JSON file\n" || len(s.handover) != 0 || len(s.tmp) != 0 {
			t.Fatalf("got %+v", s)
		}
	})
	t.Run("config does not load", func(t *testing.T) {
		f := b553Fixture(t, "approve")
		if err := os.WriteFile(filepath.Join(f.repo, ".code-forge.yml"), []byte("version: [\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		env := b553Env(f, "CODE_FORGE_HANDOVER_LOG=1", "CODE_FORGE_NODE="+filepath.Join(f.dir, "missing-node"))
		s := b553Run(t, f, []string{bin, "review", "--files", "src/a.txt"}, env)
		if s.code != 2 || s.out != "" || s.err != "review: .code-forge.yml does not load (parse-error) — run `code-forge validate`\n" || len(s.handover) != 0 || len(s.tmp) != 0 {
			t.Fatalf("got %+v", s)
		}
	})
}

// B561b: several files and test-like files run in Go; their cases moved to
// b561b_test.go (Node goldens in testdata/b561b).

// Keep the legacy B961 test harness input confined to the test binary. Shipped
// child CLIs use real probes; their shared fixture disables the guard instead.
func init() {
	realFree, realCheck := diskFree, diskCheck
	diskFree = func(path string) (uint64, error) {
		value, err := strconv.ParseFloat(os.Getenv(diskguard.TestFreeEnv), 64)
		if err == nil && value >= 0 {
			return uint64(value * 1e9), nil
		}
		return realFree(path)
	}
	diskCheck = func(path string, min float64, cache func() string, now time.Time) (diskguard.Result, error) {
		if value, err := strconv.ParseFloat(os.Getenv(diskguard.TestFreeEnv), 64); err != nil || value < 0 {
			return realCheck(path, min, cache, now)
		}
		free, err := diskFree(path)
		return diskguard.Result{Path: path, MinGB: min, FreeGB: float64(free) / 1e9, OK: min <= 0 || float64(free) >= min*1e9}, err
	}
}

func TestB1169ReviewFixtureLowDisk(t *testing.T) {
	original := diskFree
	t.Cleanup(func() { diskFree = original })
	diskFree = func(string) (uint64, error) { return 1_000_000_000, nil }
	path := filepath.Join(t.TempDir(), "missing")
	if row, ok := doctorDiskRow(nil, path); !ok || row.status != "FAIL" || !strings.Contains(row.detail, "1.0 GB") {
		t.Fatalf("default doctor row with fake 1 GB: row=%+v ok=%v", row, ok)
	}
	repo := t.TempDir()
	b460Write(t, filepath.Join(repo, ".code-forge.yml"), b553Config)
	cfg, err := config.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if min := diskGuardMinGB(cfg); min != 0 {
		t.Fatalf("shared fixture minimum = %g, want 0", min)
	}
	if row, ok := doctorDiskRow(cfg, path); ok {
		t.Fatalf("disabled fixture returned a disk row: %+v", row)
	}
}

// b1169LowDiskHookFixture replaces the former child-env disk override. It
// proves run start refuses fake low disk in-process, then checks the shared
// fixture disables disk measurement before its real child CLI is started.
func b1169LowDiskHookFixture(t *testing.T) b1077Fixture {
	t.Helper()
	original := diskCheck
	t.Cleanup(func() { diskCheck = original })
	diskCheck = func(path string, min float64, _ func() string, _ time.Time) (diskguard.Result, error) {
		return diskguard.Result{Path: path, MinGB: min, FreeGB: 1, OK: min <= 1}, nil
	}
	t.Setenv("CODE_FORGE_RUN_ID", "")
	repo := t.TempDir()
	b460Write(t, filepath.Join(repo, ".code-forge.yml"), "version: 1\nprovider: anthropic\nproject:\n  slug: b1169\n"+b474Levels+"land:\n  min_free_gb: 15\n")
	result := b508Run(t, nil, "run", "start", "--cwd", repo, "--run", "r-b1169-guard", "--worker-pid", strconv.Itoa(os.Getpid()))
	if result.code != 1 || !strings.Contains(result.stderr+result.stdout, "disk guard: only 1.0 GB free") || !strings.Contains(result.stderr+result.stdout, "land.min_free_gb (15 GB)") {
		t.Fatalf("run start on fake 1 GB with min 15: exit=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	if _, err := os.Stat(filepath.Join(result.home, ".code-forge", "runs", "r-b1169-guard")); !os.IsNotExist(err) {
		t.Fatalf("refused run created state: %v", err)
	}
	f := b1077Setup(t)
	cfg, err := config.Load(f.repo)
	if err != nil {
		t.Fatal(err)
	}
	if min := diskGuardMinGB(cfg); min != 0 {
		t.Fatalf("shared hook fixture minimum = %g, want 0", min)
	}
	if refusal := diskGuard(cfg, f.repo, nil); refusal != "" {
		t.Fatalf("shared hook fixture refused fake 1 GB: %s", refusal)
	}
	return f
}

func TestB1265ReviewFlowSetsOwnerPid(t *testing.T) {
	bin := b553Binary(t)
	f := b553Fixture(t, "approve")
	defer b553Reap(t, f)
	c := testexec.Command(t, bin, "review", "--files", "src/a.txt", "--max", "30", "--keep-run")
	c.Dir = f.repo
	for _, kv := range b553Env(f, "CODE_FORGE_OWNER_GRACE=30s") {
		if !strings.HasPrefix(kv, "CODE_FORGE_REVIEW_OWNER_") {
			c.Env = append(c.Env, kv)
		}
	}
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("review=%v %s", err, out)
	}
	for _, p := range b736Processes(t) {
		if strings.HasPrefix(p.Command, bin+" worker ") {
			env := worker.ReadProcessEnv(p)
			if env["HOME"] != f.home {
				continue
			}
			if env["CODE_FORGE_OWNER_PID"] != strconv.Itoa(c.Process.Pid) || env["CODE_FORGE_OWNER_START_TIME"] == "" {
				t.Fatalf("worker owner=%v starter=%d", env, c.Process.Pid)
			}
			return
		}
	}
	t.Fatal("worker vanished before reading owner")
}
