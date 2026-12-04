package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
)

// B1189: a test-only change edits the body of an existing Test function and a
// new regression test runs that Test function explicitly. The fixture proof
// over the edited file must cover it. An edited Test file the regression never
// calls stays unproven.
func TestB1189FixtureProofCoversCalledTest(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	const caller = "lib/order_test.go"
	const journey = "lib/journey_test.go"
	const other = "lib/other_test.go"
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(f, text string) { b462Write(t, filepath.Join(repo, f), []byte(text), 0644) }
		w("go.mod", "module example.invalid/fixture\n\ngo 1.22\n")
		w("lib/value.go", "package value\nfunc order() []string { return []string{\"commit\", \"gates\"} }\n")
		// Base journey runs the steps in the wrong order.
		w(journey, "package value\nimport \"testing\"\nfunc TestJourney(t *testing.T) { if got := order(); got[0] != \"gates\" { t.Fatalf(\"order %v\", got) } }\n")
		w(other, "package value\nimport \"testing\"\nfunc TestOther(t *testing.T) {}\n")
		b827Commit(t, repo, "base")
		// The fix edits only the body of the existing Test function.
		w(journey, "package value\nimport \"testing\"\nfunc TestJourney(t *testing.T) { if got := order(); got[0] != \"commit\" { t.Fatalf(\"order %v\", got) } }\n")
		// Another edited Test file, never called by the regression test.
		w(other, "package value\nimport \"testing\"\nfunc TestOther(t *testing.T) { t.Log(\"edited\") }\nfunc TestRenamed(t *testing.T) {}\n")
		w(caller, "package value\nimport \"testing\"\nfunc TestOrder(t *testing.T) { t.Run(\"journey\", TestJourney) }\n")
	})
	code, out, stderr := b827Call(t, home, repo, b827Args(caller)...)
	row, key := b1123SignedProof(t, home)
	if code != 0 || row["red"] != "RED" || row["red_kind"] != "fixture" || row["proven"] != true || row["green"] != "GREEN" {
		t.Fatalf("proof exit=%d row=%v output=%s %s", code, row, out, stderr)
	}
	if !slices.Equal(row["covers"].([]any), []any{journey, caller}) {
		t.Fatalf("fixture covers = %v, want %v", row["covers"], []any{journey, caller})
	}
	hash := func(f string) string {
		t.Helper()
		h, err := gitx.ContentHash(repo, f)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
	result := gatecheck.EvaluateTree(repo, base, gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: caller, Hash: hash(caller)}, {File: journey, Hash: hash(journey)}, {File: other, Hash: hash(other)}}, Rows: []gatecheck.Row{row}, Key: key})
	blocked := func(f string) bool {
		return slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == f })
	}
	if result.Unknown || blocked(caller) || blocked(journey) || !blocked(other) {
		t.Fatalf("want caller and journey proven, other unproven: %+v", result)
	}
}
