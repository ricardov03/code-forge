package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
)

const b1345Summary = "macos: listed=10 run=10 skipped=0 seconds=1.000"

func TestB1345MacProofFlagParsePrintsUsage(t *testing.T) {
	for _, args := range [][]string{{"--bogus-flag"}, {"--sha"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			res, _ := b690aInRepo(t, append([]string{"ci", "mac-proof"}, args...)...)
			if res.code != 2 || res.err != nil || res.stdout != "" || !strings.HasSuffix(res.stderr, ciMacProofUsage+"\n") {
				t.Fatalf("code=%d err=%v stdout=%q stderr=%q; want exit 2, no stdout, and the command usage on stderr", res.code, res.err, res.stdout, res.stderr)
			}
		})
	}
}

func TestB1345LocalBuildServesVersionAndCleans(t *testing.T) {
	// Export the actual native sources into a clean fixture so this exercises
	// the real build and executable-relative package lookup, without shards.
	source, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	copyFile := func(name string) {
		data, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		b1345Write(t, filepath.Join(repo, name), string(data))
	}
	err = filepath.Walk(filepath.Join(source, "native"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if info.IsDir() && (name == "native/bin" || name == "native/bin-ci") {
			return filepath.SkipDir
		}
		if info.Mode().IsRegular() {
			copyFile(name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	copyFile("package.json")
	copyFile("scripts/ci-local.sh")
	b1345Git(t, repo, "init", "-q")
	b1345Git(t, repo, "config", "user.name", "Fixture")
	b1345Git(t, repo, "config", "user.email", "fixture@example.invalid")
	b1345Git(t, repo, "config", "commit.gpgsign", "false")
	b1345Git(t, repo, "add", "native", "package.json", "scripts/ci-local.sh")
	b1345Git(t, repo, "commit", "-qm", "fixture build")
	pkgData, err := os.ReadFile(filepath.Join(repo, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct{ Name, Version string }
	if err := json.Unmarshal(pkgData, &pkg); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"real-build", "version-fails"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "version-fails" {
				bin := t.TempDir()
				goPath := filepath.Join(bin, "go")
				b1345Write(t, goPath, "#!/bin/sh\n[ \"$1\" = build ] || exit 9\nif [ \"${2:-}\" = -o ]; then\n mkdir -p \"$(dirname \"$3\")\"\n printf '#!/bin/sh\\nexit 7\\n' > \"$3\"\n chmod +x \"$3\"\nfi\n")
				if err := os.Chmod(goPath, 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			}
			cmd := testexec.Slow(t, "sh", "scripts/ci-local.sh", "build")
			cmd.Dir = repo
			out, err := cmd.CombinedOutput()
			if mode == "real-build" && (err != nil || string(out) != pkg.Name+" "+pkg.Version+"\n") {
				t.Errorf("build exit=%v output=%q; want version %s %s", err, out, pkg.Name, pkg.Version)
			}
			if mode == "version-fails" {
				exit, ok := err.(*exec.ExitError)
				if !ok || exit.ExitCode() != 7 {
					t.Errorf("build exit=%v output=%q; want version exit 7", err, out)
				}
			}
			if status := b1345Git(t, repo, "status", "--porcelain", "--untracked-files=all"); status != "" {
				t.Errorf("build left dirty worktree: %s", status)
			}
			if _, err := os.Stat(filepath.Join(repo, "native", "bin-ci")); !os.IsNotExist(err) {
				t.Errorf("build left bin-ci directories: %v", err)
			}
		})
	}
}

func TestB1345MacProofKillsStepGroupOnSignal(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("local macOS proof runs on macOS")
	}
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			f := b1345Fixture(t, 1)
			b1345Write(t, filepath.Join(f.repo, "scripts", "ci-local.sh"), "#!/bin/sh\nsleep 60 &\necho $! > \"$HOME/b1345-child\"\nwait\n")
			b1345Git(t, f.repo, "add", "scripts/ci-local.sh")
			b1345Git(t, f.repo, "commit", "-qm", "fixture sleeping step")
			f.sha = b1345Git(t, f.repo, "rev-parse", "HEAD")
			cmd := exec.Command(os.Args[0], "ci", "mac-proof", "--sha", f.sha, "--cwd", f.repo)
			cmd.Env = b1264Env(os.Environ(), map[string]string{"B1264_NATIVE_FIXTURE": "1", "CODE_FORGE_RUN_ID": ""})
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			// No output pipes: a leaked child must produce our assertion, not
			// hang Wait by holding a pipe open on the old implementation.
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			pid := 0
			cleanup := func() {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				if pid > 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
			t.Cleanup(cleanup)
			defer cleanup()
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				data, _ := os.ReadFile(filepath.Join(f.home, "b1345-child"))
				pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
				if pid > 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if pid <= 0 {
				t.Fatal("mac-proof did not start the sleeping child")
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Error("signalled mac-proof succeeded")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("mac-proof did not exit after signal")
			}
			deadline = time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) && syscall.Kill(pid, 0) == nil {
				time.Sleep(10 * time.Millisecond)
			}
			if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
				t.Errorf("sleeping step child %d survived %s: %v", pid, sig, err)
			}
			if _, err := os.Stat(filepath.Join(f.repo, ".code-forge", "ci-proofs", f.sha+".json")); !os.IsNotExist(err) {
				t.Errorf("signalled mac-proof wrote a proof: %v", err)
			}
		})
	}
}

func b1345Git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := testexec.Command(t, "git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func b1345Write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func b1345Fixture(t *testing.T, attempt int) *ciFixture {
	t.Helper()
	f := b1336Fixture(t, b1336View(attempt, "[]", "2026-12-14T13:38:58Z"), b1336Annotation)
	canonical, err := filepath.EvalSymlinks(f.repo)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = canonical
	b1345Write(t, filepath.Join(f.repo, ".gitignore"), ".code-forge/\n")
	b1345Write(t, filepath.Join(f.repo, "scripts", "ci-local.sh"), `#!/bin/sh
set -eu
[ -n "$CI_LOCAL_RECORDS" ] && [ -d "$CI_LOCAL_RECORDS" ]
printf '%s|%s\n' "$*" "$CI_LOCAL_RECORDS" >> "$HOME/b1345-steps"
case "$1" in
shard) [ "$2" != "${B1345_FAIL_SHARD:-}" ] || exit 7; echo "$2" > "$CI_LOCAL_RECORDS/shard-$2" ;;
check) [ "$2" = "$CI_LOCAL_RECORDS" ]; [ "${B1345_FAIL_CHECK:-}" != yes ] || exit 8
 for n in 1 2 3 4 5; do [ -f "$2/shard-$n" ]; done
 echo 'macos: listed=10 run=10 skipped=0 seconds=1.000' ;;
*) exit 9 ;;
esac
`)
	b1345Git(t, f.repo, "add", ".gitignore", "scripts/ci-local.sh")
	b1345Git(t, f.repo, "commit", "-qm", "fixture local macOS runner")
	f.sha = b1345Git(t, f.repo, "rev-parse", "HEAD")
	f.write("b1336-log", "test-times\tcheck\t##[group]Run if [ \"$MACOS_FULL\" = true ]; then macos=5; fi\n"+
		"test-times\tcheck\t\x1b[36;1mgo run ./cmd/cf-testtimes check --lane linux-race=6 --lane macos=5 --out test-times.tsv test-time-records\x1b[0m\n"+
		"test-times\tcheck\t  MACOS_FULL: true\ntest-times\tcheck\t##[endgroup]\n"+
		"test-times\tcheck\t2026-12-15T01:00:00Z test-times: macos: missing shard 5 in test-time-records\n"+
		"test-times\tcheck\t2026-12-15T01:00:00Z macos: missing shard 5 race part\n"+
		"test-times\tcheck\t2026-12-15T01:00:00Z macos: 2 tests not run (missing shard 5)\n"+
		"test-times\tcheck\t2026-12-15T01:00:00Z ##[error]Process completed with exit code 1.\n")
	return f
}

// Produce the same documented signed row using the existing signer, independently
// of the implementation, so the land assertions also compile against the base.
func b1345Proof(t *testing.T, repo, sha string) string {
	t.Helper()
	key, err := hookReceiptKey(true)
	if err != nil {
		t.Fatal(err)
	}
	shards := []any{}
	for n := 1; n <= 5; n++ {
		shards = append(shards, map[string]any{"shard": n, "exit_code": 0, "seconds": 1})
	}
	row, err := sign.SignRow(map[string]any{"kind": "ci.mac-proof", "sha": sha, "shards": shards,
		"check": map[string]any{"exit_code": 0, "summary": b1345Summary}, "host": "fixture-mac", "os": "darwin", "ts": "2026-12-15T01:00:00Z"}, key)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(repo, ".code-forge", "ci-proofs", sha+".json")
	b1345Write(t, path, string(data))
	return path
}

func b1345Land(f *ciFixture) ([]string, string, string) {
	var output bytes.Buffer
	notes, refusal, next := landCIGate(map[string]any{"land": map[string]any{"require_ci": "github", "ci_wait": "off"}}, f.repo, "B1345", f.sha, "main", "resume", &output)
	return append(notes, output.String()), refusal, next
}

func TestB1345LandAcceptsNoRunnerWithLocalProof(t *testing.T) {
	for _, mode := range []string{"land", "watch", "watch-json", "several", "only-no-runner", "all-missing", "watch-rate-limit"} {
		t.Run(mode, func(t *testing.T) {
			f := b1345Fixture(t, 1)
			count := 1
			if mode == "several" {
				count = 2
				f.write("b1336-view", strings.Replace(b1336MultiView(), `"name":"test-times","status":"completed","conclusion":"success"`, `"name":"test-times","status":"completed","conclusion":"failure"`, 1))
			}
			if mode == "only-no-runner" {
				f.write("b1336-view", strings.Replace(b1336View(1, "[]", "2026-12-14T13:38:58Z"), `"name":"test-times","status":"completed","conclusion":"failure"`, `"name":"test-times","status":"completed","conclusion":"success"`, 1))
			}
			if mode == "all-missing" {
				f.write("b1336-log", "test-times\tcheck\ttest-times: macos: missing lane in test-time-records\n")
			}
			path := b1345Proof(t, f.repo, f.sha)
			if mode == "watch-rate-limit" {
				ghPath := filepath.Join(f.home, "bin", "gh")
				data, err := os.ReadFile(ghPath)
				if err != nil {
					t.Fatal(err)
				}
				b1345Write(t, ghPath, strings.Replace(string(data), `else cat "$HOME/b1336-log"; fi`, `else echo 'HTTP 403 API rate limit exceeded' >&2; exit 1; fi`, 1))
				code := f.watch("--json", "--timeout", "1s")
				var report ciReport
				if code != 4 || json.Unmarshal([]byte(f.stdout), &report) != nil || report.Status != "rate_limited" || len(queuedHeal(t, f.home, "r-ci-unit")) != 0 {
					t.Fatalf("rate-limited proof read: exit=%d output=%s err=%s", code, f.stdout, f.stderr)
				}
				return
			}
			want := fmt.Sprintf("ci: %d macOS job(s) got no runner; accepted local macOS proof %s for %s (B1345)", count, path, landCIShort(f.sha))
			if strings.HasPrefix(mode, "watch") {
				args := []string{"--timeout", "1m"}
				if mode == "watch-json" {
					args = append(args, "--json")
				}
				code := f.watch(args...)
				combined := f.stdout + f.stderr
				if code != 0 || strings.Count(combined, want) != 1 {
					t.Fatalf("watch exit=%d output=%s; want accepted-proof line exactly once", code, combined)
				}
				if mode == "watch-json" {
					var r ciReport
					if json.Unmarshal([]byte(f.stdout), &r) != nil || r.Status != "success" || len(r.NoRunnerReruns) != 0 {
						t.Fatalf("report=%s", f.stdout)
					}
				}
			} else {
				notes, refusal, _ := b1345Land(f)
				if refusal != "" || strings.Count(strings.Join(notes, "\n"), want) != 1 {
					t.Fatalf("refusal=%s notes=%v; want accepted-proof line exactly once", refusal, notes)
				}
			}
			if strings.Contains(b1336Calls(t, f), "run rerun") {
				t.Fatalf("spent a rerun with valid proof: %s", b1336Calls(t, f))
			}
		})
	}
}

func TestB1345LandRefusesNoRunnerWithoutValidProof(t *testing.T) {
	for _, mode := range []string{"missing", "other-sha", "tampered", "watch"} {
		t.Run(mode, func(t *testing.T) {
			f := b1345Fixture(t, 3)
			if mode == "other-sha" {
				other := b1345Proof(t, f.repo, strings.Repeat("a", 40))
				if err := os.Rename(other, filepath.Join(f.repo, ".code-forge", "ci-proofs", f.sha+".json")); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "tampered" {
				path := b1345Proof(t, f.repo, f.sha)
				data, _ := os.ReadFile(path)
				b1345Write(t, path, strings.Replace(string(data), "fixture-mac", "changed-host", 1))
			}
			command := "code-forge ci mac-proof --sha " + f.sha + " --cwd " + f.repo
			if mode == "watch" {
				if code := f.watch("--timeout", "1m"); code != 1 || !strings.Contains(f.stdout, command) {
					t.Fatalf("exit=%d out=%s; want refusal naming %s", code, f.stdout, command)
				}
			} else {
				_, refusal, next := b1345Land(f)
				if !strings.Contains(refusal, "CI is red") || !strings.Contains(refusal+next, command) {
					t.Fatalf("refusal=%s next=%s; want red with %s", refusal, next, command)
				}
			}
		})
	}
}

func TestB1345LandRefusesMacOSTestFailureWithProof(t *testing.T) {
	for _, mode := range []string{"started-mac", "linux-fallout", "real-mac-failure", "unknown-shard", "unknown-error", "empty-log", "non-mac-runner", "missing-annotation", "other-run", "missing-lane-with-green"} {
		t.Run(mode, func(t *testing.T) {
			f := b1345Fixture(t, 3)
			b1345Proof(t, f.repo, f.sha)
			switch mode {
			case "missing-lane-with-green":
				view := strings.Replace(b1336View(3, "[]", "2026-12-14T13:38:58Z"), `"jobs":[`, `"jobs":[{"databaseId":1,"name":"macOS shard 4","status":"completed","conclusion":"success"},`, 1)
				f.write("b1336-view", view)
				f.write("b1336-log", "test-times\tcheck\ttest-times: macos: missing lane in test-time-records\n")
			case "started-mac":
				f.write("b1336-view", b1336View(3, `[{"name":"test"}]`, "2026-12-14T13:38:58Z"))
			case "linux-fallout":
				f.write("b1336-log", "test-times\tcheck\ttest-times: linux-race: missing shard 5 in test-time-records\n")
			case "real-mac-failure":
				f.write("b1336-log", "test-times\tcheck\ttest-times: macos: lost test TestReal across shards\n")
			case "unknown-shard":
				f.write("b1336-log", "test-times\tcheck\ttest-times: macos: missing shard 1 race part\n")
			case "unknown-error":
				f.write("b1336-log", "test-times\tcheck\ttest-times: macos: missing shard 5 in test-time-records\ntest-times\tcheck\t##[error]permission denied\n")
			case "empty-log":
				f.write("b1336-log", "")
			case "non-mac-runner":
				f.write("b1336-view", strings.Replace(b1336View(3, "[]", "2026-12-14T13:38:58Z"), "macOS shard 5", "Linux shard 5", 1))
			case "missing-annotation":
				f.write("b1336-annotations", "[]")
			case "other-run":
				f.write("b1336-red", `[{"databaseId":77,"name":"CI","status":"completed","conclusion":"failure"},{"databaseId":78,"name":"Other","status":"completed","conclusion":"failure"}]`)
				f.write("b1336-other-view", b1336View(3, `[{"name":"test"}]`, "2026-12-14T13:38:58Z"))
			}
			notes, refusal, next := b1345Land(f)
			if !strings.Contains(refusal, "CI is red") || strings.Contains(strings.Join(notes, "\n"), "accepted local") || strings.Contains(refusal+next, "mac-proof") {
				t.Fatalf("notes=%v refusal=%s next=%s; want real red without proof advice", notes, refusal, next)
			}
			if code := f.watch("--timeout", "1m"); code != 1 || strings.Contains(f.stdout+f.stderr, "accepted local") {
				t.Fatalf("watch exit=%d out=%s err=%s", code, f.stdout, f.stderr)
			}
		})
	}
}

func TestB1345MacProofRecordsOnlyGreenExactSha(t *testing.T) {
	t.Run("script-check", func(t *testing.T) {
		root := t.TempDir()
		body, err := os.ReadFile("../../../scripts/ci-local.sh")
		if err != nil {
			t.Fatal(err)
		}
		b1345Write(t, filepath.Join(root, "scripts", "ci-local.sh"), string(body))
		if err := os.MkdirAll(filepath.Join(root, "native"), 0700); err != nil {
			t.Fatal(err)
		}
		goPath := filepath.Join(root, "bin", "go")
		b1345Write(t, goPath, "#!/bin/sh\nprintf '%s\\n' \"$*\"\n")
		if err := os.Chmod(goPath, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", filepath.Dir(goPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
		records := filepath.Join(root, "records")
		cmd := testexec.Command(t, "sh", filepath.Join(root, "scripts", "ci-local.sh"), "check", records)
		out, err := cmd.CombinedOutput()
		want := "run ./cmd/cf-testtimes check --lane macos=5 --out " + records + "/test-times.tsv " + records + "\n"
		if err != nil || string(out) != want {
			t.Fatalf("check exit=%v output=%s; want %s", err, out, want)
		}
	})
	for _, mode := range []string{"green", "shard-fails", "check-fails", "dirty", "wrong-head", "linked-worktree"} {
		t.Run(mode, func(t *testing.T) {
			if runtime.GOOS != "darwin" {
				t.Skip("local macOS proof runs on macOS")
			}
			f := b1345Fixture(t, 3)
			cwd, sha := f.repo, f.sha
			switch mode {
			case "shard-fails":
				t.Setenv("B1345_FAIL_SHARD", "3")
			case "check-fails":
				t.Setenv("B1345_FAIL_CHECK", "yes")
			case "dirty":
				b1345Write(t, filepath.Join(f.repo, "dirty.txt"), "dirty")
			case "wrong-head":
				sha = strings.Repeat("a", 40)
			case "linked-worktree":
				cwd = filepath.Join(t.TempDir(), "linked")
				b1345Git(t, f.repo, "worktree", "add", "--detach", cwd, f.sha)
			}
			code, out, errText := b799Call(t, "ci", "mac-proof", "--sha", sha, "--cwd", cwd)
			path := filepath.Join(f.repo, ".code-forge", "ci-proofs", sha+".json")
			data, err := os.ReadFile(path)
			if mode != "green" && mode != "linked-worktree" {
				want := map[string]string{"shard-fails": "shard 3", "check-fails": "check", "dirty": "clean", "wrong-head": "HEAD"}[mode]
				if code == 0 || !os.IsNotExist(err) || !strings.Contains(errText, want) {
					t.Fatalf("exit=%d out=%s err=%s proofErr=%v; want failure naming %s and no proof", code, out, errText, err, want)
				}
				return
			}
			var row map[string]any
			if code != 0 || err != nil || json.Unmarshal(data, &row) != nil {
				t.Fatalf("exit=%d out=%s err=%s read=%v; want signed proof", code, out, errText, err)
			}
			key, e := hookReceiptKey(false)
			if e != nil {
				t.Fatal(e)
			}
			valid, e := sign.VerifyRow(row, key)
			host, _ := row["host"].(string)
			stamp, _ := row["ts"].(string)
			if e != nil || !valid.OK || row["kind"] != "ci.mac-proof" || row["os"] != "darwin" || row["sha"] != f.sha || host == "" || stamp == "" || !strings.Contains(out, path) {
				t.Fatalf("proof=%s valid=%+v err=%v output=%s", data, valid, e, out)
			}
			shards, ok := row["shards"].([]any)
			if !ok || len(shards) != 5 {
				t.Fatalf("shards=%v; want five", row["shards"])
			}
			for i, v := range shards {
				s := v.(map[string]any)
				if s["shard"] != float64(i+1) || s["exit_code"] != float64(0) || s["seconds"].(float64) < 0 {
					t.Fatalf("shard[%d]=%v", i, s)
				}
				if count := strings.Count(out, fmt.Sprintf("shard %d exit=0 seconds=", i+1)); count != 1 {
					t.Fatalf("shard %d completion summary count=%d; want one; output=%s", i+1, count, out)
				}
			}
			check := row["check"].(map[string]any)
			if check["exit_code"] != float64(0) || check["summary"] != b1345Summary {
				t.Fatalf("check=%v", check)
			}
			steps, e := os.ReadFile(filepath.Join(f.home, "b1345-steps"))
			if e != nil {
				t.Fatal(e)
			}
			lines := strings.Split(strings.TrimSpace(string(steps)), "\n")
			if len(lines) != 6 {
				t.Fatalf("steps=%s; want six", steps)
			}
			records := ""
			laneSteps := [2][]string{}
			for i, line := range lines {
				step, dir, _ := strings.Cut(line, "|")
				if i == 0 {
					records = dir
				}
				if dir != records || records == "" {
					t.Fatalf("step[%d]=%s; want shared fresh records %s", i, line, records)
				}
				if i == 5 {
					if step != "check "+records {
						t.Fatalf("last step=%s; want check after all shards", step)
					}
					continue
				}
				n, err := strconv.Atoi(strings.TrimPrefix(step, "shard "))
				if err != nil || n < 1 || n > 5 || step != fmt.Sprintf("shard %d", n) {
					t.Fatalf("step[%d]=%s; want a shard from 1..5", i, line)
				}
				laneSteps[(n-1)%2] = append(laneSteps[(n-1)%2], step)
			}
			if strings.Join(laneSteps[0], ",") != "shard 1,shard 3,shard 5" || strings.Join(laneSteps[1], ",") != "shard 2,shard 4" {
				t.Fatalf("lane steps=%v; want ordered lanes 1,3,5 and 2,4", laneSteps)
			}
			notes, refusal, _ := b1345Land(f)
			if refusal != "" || !strings.Contains(strings.Join(notes, "\n"), "accepted local macOS proof "+path) {
				t.Fatalf("generated proof did not pass land: refusal=%s notes=%v", refusal, notes)
			}
		})
	}
}

func TestB1345ReleaseCheckIgnoresLocalProof(t *testing.T) {
	f := newB799Fixture(t)
	b1345Write(t, filepath.Join(f.repo, "scripts", "ci-local.sh"), "#!/bin/sh\nexit 0\n")
	f.git("add", "scripts/ci-local.sh")
	f.git("commit", "-qm", "fixture local runner")
	f.git("push", "-q", "origin", "main")
	sha := f.head()
	path := b1345Proof(t, f.repo, sha)
	t.Setenv("B1345_RELEASE_SHA", sha)
	f.write(filepath.Join(f.dir, "b1345-view"), b1336View(3, "[]", "2026-12-14T13:38:58Z"))
	f.write(filepath.Join(f.dir, "b1345-log"), "test-times\tcheck\ttest-times: macos: missing shard 5 in test-time-records\n"+
		"test-times\tcheck\tmacos: missing shard 5 race part\n")
	f.write(filepath.Join(f.dir, "bin", "gh"), `#!/bin/sh
echo "gh $*" >> "$B799_LOG"
case "$1 $2" in
"run list") printf '[{"headSha":"%s","databaseId":77,"status":"completed","conclusion":"failure","name":"CI"}]\n' "$B1345_RELEASE_SHA" ;;
"run view")
  case " $* " in
  *" --json "*) cat "$(dirname "$B799_LOG")/b1345-view" ;;
  *" --log-failed "*) cat "$(dirname "$B799_LOG")/b1345-log" ;;
  *) exit 9 ;;
  esac ;;
"api repos/{owner}/{repo}/check-runs/151675449905/annotations") echo '`+b1336Annotation+`' ;;
*) exit 9 ;;
esac
`)
	// The same proof and GitHub failure must pass land before proving that
	// release still requires green GitHub CI.
	notes, refusal, _ := b1345Land(&ciFixture{repo: f.repo, sha: sha})
	want := fmt.Sprintf("ci: 1 macOS job(s) got no runner; accepted local macOS proof %s for %s (B1345)", path, landCIShort(sha))
	if refusal != "" || strings.Count(strings.Join(notes, "\n"), want) != 1 {
		t.Fatalf("release fixture must pass land: refusal=%s notes=%v; want accepted-proof line exactly once", refusal, notes)
	}
	code, out, errText := f.call("release", "check", "--json")
	var report struct {
		Ready  bool
		Failed []string
		Checks []struct{ Name, Status, Detail string }
	}
	if json.Unmarshal([]byte(out), &report) != nil {
		t.Fatalf("invalid release report: %s %s", out, errText)
	}
	ciFailed := false
	for _, c := range report.Checks {
		if c.Name == "ci" && c.Status == "fail" && strings.Contains(c.Detail, "CI") {
			ciFailed = true
		}
	}
	if code != 1 || report.Ready || !ciFailed {
		t.Fatalf("exit=%d report=%s err=%s; valid local proof must not make release ready", code, out, errText)
	}
}
