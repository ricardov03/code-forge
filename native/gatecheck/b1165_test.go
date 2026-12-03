package gatecheck

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1165HelperProof(t *testing.T) {
	const helper = "helper_test.go"
	const caller = "caller_test.go"
	const callerText = "package fixture\nimport \"testing\"\nfunc TestCaller(t *testing.T) { if shared() != 1 { t.Fatal(\"value\") } }\n"
	for _, name := range []string{"assertion", "stub", "repair", "changed-helper", "other-block", "case-selection", "two-callers", "uncovered-caller", "no-caller", "declares-test", "declares-benchmark", "declares-fuzz", "declares-example", "unsigned", "wrong-run", "stale-hash", "missing-hash", "guard", "unproven", "not-green", "wrong-selection", "missing-covers", "bad-stub", "stale-helper", "other-package", "shadowed", "comment-only", "variable", "type", "method", "parse-error"} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, err := gitx.Run(repo, args...)
				if err != nil {
					t.Fatalf("git %v: %v", args, err)
				}
				return strings.TrimSpace(out)
			}
			write := func(file, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, file), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			hash := func(file string) string {
				t.Helper()
				h, err := gitx.ContentHash(repo, file)
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			git("init", "-q")
			write(caller, callerText)
			if name == "changed-helper" {
				write(helper, "package fixture\nfunc shared() int { return 0 }\n")
			}
			git("add", ".")
			git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "base")
			base := git("rev-parse", "HEAD")
			helperText := "package fixture\nfunc shared() int { return 1 }\n"
			switch name {
			case "declares-test":
				helperText = "package fixture\nimport \"testing\"\nfunc shared() int { return 1 }\nfunc TestLocal(t *testing.T) {}\n"
			case "declares-benchmark":
				helperText += "func BenchmarkLocal() {}\n"
			case "declares-fuzz":
				helperText += "func FuzzLocal() {}\n"
			case "declares-example":
				helperText += "func ExampleLocal() {}\n"
			case "no-caller", "comment-only":
				write(caller, "package fixture\n// shared()\n")
			case "shadowed":
				write(caller, "package fixture\nfunc local() { shared := func() int { return 1 }; _ = shared() }\n")
			case "other-package":
				write(caller, strings.Replace(callerText, "package fixture", "package fixture_test", 1))
			case "variable":
				helperText = "package fixture\nvar shared = 1\n"
				write(caller, "package fixture\nvar use = shared\n")
			case "type":
				helperText = "package fixture\ntype shared struct{}\n"
				write(caller, "package fixture\nvar use shared\n")
			case "method":
				helperText = "package fixture\ntype item struct{}\nfunc (item) shared() int { return 1 }\n"
				write(caller, "package fixture\nfunc use(v item) int { return v.shared() }\n")
			case "parse-error":
				write("broken_test.go", "package fixture\nfunc broken(")
			}
			write(helper, helperText)
			key := []byte(strings.Repeat("k", 32))
			raw := Row{"run": "r1", "block": "B1", "event": "proof", "step": "red-green", "test": caller, "runner": "go", "mechanism": "revert", "red": "RED", "red_kind": "assertion", "green": "GREEN", "proven": true, "covers": []any{caller}, "test_hash": hash(caller)}
			switch name {
			case "stub":
				raw["red_kind"] = "stub"
				raw["classification"] = "new_api"
				raw["stubbed_symbols"] = []any{"Value"}
			case "repair":
				raw["red_kind"] = "repair"
				raw["repair_base_sha"] = base
				raw["repair_base_test_hash"] = fmt.Sprintf("%x", sha256.Sum256([]byte(callerText)))
				raw["repair_tip_test_hash"] = hash(caller)
				raw["repair_test_names"] = []any{"TestCaller"}
				delete(raw, "test_hash")
			case "other-block":
				raw["block"] = "B0"
			case "case-selection":
				raw["test"] = caller + "::TestCaller"
			case "wrong-run":
				raw["run"] = "other"
			case "stale-hash":
				raw["test_hash"] = strings.Repeat("0", 64)
			case "missing-hash":
				delete(raw, "test_hash")
			case "guard":
				raw["red"] = "GUARD"
				raw["proven"] = false
			case "unproven":
				raw["proven"] = false
			case "not-green":
				raw["green"] = "NOT_GREEN"
			case "wrong-selection":
				raw["test"] = "elsewhere_test.go"
			case "missing-covers":
				raw["covers"] = []any{}
			case "bad-stub":
				raw["red_kind"] = "stub"
			}
			signed, err := sign.SignRow(raw, key)
			if err != nil {
				t.Fatal(err)
			}
			if name == "unsigned" {
				signed["mac"] = "invalid"
			}
			rows := []Row{signed}
			if name == "two-callers" || name == "uncovered-caller" {
				write("second_test.go", strings.Replace(callerText, "TestCaller", "TestSecond", 1))
				if name == "two-callers" {
					copy := Row{}
					for k, v := range raw {
						copy[k] = v
					}
					copy["test"] = "second_test.go"
					copy["test_hash"] = hash("second_test.go")
					copy["covers"] = []any{"second_test.go"}
					row, e := sign.SignRow(copy, key)
					if e != nil {
						t.Fatal(e)
					}
					rows = append(rows, row)
				}
			}
			helperHash := hash(helper)
			if name == "stale-helper" {
				helperHash = "old"
			}
			result := EvaluateTree(repo, base, Input{Run: "r1", Block: "B1", ProofFiles: []File{{File: helper, Hash: helperHash}}, Rows: rows, Key: key})
			want := name == "assertion" || name == "stub" || name == "repair" || name == "changed-helper" || name == "other-block" || name == "case-selection" || name == "two-callers" || name == "variable" || name == "type" || name == "method"
			if result.Unknown || want && len(result.Blockers) != 0 || !want && (len(result.Blockers) != 1 || result.Blockers[0].Code != "unproven" || result.Blockers[0].File != helper) {
				t.Fatalf("covered=%v result=%+v", want, result)
			}
			if name == "uncovered-caller" && !strings.Contains(result.Blockers[0].Detail, "second_test.go") {
				t.Fatalf("missing caller not named: %+v", result)
			}
			if name == "no-caller" && !strings.Contains(result.Blockers[0].Detail, "no caller") {
				t.Fatalf("missing reason: %+v", result)
			}
		})
	}
}
