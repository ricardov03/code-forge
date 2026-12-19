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

const b1386Value = "package value\n\nimport \"errors\"\n\nfunc Check(n int) error {\n\tif n < 0 {\n\t\treturn errors.New(\"value must not be negative\")\n\t}\n\treturn nil\n}\n"

// b1386OldTest checks only that an error comes back, never its text.
const b1386OldTest = "package value\n\nimport \"testing\"\n\nfunc TestCheck(t *testing.T) {\n\terr := Check(-1)\n\tif err == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n\tif Check(1) != nil {\n\t\tt.Fatal(\"want nil\")\n\t}\n}\n"

type b1386Result struct {
	Proven    bool
	Mechanism string
	Red       string
	RedKind   string   `json:"red_kind"`
	Green     any      `json:"green"`
	TestHash  string   `json:"test_hash"`
	Covers    []string `json:"covers"`
	Changed   []string `json:"changed_tests"`
	Tried     float64  `json:"mutants_tried"`
	Invalid   float64  `json:"mutants_invalid"`
	Mutant    *struct {
		File, Op, Before, After string
		Line                    float64
	}
}

// b1386Repo is a block whose base has lib/value.go and (unless newTest)
// the old test; tipTest is the uncommitted test change.
func b1386Repo(t *testing.T, tipTest string, newTest bool) (home, repo string) {
	t.Helper()
	baseTest := b1386OldTest
	if newTest {
		baseTest = ""
	}
	return b1386RepoWith(t, baseTest, tipTest)
}

// b1386RepoWith is b1386Repo with a chosen base test ("" = no test at base).
func b1386RepoWith(t *testing.T, baseTest, tipTest string) (home, repo string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	return b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0o644) }
		w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
		w("lib/value.go", b1386Value)
		if baseTest != "" {
			w("lib/value_test.go", baseTest)
		}
		b827Commit(t, repo, "base")
		w("lib/value_test.go", tipTest)
	})
}

// b1386Verdict reads the verb's JSON; no JSON (a refusal) is the zero
// result, which every verdict check below rejects.
func b1386Verdict(text string) b1386Result {
	var got b1386Result
	_ = json.Unmarshal([]byte(text), &got)
	return got
}

func b1386Decode(t *testing.T, text string) b1386Result {
	t.Helper()
	var got b1386Result
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("JSON %v: %s", err, text)
	}
	return got
}

func TestB1386StrengthenFindsMutant(t *testing.T) {
	t.Run("whole-literal", b1386WholeLiteral)
	t.Run("word-drop", b1386WordDrop)
}

// b1386WordDrop: the old test already checks one word of the message, so
// emptying the literal fails both tests; dropping another shared word is the
// mutant only the new (full-message) test kills.
func b1386WordDrop(t *testing.T) {
	base := "package value\n\nimport (\n\t\"strings\"\n\t\"testing\"\n)\n\nfunc TestCheck(t *testing.T) {\n\terr := Check(-1)\n\tif err == nil || !strings.Contains(err.Error(), \"negative\") {\n\t\tt.Fatalf(\"want a negative error: %v\", err)\n\t}\n}\n"
	tip := "package value\n\nimport \"testing\"\n\nfunc TestCheck(t *testing.T) {\n\terr := Check(-1)\n\tif err == nil || err.Error() != \"value must not be negative\" {\n\t\tt.Fatalf(\"message: %v\", err)\n\t}\n}\n"
	home, repo := b1386RepoWith(t, base, tip)
	code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/value_test.go", "--mechanism", "strengthen")...)
	got := b1386Verdict(stdout)
	if code != 0 || !got.Proven || got.Red != "RED" || got.RedKind != "assertion" || got.Green != "GREEN" {
		t.Fatalf("word-drop verdict: exit=%d %s %s", code, stdout, stderr)
	}
	if got.Mutant == nil || got.Mutant.Line != 7 || got.Mutant.Op != "word-drop" || got.Mutant.Before != `"value must not be negative"` || got.Mutant.After != `"must not be negative"` {
		t.Fatalf("mutant: %+v %s", got.Mutant, stdout)
	}
	// The whole-literal mutant was tried first and rejected (the old test kills it).
	if got.Tried != 2 || got.Invalid != 0 {
		t.Fatalf("tried=%v invalid=%v", got.Tried, got.Invalid)
	}
	rows := b827Rows(t, home, repo)
	if len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
	if row := b1386Decode(t, rows[0]); !row.Proven || row.Mutant == nil || row.Mutant.Op != "word-drop" || len(row.Covers) != 1 {
		t.Fatalf("signed row: %s", rows[0])
	}
	data, err := os.ReadFile(filepath.Join(repo, "lib/value.go"))
	if err != nil || string(data) != b1386Value {
		t.Fatalf("lib/value.go not restored: %v %q", err, data)
	}
}

func b1386WholeLiteral(t *testing.T) {
	tip := "package value\n\nimport \"testing\"\n\nfunc TestCheck(t *testing.T) {\n\terr := Check(-1)\n\tif err == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n\tif err.Error() != \"value must not be negative\" {\n\t\tt.Fatalf(\"message: %v\", err)\n\t}\n\tif Check(1) != nil {\n\t\tt.Fatal(\"want nil\")\n\t}\n}\n"
	home, repo := b1386Repo(t, tip, false)
	code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/value_test.go", "--mechanism", "strengthen")...)
	got := b1386Verdict(stdout)
	if code != 0 || !got.Proven || got.Mechanism != "strengthen" || got.Red != "RED" || got.RedKind != "assertion" || got.Green != "GREEN" {
		t.Fatalf("strengthen verdict: exit=%d %s %s", code, stdout, stderr)
	}
	if got.Mutant == nil || got.Mutant.File != "lib/value.go" || got.Mutant.Line != 7 || got.Mutant.Op != "string-literal" || got.Mutant.Before != `"value must not be negative"` || got.Mutant.After != `""` {
		t.Fatalf("mutant: %+v %s", got.Mutant, stdout)
	}
	if got.Tried != 1 || got.Invalid != 0 || len(got.Changed) != 1 || got.Changed[0] != "TestCheck" {
		t.Fatalf("tried=%v invalid=%v changed=%v", got.Tried, got.Invalid, got.Changed)
	}
	want, err := gitx.ContentHash(repo, "lib/value_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if got.TestHash != want {
		t.Fatalf("test_hash=%q want %q", got.TestHash, want)
	}
	rows := b827Rows(t, home, repo)
	if len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
	row := b1386Decode(t, rows[0])
	if !row.Proven || row.Mechanism != "strengthen" || row.TestHash != want || row.Mutant == nil || row.Mutant.Before != got.Mutant.Before || len(row.Covers) != 1 || row.Covers[0] != "lib/value_test.go" {
		t.Fatalf("signed row: %s", rows[0])
	}
	// Every mutated or swapped file is back, byte for byte, in the export
	// and in the worktree, and no journal is left.
	for _, dir := range []string{repo, filepath.Join(repo, ".code-forge", "export", "B1")} {
		for rel, body := range map[string]string{"lib/value.go": b1386Value, "lib/value_test.go": tip} {
			data, err := os.ReadFile(filepath.Join(dir, rel))
			if err != nil || string(data) != body {
				t.Fatalf("%s/%s not restored: %v %q", dir, rel, err, data)
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, proofJournalRel)); !os.IsNotExist(err) {
			t.Fatalf("journal left in %s: %v", dir, err)
		}
	}
}

func TestB1386StrengthenAddsNothing(t *testing.T) {
	// The same checks with a renamed variable and reordered lines.
	same := "package value\n\nimport \"testing\"\n\nfunc TestCheck(t *testing.T) {\n\tif Check(1) != nil {\n\t\tt.Fatal(\"want nil\")\n\t}\n\tgot := Check(-1)\n\tif got == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n}\n"
	full := "NOT_RED lib/value_test.go: no mutant the old test lets live fails the new test (tried 3); the change adds no detectable check"
	t.Run("same-checks", func(t *testing.T) {
		b1386NotRed(t, b1386OldTest, same, nil, 3, full)
	})
	// TestA is edited without a new check and TestNew copies the unchanged
	// TestB: the old file (TestA and TestB) already kills every mutant.
	t.Run("added-copy-of-base-test", func(t *testing.T) {
		testA := "func TestA(t *testing.T) {\n\terr := Check(-1)\n\tif err == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n\tif Check(1) != nil {\n\t\tt.Fatal(\"want nil\")\n\t}\n}\n"
		testA2 := "func TestA(t *testing.T) {\n\tgot := Check(-1)\n\tif got == nil {\n\t\tt.Fatal(\"want an error\")\n\t}\n\tif Check(1) != nil {\n\t\tt.Fatal(\"want nil\")\n\t}\n}\n"
		body := "(t *testing.T) {\n\tif err := Check(-1); err == nil || err.Error() != \"value must not be negative\" {\n\t\tt.Fatalf(\"message: %v\", err)\n\t}\n}\n"
		head := "package value\n\nimport \"testing\"\n\n"
		base := head + testA + "\nfunc TestB" + body
		tip := head + testA2 + "\nfunc TestB" + body + "\nfunc TestNew" + body
		b1386NotRed(t, base, tip, nil, 3, full)
	})
	t.Run("cap", func(t *testing.T) {
		capped := "NOT_RED lib/value_test.go: no mutant the old test lets live fails the new test; stopped at the cap after 1 of 3 mutants (raise --max-mutants, up to 500, to try more)"
		b1386NotRed(t, b1386OldTest, same, []string{"--max-mutants", "1"}, 1, capped)
	})
}

// b1386NotRed runs a strengthen proof that must end NOT_RED (exit 1) with the
// given stderr line, tries count and one unproven row with no coverage.
func b1386NotRed(t *testing.T, base, tip string, extra []string, tried float64, line string) {
	t.Helper()
	home, repo := b1386RepoWith(t, base, tip)
	args := append([]string{"lib/value_test.go", "--mechanism", "strengthen"}, extra...)
	code, stdout, stderr := b827Call(t, home, repo, b827Args(args[0], args[1:]...)...)
	got := b1386Verdict(stdout)
	if code != 1 || got.Proven || got.Red != "NOT_RED" || got.Mutant != nil || got.Tried != tried || !strings.Contains(stderr, line) {
		t.Fatalf("adds nothing: exit=%d %s %s", code, stdout, stderr)
	}
	rows := b827Rows(t, home, repo)
	if len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
	if row := b1386Decode(t, rows[0]); row.Proven || row.Red != "NOT_RED" || len(row.Covers) != 0 {
		t.Fatalf("signed row: %s", rows[0])
	}
}

func TestB1386StrengthenRefusals(t *testing.T) {
	commentOnly := "// The old checks, with a comment.\n" + b1386OldTest
	for _, c := range []struct {
		name, tip string
		newTest   bool
		extra     []string
		want      string
	}{
		{"unchanged", commentOnly, false, nil, "proof red-green: the test functions did not change: nothing to prove"},
		{"new-at-base", b1386OldTest, true, nil, "the file is new there, so prove it with the revert mechanism"},
		{"red-base", b1386OldTest + "func TestMore(t *testing.T) {}\n", false, []string{"--red-base", "HEAD"}, "--red-base cannot be combined with --mechanism strengthen"},
		{"flake", b1386OldTest + "func TestMore(t *testing.T) {}\n", false, []string{"--flake", "3"}, "--flake cannot be combined with --mechanism strengthen"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo := b1386Repo(t, c.tip, c.newTest)
			args := append(b827Args("lib/value_test.go", "--mechanism", "strengthen"), c.extra...)
			code, stdout, stderr := b827Call(t, home, repo, args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, c.want) {
				t.Fatalf("refusal: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if rows := b827Rows(t, home, repo); len(rows) != 0 {
				t.Fatalf("a refusal wrote rows: %v", rows)
			}
		})
	}
}

func TestB1386CloseStrengthenNeedsCurrentHash(t *testing.T) {
	const file = "lib/value_test.go"
	key := []byte(strings.Repeat("k", 32))
	for _, name := range []string{"current", "case", "stale-hash", "no-hash", "no-mutant", "empty-mutant", "not-go"} {
		t.Run(name, func(t *testing.T) {
			raw := gatecheck.Row{"run": "r1", "block": "B1", "event": "proof", "step": "red-green", "test": file, "runner": "go", "mechanism": "strengthen",
				"red": "RED", "red_kind": "assertion", "green": "GREEN", "proven": true, "covers": []any{file}, "test_hash": "tip",
				"mutant": map[string]any{"file": "lib/value.go", "line": float64(7), "op": "string-literal", "before": `"x"`, "after": `""`}}
			switch name {
			case "case":
				raw["test"] = file + "::TestCheck"
			case "stale-hash":
				raw["test_hash"] = "old"
			case "no-hash":
				delete(raw, "test_hash")
			case "no-mutant":
				delete(raw, "mutant")
			case "empty-mutant":
				raw["mutant"] = map[string]any{}
			case "not-go":
				raw["runner"] = "junit"
			}
			row, err := sign.SignRow(raw, key)
			if err != nil {
				t.Fatal(err)
			}
			result := gatecheck.Evaluate(gatecheck.Input{Run: "r1", Block: "B1", ProofFiles: []gatecheck.File{{File: file, Hash: "tip"}}, Rows: []gatecheck.Row{row}, Key: key})
			accepted := name == "current" || name == "case"
			unproven := slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == file })
			if result.Unknown || unproven == accepted {
				t.Fatalf("%s: accepted=%v blockers=%+v", name, accepted, result.Blockers)
			}
		})
	}
}
