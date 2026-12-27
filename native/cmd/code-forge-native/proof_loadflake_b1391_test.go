package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

// B1391: a fixture that is only wrong on a busy machine is proven with a fault
// in one helper command, the same for the old and the new fixture.

// b1391Repo is a project whose block changes only lib/value_test.go, from old
// to new. The command b1391-probe is in PATH and answers "ready" at once.
func b1391Repo(t *testing.T, old, new string) (string, string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		b462Write(t, filepath.Join(repo, "go.mod"), []byte("module example.invalid/b1391\n\ngo 1.22\n"), 0644)
		b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package value\n"), 0644)
		b462Write(t, filepath.Join(repo, "lib/value_test.go"), []byte(old), 0644)
		b827Commit(t, repo, "B1391 base")
		b462Write(t, filepath.Join(repo, "lib/value_test.go"), []byte(new), 0644)
	})
	bin := t.TempDir()
	b462Write(t, filepath.Join(bin, "b1391-probe"), []byte("#!/bin/sh\necho ready\n"), 0755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return home, repo
}

// b1391Covered asks the close rules whether the signed row covers the fixture.
func b1391Covered(t *testing.T, repo string, row gatecheck.Row, key []byte) bool {
	t.Helper()
	hash, err := gitx.ContentHash(repo, "lib/value_test.go")
	if err != nil {
		t.Fatal(err)
	}
	result := gatecheck.Evaluate(gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: "lib/value_test.go", Hash: hash}}, Rows: []gatecheck.Row{row}, Key: key})
	if result.Unknown {
		t.Fatalf("unknown result: %+v", result)
	}
	return !slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" })
}

// The old fixture waits 2 seconds for a helper, the new one waits as long as
// the helper needs.
const b1391Wait = `package value

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestWait(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), LIMIT)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "b1391-probe").Output()
	if string(out) != "ready\n" {
		t.Fatalf("the helper gave %q", out)
	}
}
`

// The old fixture reads a failed start as an empty answer.
const b1391Ignore = `package value

import (
	"os/exec"
	"testing"
)

func TestAnswer(t *testing.T) {
	out, _ := exec.Command("b1391-probe").Output()
	if string(out) != "ready\n" {
		t.Fatalf("the helper gave %q", out)
	}
}
`

// The new fixture tries again after a failed start. It also counts the failed
// starts, to show that the fault ends after 40 starts.
const b1391Retry = `package value

import (
	"os/exec"
	"testing"
)

func TestAnswer(t *testing.T) {
	out, err := exec.Command("b1391-probe").Output()
	failed := 0
	if err != nil {
		failed++
		out, err = exec.Command("b1391-probe").Output()
	}
	if err != nil || string(out) != "ready\n" {
		t.Fatalf("the helper gave %q, %v", out, err)
	}
	if failed == 0 {
		return
	}
	for i := 3; i <= 45; i++ {
		if exec.Command("b1391-probe").Run() != nil {
			failed++
		}
	}
	if failed != 20 {
		t.Fatalf("%d starts of 45 failed, want 20", failed)
	}
}
`

func TestB1391LoadFlakeFixtureFixIsProven(t *testing.T) {
	for _, c := range []struct {
		name, fault, old, new string
		greenStarts           float64
	}{
		{"wait with a time limit", "b1391-probe=3s", strings.Replace(b1391Wait, "LIMIT", "2*time.Second", 1), strings.Replace(b1391Wait, "LIMIT", "time.Minute", 1), 1},
		{"failed start read as an answer", "b1391-probe=fail", b1391Ignore, b1391Retry, 40},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo := b1391Repo(t, c.old, c.new)
			// Without the fault the old fixture passes, so nothing is proven.
			if code, out, errs := b827Call(t, home, repo, b827Args("lib/value_test.go")...); code != 0 || !strings.Contains(out, `"proven":false`) {
				t.Fatalf("the plain proof = %d %s %s", code, out, errs)
			}
			code, out, errs := b827Call(t, home, repo, b827Args("lib/value_test.go", "--flake", "3", "--child-fault", c.fault)...)
			if code != 0 {
				t.Fatalf("the fixture fix is not proven: %d %s %s", code, out, errs)
			}
			rows := slices.DeleteFunc(b827Rows(t, home, repo), func(row string) bool { return !strings.Contains(row, `"kind":"flake"`) })
			if len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
			for name, text := range map[string]string{"row": rows[0], "JSON": out} {
				var got map[string]any
				if err := json.Unmarshal([]byte(text), &got); err != nil {
					t.Fatal(err)
				}
				for key, want := range map[string]any{"kind": "flake", "n": 3.0, "red": "RED", "red_kind": "assertion", "red_failures": 3.0, "green": "GREEN", "green_passes": 3.0, "proven": true,
					"child_fault": c.fault, "fault_starts_red": 1.0, "fault_starts_green": c.greenStarts} {
					if got[key] != want {
						t.Fatalf("%s: %s = %v, want %v", name, key, got[key], want)
					}
				}
			}
		})
	}
}

// b1391Go stands for the go command: one run starts b1391-probe and reports
// one test. $B1391_OLD and $B1391_NEW say what each fixture does.
const b1391Go = `#!/bin/sh
side=$B1391_OLD
if grep -q new lib/value_test.go; then side=$B1391_NEW; fi
result=pass
case "$side" in
 no-start) ;;
 no-start-fails) [ -f "$B1391_COUNT" ] && result=fail; echo x >> "$B1391_COUNT" ;;
 *) answer=$(b1391-probe) ;;
esac
case "$side" in
 needs-answer) [ "$answer" = ready ] || result=fail ;;
 panics) [ "$answer" = ready ] || { printf '{"Action":"output","Test":"TestFlake","Output":"panic: no answer"}\n'; result=fail; } ;;
 no-build) [ "$answer" = ready ] || { printf '{"Action":"output","Output":"[build failed]"}\n{"Action":"fail"}\n'; exit 1; } ;;
 always-fails) result=fail ;;
 fails-once) echo x >> "$B1391_COUNT"; [ "$(grep -c x "$B1391_COUNT")" != 2 ] || result=fail ;;
esac
printf '{"Action":"run","Test":"TestFlake"}\n{"Action":"%s","Test":"TestFlake"}\n{"Action":"%s"}\n' $result $result
[ $result = pass ]
`

func TestB1391LoadFlakeProofIsRefused(t *testing.T) {
	const oldFixture = "package value\n\nimport \"testing\"\n\nfunc TestFlake(t *testing.T) {}\n"
	run := func(t *testing.T, old, new, newFixture string, extra ...string) (int, string, string, string, string) {
		t.Helper()
		home, repo := b1391Repo(t, oldFixture, newFixture)
		b827Tools(t, map[string]string{"go": b1391Go, "b1391-probe": "#!/bin/sh\necho ready\n"}, "")
		t.Setenv("B1391_OLD", old)
		t.Setenv("B1391_NEW", new)
		t.Setenv("B1391_COUNT", filepath.Join(t.TempDir(), "count"))
		code, out, errs := b827Call(t, home, repo, b827Args("lib/value_test.go", append([]string{"--flake", "3"}, extra...)...)...)
		return code, out, errs, home, repo
	}
	const fault = "b1391-probe=fail"
	for _, c := range []struct {
		name, old, new string
		want           map[string]any
	}{
		{"the old fixture never fails", "passes", "passes", map[string]any{"red": "NOT_RED", "red_failures": 0.0}},
		{"the old fixture panics", "panics", "passes", map[string]any{"red": "RED_INVALID", "green": nil}},
		{"the old fixture does not build", "no-build", "passes", map[string]any{"red": "RED_INVALID", "red_kind": "compile", "green": nil}},
		{"the new fixture fails once", "needs-answer", "fails-once", map[string]any{"red": "RED", "green": "NOT_GREEN", "green_passes": 2.0}},
		{"the old fixture fails without the fault", "always-fails", "passes", map[string]any{"red": "RED_INVALID", "red_kind": "fault-control", "green": nil}},
		{"the old fixture never starts the command", "no-start-fails", "passes", map[string]any{"red_failures": 0.0, "fault_starts_red": 0.0}},
		{"the new fixture never starts the command", "needs-answer", "no-start", map[string]any{"red": "RED", "green": "NOT_GREEN", "green_passes": 0.0, "fault_starts_green": 0.0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs, home, repo := run(t, c.old, c.new, oldFixture+"\n// new\n", "--child-fault", fault)
			row, key := b1123SignedProof(t, home)
			if code != 1 || row["proven"] != false || len(row["covers"].([]any)) != 0 || b1391Covered(t, repo, row, key) {
				t.Fatalf("the proof was not refused: %d %s %s", code, out, errs)
			}
			for field, want := range c.want {
				if row[field] != want {
					t.Fatalf("%s = %v, want %v: %v", field, row[field], want, row)
				}
			}
		})
	}
	t.Run("old and new are the same", func(t *testing.T) {
		code, out, errs, home, repo := run(t, "needs-answer", "needs-answer", oldFixture, "--child-fault", fault)
		if rows := b827Rows(t, home, repo); code != 2 || len(rows) != 0 || !strings.Contains(errs, "different trees") {
			t.Fatalf("the same tree was not refused: %d %v %s %s", code, rows, out, errs)
		}
	})
	t.Run("a wrong flag", func(t *testing.T) {
		for _, value := range []string{"", "b1391-probe", "b1391-probe=", "b1391-probe=0s", "b1391-probe=99ms", "b1391-probe=6s", "b1391-probe=-1s", "../x=fail", "go=fail", "b1391-missing=fail"} {
			code, out, errs, home, repo := run(t, "needs-answer", "passes", oldFixture+"\n// new\n", "--child-fault", value)
			if rows := b827Rows(t, home, repo); code != 2 || len(rows) != 0 || !strings.Contains(errs, "--child-fault") {
				t.Fatalf("%q was not refused: %d %v %s %s", value, code, rows, out, errs)
			}
		}
		home, repo := b1391Repo(t, oldFixture, oldFixture+"\n// new\n")
		if code, out, errs := b827Call(t, home, repo, b827Args("lib/value_test.go", "--child-fault", fault)...); code != 2 || !strings.Contains(errs, "--child-fault needs --flake") {
			t.Fatalf("the fault without --flake was not refused: %d %s %s", code, out, errs)
		}
	})
	t.Run("close reads the fault of a signed row", func(t *testing.T) {
		code, out, errs, home, repo := run(t, "needs-answer", "passes", oldFixture+"\n// new\n", "--child-fault", fault)
		row, key := b1123SignedProof(t, home)
		if code != 0 || !b1391Covered(t, repo, row, key) {
			t.Fatalf("a good proof gives no coverage: %d %s %s", code, out, errs)
		}
		for _, bad := range []map[string]any{{"child_fault": nil}, {"child_fault": "b1391-probe=6s"}, {"child_fault": true}, {"fault_starts_red": nil}, {"fault_starts_red": 0.0}, {"fault_starts_green": 0.0}, {"fault_starts_green": 41.0}, {"fault_starts_green": 1.5}} {
			changed := gatecheck.Row{}
			for field, value := range row {
				changed[field] = value
			}
			for field, value := range bad {
				changed[field] = value
			}
			signed, err := sign.SignRow(changed, key)
			if err != nil {
				t.Fatal(err)
			}
			if b1391Covered(t, repo, signed, key) {
				t.Fatalf("a row with %v gives coverage", bad)
			}
		}
	})
}
