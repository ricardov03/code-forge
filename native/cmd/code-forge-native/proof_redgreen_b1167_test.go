package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1167SelectedTestHash(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	const caller = "lib/value_test.go"
	const helper = "lib/helper_test.go"
	const callerText = "package value\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value() != expected() { t.Fatal(\"value\") } }\n"
	for _, kind := range []string{"assertion", "stub"} {
		for _, selection := range []string{caller, caller + "::TestValue"} {
			t.Run(kind+"/"+selection, func(t *testing.T) {
				home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
					w := func(file, text string) { b462Write(t, filepath.Join(repo, file), []byte(text), 0644) }
					w("go.mod", "module example.invalid/hash\n\ngo 1.22\n")
					base := "func Value() int { return 0 }"
					if kind == "stub" {
						base = "func Old() int { return 0 }"
					}
					w("lib/value.go", "package value\n"+base+"\n")
					b827Commit(t, repo, "base")
					w("lib/value.go", "package value\nfunc Value() int { return 1 }\n")
					w(caller, callerText)
					w(helper, "package value\nfunc expected() int { return 1 }\n")
				})
				code, out, stderr := b827Call(t, home, repo, b827Args(selection)...)
				if code != 0 {
					t.Fatalf("proof: %d %s %s", code, out, stderr)
				}
				row, key := b1123SignedProof(t, home)
				hash, err := gitx.ContentHash(repo, caller)
				if err != nil {
					t.Fatal(err)
				}
				var output map[string]any
				if err := json.Unmarshal([]byte(out), &output); err != nil {
					t.Fatal(err)
				}
				if row["test"] != selection || row["red_kind"] != kind || row["proven"] != true || row["test_hash"] != hash || output["test_hash"] != hash {
					t.Fatalf("selected test hash missing from signed proof or JSON: row=%v output=%v", row, output)
				}
				helperHash, err := gitx.ContentHash(repo, helper)
				if err != nil {
					t.Fatal(err)
				}
				base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
				check := func(proof gatecheck.Row, covered bool) {
					t.Helper()
					result := gatecheck.EvaluateTree(repo, base, gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: helper, Hash: helperHash}}, Rows: []gatecheck.Row{proof}, Key: key})
					if result.Unknown || covered && len(result.Blockers) != 0 || !covered && (len(result.Blockers) != 1 || result.Blockers[0].Code != "unproven" || result.Blockers[0].File != helper || !strings.Contains(result.Blockers[0].Detail, caller)) {
						t.Fatalf("helper covered=%v: %+v", covered, result)
					}
				}
				check(row, true)
				legacy := gatecheck.Row{}
				for k, v := range row {
					legacy[k] = v
				}
				delete(legacy, "test_hash")
				legacy, err = sign.SignRow(legacy, key)
				if err != nil {
					t.Fatal(err)
				}
				check(legacy, false)
				// The signed hash remains valid evidence for the old bytes only.
				b462Write(t, filepath.Join(repo, caller), []byte(callerText+"// changed after proof\n"), 0644)
				check(row, false)
			})
		}
	}
}
