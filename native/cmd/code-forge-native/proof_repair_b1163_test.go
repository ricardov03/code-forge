package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1163RepairProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	const file = "lib/value_test.go"
	body := func(name, code string) string {
		return "package value\nimport \"testing\"\nfunc " + name + "(t *testing.T) { " + code + " }\n"
	}
	passing := body("TestValue", `if Value() != 1 { t.Fatal("value") }`)
	failing := body("TestValue", `if Value() != 0 { t.Fatal("old expectation") }`)
	for _, tc := range []struct {
		name, baseTest, tipTest, baseSource, tipSource, label, red, kind, green string
		proven                                                                  bool
	}{
		{"repair", failing, passing, "1", "1", file, "RED", "repair", "GREEN", true},
		{"repair-case", failing, passing, "1", "1", file + "::TestValue", "RED", "repair", "GREEN", true},
		{"base-tree", body("TestValue", `if Value() != helperValue { t.Fatal("base helper expectation") }`), passing, "1", "1", file, "RED", "repair", "GREEN", true},
		{"repair-tip-fails", failing, passing, "1", "2", file, "RED", "repair", "NOT_GREEN", false},
		{"test-only", failing, passing, "1", "", file, "RED", "repair", "GREEN", true},
		{"mixed-base", failing + "func TestSibling(t *testing.T) {}\n", passing + "func TestSibling(t *testing.T) {}\n", "1", "1", file, "RED_INVALID", "error", "", false},
		{"mixed-case", failing + "func TestSibling(t *testing.T) {}\n", passing + "func TestSibling(t *testing.T) {}\n", "1", "1", file + "::TestValue", "RED", "repair", "GREEN", true},
		{"base-passes", passing, passing + "// comment\n", "1", "1", file, "GUARD", "none", "GREEN", false},
		{"new-file", "", passing, "1", "1", file, "GUARD", "none", "GREEN", false},
		{"new-file-test-only", "", passing, "1", "", file, "GUARD", "none", "GREEN", false},
		{"renamed", failing, body("TestRenamed", `if Value() != 1 { t.Fatal("value") }`), "1", "1", file, "GUARD", "none", "GREEN", false},
		{"added-name", failing, passing + "func TestNew(t *testing.T) {}\n", "1", "1", file, "GUARD", "none", "GREEN", false},
		{"base-build-error", body("TestValue", `if missing != 0 { t.Fatal("bad") }`), passing, "1", "1", file, "RED_INVALID", "compile", "", false},
		{"base-panic", body("TestValue", `panic("before assertion")`), passing, "1", "1", file, "RED_INVALID", "fatal", "", false},
		{"base-skipped", body("TestValue", `t.Skip("not evidence")`), passing, "1", "1", file, "RED_INVALID", "error", "", false},
		{"tip-fails", failing, failing + "// changed\n", "1", "1", file, "RED", "assertion", "NOT_GREEN", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(f, text string) { b462Write(t, filepath.Join(repo, f), []byte(text), 0644) }
				w("go.mod", "module example.invalid/repair\n\ngo 1.22\n")
				w("lib/value.go", "package value\nfunc Value() int { return "+tc.baseSource+" }\n")
				if tc.baseTest != "" {
					w(file, tc.baseTest)
				}
				if tc.name == "base-tree" {
					w("lib/helper_test.go", "package value\nvar helperValue = 0\n")
				}
				b827Commit(t, repo, "base")
				if tc.name == "base-tree" {
					w("lib/helper_test.go", "package value\nvar helperValue = 1\n")
				}
				if tc.tipSource != "" {
					w("lib/value.go", "package value\n// tip\nfunc Value() int { return "+tc.tipSource+" }\n")
				}
				w(file, tc.tipTest)
			})
			code, out, stderr := b827Call(t, home, repo, b827Args(tc.label)...)
			if (code == 0) != (tc.proven || tc.red == "GUARD") {
				t.Fatalf("exit %d: %s %s", code, out, stderr)
			}
			row, key := b1123SignedProof(t, home)
			for k, want := range map[string]any{"red": tc.red, "red_kind": tc.kind, "proven": tc.proven} {
				if row[k] != want {
					t.Fatalf("%s=%v want %v: %s %s", k, row[k], want, out, stderr)
				}
			}
			if tc.green != "" && row["green"] != tc.green {
				t.Fatalf("green=%v: %s", row["green"], out)
			}
			hash, err := gitx.ContentHash(repo, file)
			if err != nil {
				t.Fatal(err)
			}
			if tc.proven {
				if !reflect.DeepEqual(row["covers"], []any{file}) || row["repair_base_sha"] != strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD")) || row["repair_tip_test_hash"] != hash || !reflect.DeepEqual(row["repair_test_names"], []any{"TestValue"}) || row["repair_base_test_hash"] == nil {
					t.Fatalf("repair evidence/coverage: %v", row)
				}
			}
			result := gatecheck.EvaluateTree(repo, strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD")), gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: file, Hash: hash}, {File: "lib/value.go", Hash: "source"}}, Rows: []gatecheck.Row{row}, Key: key, HighPaths: []any{"lib/value.go"}})
			if result.Unknown || slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == file }) == tc.proven {
				t.Fatalf("close coverage: %+v", result)
			}
			if !slices.ContainsFunc(result.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == "lib/value.go" }) && tc.proven {
				t.Fatalf("repair covered production source: %+v", result)
			}
			if tc.proven {
				for _, field := range []string{"repair_base_sha", "repair_base_test_hash", "repair_tip_test_hash"} {
					invalid := gatecheck.Row{}
					for k, v := range row {
						invalid[k] = v
					}
					invalid[field] = strings.Repeat("0", 64)
					invalid, err = sign.SignRow(invalid, key)
					if err != nil {
						t.Fatal(err)
					}
					check := gatecheck.EvaluateTree(repo, strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD")), gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: file, Hash: hash}}, Rows: []gatecheck.Row{invalid}, Key: key})
					if !slices.ContainsFunc(check.Blockers, func(b gatecheck.Blocker) bool { return b.Code == "unproven" && b.File == file }) {
						t.Fatalf("accepted incorrect %s: %+v", field, check)
					}
				}
			}
			got, err := os.ReadFile(filepath.Join(repo, file))
			if err != nil || string(got) != tc.tipTest {
				t.Fatalf("tip test changed: %s %v", got, err)
			}
		})
	}
}
