package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1174FixtureProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	const caller = "lib/regression_test.go"
	const helper = "lib/helper_test.go"
	const unused = "lib/unused_test.go"
	const regression = "package value\nimport \"testing\"\nfunc TestFixture(t *testing.T) { if fixture() != 1 { t.Fatal(\"fixture result\") } }\n"
	for _, tc := range []struct {
		name, before, after, red, kind, green string
		proven                                bool
	}{
		{"fixture", "0", "1", "RED", "fixture", "GREEN", true},
		{"case", "0", "1", "RED", "fixture", "GREEN", true},
		{"guard", "1", "1", "GUARD", "none", "GREEN", false},
		{"compile", "missing()", "1", "RED_INVALID", "compile", "", false},
		{"modified-selected", "0", "1", "RED_INVALID", "error", "", false},
		{"tip-fails", "0", "2", "RED", "assertion", "NOT_GREEN", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(f, text string) { b462Write(t, filepath.Join(repo, f), []byte(text), 0644) }
				w("go.mod", "module example.invalid/fixture\n\ngo 1.22\n")
				w("lib/value.go", "package value\n")
				// Existing tests in a helper file must not force helper-only coverage.
				w(helper, "package value\nimport \"testing\"\nfunc fixture() int { return "+tc.before+" }\nfunc TestExisting(t *testing.T) {}\n")
				w(unused, "package value\nfunc unused() int { return 0 }\n")
				// B1174 restores ALL modified test files, even the selected file.
				// Only an added file retains a new regression on the RED side;
				// a renamed test in a modified file cannot provide fixture RED.
				if tc.name == "modified-selected" {
					w(caller, "package value\nimport \"testing\"\nfunc TestOld(t *testing.T) {}\n")
				}
				b827Commit(t, repo, "base")
				w(helper, "package value\nimport \"testing\"\n// fixed helper\nfunc fixture() int { return addedValue("+tc.after+") }\nfunc TestExisting(t *testing.T) {}\n")
				w(unused, "package value\nfunc unused() int { return 1 }\n")
				// Added test helpers must remain present for RED compilation.
				w("lib/added_test.go", "package value\nfunc addedValue(v int) int { return v }\n")
				w(caller, regression)
			})
			selection := caller
			if tc.name == "case" {
				selection += "::TestFixture"
			}
			code, out, stderr := b827Call(t, home, repo, b827Args(selection)...)
			row, key := b1123SignedProof(t, home)
			if (code == 0) != (tc.proven || tc.red == "GUARD") || row["red"] != tc.red || row["red_kind"] != tc.kind || row["proven"] != tc.proven || tc.green != "" && row["green"] != tc.green {
				t.Fatalf("proof exit=%d row=%v output=%s %s", code, row, out, stderr)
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
			check := func(r gatecheck.Row, want bool) {
				t.Helper()
				result := gatecheck.EvaluateTree(repo, base, gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: caller, Hash: hash(caller)}, {File: helper, Hash: hash(helper)}, {File: unused, Hash: hash(unused)}, {File: "lib/value.go", Hash: hash("lib/value.go")}}, Rows: []gatecheck.Row{r}, Key: key, HighPaths: []any{"lib/value.go"}})
				blocked := func(f string) bool {
					return slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == f })
				}
				if result.Unknown || blocked(caller) == want || blocked(helper) == want || !blocked(unused) || !blocked("lib/value.go") {
					t.Fatalf("covered=%v: %+v", want, result)
				}
			}
			check(row, tc.proven)
			if !tc.proven {
				return
			}
			if row["test_hash"] != hash(caller) || !slices.Equal(row["covers"].([]any), []any{helper, caller}) {
				t.Fatalf("fixture coverage/hash: %v", row)
			}
			for _, field := range []string{"mac", "test_hash", "fixture_base_sha", "fixture_hashes"} {
				bad := gatecheck.Row{}
				for k, v := range row {
					bad[k] = v
				}
				delete(bad, field)
				if field != "mac" {
					var err error
					bad, err = sign.SignRow(bad, key)
					if err != nil {
						t.Fatal(err)
					}
				}
				check(bad, false)
			}
			b462Write(t, filepath.Join(repo, helper), []byte("package value\nfunc fixture() int { return 1 }\n"), 0644)
			check(row, false)
		})
	}
}
