package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/childreg"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

// The fake Go runner fails exactly the second old-code invocation. Counters
// live outside the export, so restoring source cannot reset the experiment.
const b1375Go = `#!/bin/sh
side=red
if grep -q fixed lib/value_test.go || grep -q fixed lib/value.go; then side=green; fi
count="$B1375_COUNTER.$side"
n=0; [ ! -f "$count" ] || n=$(cat "$count")
n=$((n+1)); echo "$n" > "$count"
printf '{"Action":"run","Test":"TestFlake"}\n'
if [ "$side" = red ] && [ "$n" = 2 ] && [ "$B1375_MODE" != never ]; then
 if [ "$B1375_MODE" = compile ]; then
  printf '{"Action":"output","Output":"[build failed]"}\n{"Action":"fail"}\n'; exit 1
 fi
 printf '{"Action":"output","Test":"TestFlake","Output":"value=0 want=1"}\n{"Action":"fail","Test":"TestFlake"}\n{"Action":"fail"}\n'; exit 1
fi
if [ "$side" = green ] && [ "$n" = 2 ] && [ "$B1375_MODE" = green-fails ]; then
 printf '{"Action":"fail","Test":"TestFlake"}\n{"Action":"fail"}\n'; exit 1
fi
printf '{"Action":"pass","Test":"TestFlake"}\n{"Action":"pass"}\n'
`

func b1375Fixture(t *testing.T, mode, change string) (string, string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("B1375_MODE", mode)
	t.Setenv("B1375_COUNTER", filepath.Join(t.TempDir(), "b1375-counter"))
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		b462Write(t, filepath.Join(repo, "go.mod"), []byte("module example.invalid/b1375\n\ngo 1.22\n"), 0644)
		b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package value\n"), 0644)
		b462Write(t, filepath.Join(repo, "lib/value_test.go"), []byte("package value\nimport \"testing\"\nfunc TestFlake(t *testing.T) {}\n"), 0644)
		b827Commit(t, repo, "B1375 base")
		if change == "none" {
			return
		}
		f := "lib/value.go"
		if change == "fixture" {
			f = "lib/value_test.go"
		}
		data, _ := os.ReadFile(filepath.Join(repo, f))
		b462Write(t, filepath.Join(repo, f), append(data, []byte("// fixed\n")...), 0644)
	})
	b827Tools(t, map[string]string{"go": b1375Go}, "")
	return home, repo
}

func TestB1375FlakeProofCoversFileForClose(t *testing.T) {
	for _, change := range []string{"source", "fixture", "red-base"} {
		t.Run(change, func(t *testing.T) {
			home, repo := b1375Fixture(t, "", change)
			args := b827Args("lib/value_test.go", "--flake", "3", "--load", "1")
			if change == "red-base" {
				b827Commit(t, repo, "B1375 tip")
				args = append(args, "--red-base", "HEAD^")
			}
			code, out, errs := b827Call(t, home, repo, args...)
			if code != 0 {
				t.Fatalf("flake proof must pass 3/3 green with 1/3 red failures: exit=%d %s %s", code, out, errs)
			}
			row, key := b1123SignedProof(t, home)
			var output map[string]any
			if err := json.Unmarshal([]byte(out), &output); err != nil {
				t.Fatal(err)
			}
			for name, r := range map[string]map[string]any{"row": row, "JSON": output} {
				for k, want := range map[string]any{"kind": "flake", "n": float64(3), "load": float64(1), "green_passes": float64(3), "red_failures": float64(1), "proven": true, "red": "RED", "green": "GREEN"} {
					if r[k] != want {
						t.Fatalf("%s %s=%v want %v; %v", name, k, r[k], want, r)
					}
				}
			}
			for _, side := range []string{"red", "green"} {
				b, _ := os.ReadFile(os.Getenv("B1375_COUNTER") + "." + side)
				if string(b) != "3\n" {
					t.Fatalf("%s invocations=%q want 3", side, b)
				}
			}
			hash, err := gitx.ContentHash(repo, "lib/value_test.go")
			if err != nil {
				t.Fatal(err)
			}
			check := func(r gatecheck.Row, want bool) {
				t.Helper()
				result := gatecheck.Evaluate(gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: "lib/value_test.go", Hash: hash}, {File: "lib/value.go", Hash: "source"}}, HighPaths: []any{"lib/value.go"}, Rows: []gatecheck.Row{r}, Key: key})
				blocked := func(f string) bool {
					return slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == f })
				}
				if result.Unknown || blocked("lib/value_test.go") == want || !blocked("lib/value.go") {
					t.Fatalf("close coverage want=%v: %+v", want, result)
				}
			}
			if !slices.Equal(row["covers"].([]any), []any{"lib/value_test.go"}) {
				t.Fatalf("flake coverage=%v want selected file only", row["covers"])
			}
			check(row, true)
			for _, field := range []string{"mac", "n", "load", "green_passes", "red_failures", "test_hash"} {
				bad := gatecheck.Row{}
				for k, v := range row {
					bad[k] = v
				}
				delete(bad, field)
				if field != "mac" {
					bad, err = sign.SignRow(bad, key)
					if err != nil {
						t.Fatal(err)
					}
				}
				check(bad, false)
			}
			t.Log("measured old failures=1/3; new passes=3/3; load=1")
		})
	}
}

func TestB1375FlakeProofRequiresDifferentTrees(t *testing.T) {
	for _, redBase := range []string{"", "HEAD"} {
		t.Run("red-base="+redBase, func(t *testing.T) {
			home, repo := b1375Fixture(t, "", "none")
			args := b827Args("lib/value_test.go", "--flake", "3")
			if redBase != "" {
				args = append(args, "--red-base", redBase)
			}
			code, out, errs := b827Call(t, home, repo, args...)
			rows := b827Rows(t, home, repo)
			if code != 2 || !strings.Contains(errs, "--flake requires sources to revert") || !strings.Contains(errs, "different trees") || len(rows) != 0 {
				t.Fatalf("identical trees must be refused without proof rows: exit=%d rows=%v stdout=%s stderr=%s", code, rows, out, errs)
			}
			for _, side := range []string{"red", "green"} {
				if _, err := os.Stat(os.Getenv("B1375_COUNTER") + "." + side); !os.IsNotExist(err) {
					t.Fatalf("%s runner must not start for identical trees: %v", side, err)
				}
			}
		})
	}
}

func TestB1375FlakeProofNeverRedGivesNoCoverage(t *testing.T) {
	if os.Getenv("B1375_INTERRUPT_CHILD") == "1" {
		home, repo := b1375Fixture(t, "", "source")
		childreg.Started = func(pid int, argv0 string) func() {
			if argv0 == "proof-flake-load" {
				b462Write(t, os.Getenv("B1375_INTERRUPT_PID"), []byte(strconv.Itoa(pid)), 0600)
			}
			return func() {}
		}
		b827Tools(t, map[string]string{"go": `#!/bin/sh
kill -TERM "$PPID"
while :; do :; done
`}, "")
		b827Call(t, home, repo, b827Args("lib/value_test.go", "--flake", "3", "--load", "1")...)
		t.Fatal("interrupt did not terminate proof")
		return
	}
	for _, mode := range []string{"never", "compile", "green-fails"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b1375Fixture(t, mode, "source")
			var pids []int
			saved := childreg.Started
			childreg.Started = func(pid int, argv0 string) func() {
				if argv0 == "proof-flake-load" {
					pids = append(pids, pid)
				}
				return func() {}
			}
			defer func() { childreg.Started = saved }()
			code, out, errs := b827Call(t, home, repo, b827Args("lib/value_test.go", "--flake", "3", "--load", "1")...)
			if code != 1 || !strings.Contains(out, `"kind":"flake"`) {
				t.Fatalf("unproven flake result: exit=%d %s %s", code, out, errs)
			}
			row, key := b1123SignedProof(t, home)
			if row["proven"] != false {
				t.Fatalf("unproven scenario accepted: %v", row)
			}
			want := "NOT_RED"
			if mode == "compile" {
				want = "RED_INVALID"
				if row["red_kind"] != "compile" || row["green"] != nil || row["green_passes"] != float64(0) || row["red_failures"] != float64(0) {
					t.Fatalf("compile failure must not run GREEN or count as assertion evidence: %v", row)
				}
				redRuns, err := os.ReadFile(os.Getenv("B1375_COUNTER") + ".red")
				if err != nil || string(redRuns) != "2\n" {
					t.Fatalf("compile failure must stop RED after run 2: runs=%q err=%v", redRuns, err)
				}
				if _, err := os.Stat(os.Getenv("B1375_COUNTER") + ".green"); !os.IsNotExist(err) {
					t.Fatalf("GREEN runner must not start after compile failure: %v", err)
				}
			}
			if mode == "green-fails" {
				want = "RED"
			}
			if row["red"] != want || mode == "green-fails" && row["green"] != "NOT_GREEN" {
				t.Fatalf("verdict want %s: %v", want, row)
			}
			hash, err := gitx.ContentHash(repo, "lib/value_test.go")
			if err != nil {
				t.Fatal(err)
			}
			if len(row["covers"].([]any)) != 0 {
				t.Fatalf("unproven covers=%v want empty", row["covers"])
			}
			if mode == "never" && (row["red_failures"] != float64(0) || row["green_passes"] != float64(3)) {
				t.Fatalf("no-op counts: %v", row)
			}
			result := gatecheck.Evaluate(gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: "lib/value_test.go", Hash: hash}}, Rows: []gatecheck.Row{row}, Key: key})
			if result.Unknown || len(result.Blockers) != 1 || result.Blockers[0].Code != "unproven" {
				t.Fatalf("unproven row gave coverage: %+v", result)
			}
			if len(pids) != 1 {
				t.Fatalf("load supervisors=%v want 1", pids)
			}
			for _, pid := range pids {
				if err := syscall.Kill(-pid, 0); err != syscall.ESRCH {
					t.Fatalf("load group %d remains: %v", pid, err)
				}
			}
		})
	}
	for _, args := range [][]string{{"--flake", "2"}, {"--flake", "oops"}, {"--load", "1"}, {"--flake", "3", "--load", "7"}, {"--flake", "3", "--mechanism", "assertion-deletion"}} {
		out, reason := proofPlan(append(b827Args("lib/value_test.go")[1:], args...))
		if reason != 0 || out == nil || out.code != 2 {
			t.Fatalf("invalid flake flags %v accepted: %v %v", args, out, reason)
		}
	}
	t.Run("interrupt", func(t *testing.T) {
		pidFile := filepath.Join(t.TempDir(), "b1375-interrupt-pid")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestB1375FlakeProofNeverRedGivesNoCoverage$")
		cmd.Env = append(os.Environ(), "B1375_INTERRUPT_CHILD=1", "B1375_INTERRUPT_PID="+pidFile, "TMPDIR="+t.TempDir())
		t.Cleanup(func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
		out, err := cmd.CombinedOutput()
		exit, ok := err.(*exec.ExitError)
		if !ok || ctx.Err() != nil {
			t.Fatalf("interrupt exit=%v context=%v: %s", err, ctx.Err(), out)
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
			t.Fatalf("proof must terminate on SIGTERM, status=%v: %s", status, out)
		}
		data, err := os.ReadFile(pidFile)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(string(data))
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for syscall.Kill(-pid, 0) != syscall.ESRCH {
			if time.Now().After(deadline) {
				t.Fatalf("interrupted proof left load group %d", pid)
			}
			runtime.Gosched()
		}
	})

}
