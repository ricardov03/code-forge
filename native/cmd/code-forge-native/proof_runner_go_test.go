package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the real, offline Go tool against a tiny module, including the signed
// proof row and restoration path. No production helper added by B995 is called.
func TestB995GoProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	for _, c := range []struct {
		name, test, base, tip, body, verdict, kind string
		proven                                     bool
	}{
		{"file", "lib/value_test.go", "0", "1", "", "RED", "assertion", true},
		{"multi-file", "lib/value_test.go", "0", "1", "", "RED", "assertion", true},
		{"filtered-file", "lib/value_test.go::TestValue", "0", "1", "", "RED", "assertion", true},
		{"case", "lib/value_test.go::TestValue", "0", "1", "", "RED", "assertion", true},
		{"compile", "lib/value_test.go", "missingSymbol", "1", "", "RED_INVALID", "compile", false},
		{"panic", "lib/value_test.go", "0", "1", `panic("broken")`, "RED_INVALID", "fatal", false},
		{"skip", "lib/value_test.go", "0", "1", `t.Skip("no evidence")`, "RED_INVALID", "error", false},
		{"not-red", "lib/value_test.go", "1", "1", "", "GUARD", "none", false},
		{"not-green", "lib/value_test.go", "0", "2", "", "RED", "assertion", false},
		{"no-tests", "lib/value_test.go", "0", "1", "none", "", "", false},
		{"missing-case", "lib/value_test.go::TestAbsent", "0", "1", "", "", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			testBody := `if Value() != want { t.Fatalf("value=%d want=%d", Value(), want) }`
			if c.body != "" {
				testBody = c.body
			}
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(rel, s string) { b462Write(t, filepath.Join(repo, rel), []byte(s), 0o644) }
				w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
				w("lib/value.go", "package value\nfunc Value() int { return "+c.base+" }\n")
				helperBase := "0"
				if c.name == "not-red" {
					// B1174 also proves repaired fixtures. A GUARD needs
					// passing source AND helper assertions at the base.
					helperBase = "1"
				}
				w("lib/helper_test.go", "package value\nvar want = "+helperBase+"\n")
				w("lib/unrelated_test.go", "package value\nimport \"testing\"\nfunc TestUnrelated(t *testing.T) { t.Fatal(\"must not run\") }\n")
				body := fmt.Sprintf(`package value
import ("os"; "path/filepath"; "strings"; "testing")
func TestMain(m *testing.M) { os.Exit(m.Run()) }
func TestValue(t *testing.T) {
 if os.Getenv("GIT_CONFIG_GLOBAL") != "/dev/null" || os.Getenv("GIT_CONFIG_NOSYSTEM") != "1" || os.Getenv("GOTOOLCHAIN") != "local" { t.Fatal("unclean env") }
 if _, ok := os.LookupEnv("CODE_FORGE_RUN_ID"); ok { t.Fatal("run id leaked") }
 cwd, _ := os.Getwd(); root := filepath.Dir(cwd)
 if !strings.HasPrefix(os.Getenv("HOME"), root+string(os.PathSeparator)) { t.Fatal("HOME outside worktree") }
 %s
}
`, testBody)
				if c.name == "multi-file" {
					body += "\nfunc TestValueOther(t *testing.T) { if Value() != want { t.Fatal(\"other value\") } }\n"
				}
				if c.name == "filtered-file" {
					body += "\nfunc TestValueOther(t *testing.T) { t.Fatal(\"must not run\") }\n"
				}
				if c.body == "none" {
					body = "package value\n"
				}
				w("lib/value_test.go", body)
				b827Commit(t, repo, "Go base")
				w("lib/value.go", "package value\n// tip implementation\nfunc Value() int { return "+c.tip+" }\n")
				// A changed companion _test.go must stay at tip during RED.
				w("lib/helper_test.go", "package value\nvar want = 1\n")
			})
			code, out, stderr := b827Call(t, home, repo, b827Args(c.test)...)
			if c.verdict == "" {
				if code == 0 || !strings.Contains(stderr, "test") {
					t.Fatalf("empty selection accepted: %d %s %s", code, out, stderr)
				}
				if rows := b827Rows(t, home, repo); len(rows) != 0 {
					t.Fatalf("unexpected row %v", rows)
				}
				return
			}
			var got struct {
				Red, RedKind, Green, Runner string
				Proven                      bool
				FailedTests, EnvKeys        []string
			}
			// JSON uses snake_case for these fields.
			var raw map[string]json.RawMessage
			if err := json.Unmarshal([]byte(out), &raw); err != nil {
				t.Fatalf("Go runner unavailable: %d %s %s", code, out, stderr)
			}
			json.Unmarshal(raw["red"], &got.Red)
			json.Unmarshal(raw["red_kind"], &got.RedKind)
			json.Unmarshal(raw["green"], &got.Green)
			json.Unmarshal(raw["runner"], &got.Runner)
			json.Unmarshal(raw["proven"], &got.Proven)
			json.Unmarshal(raw["failed_tests"], &got.FailedTests)
			json.Unmarshal(raw["env_keys"], &got.EnvKeys)
			if got.Red != c.verdict || got.RedKind != c.kind || got.Runner != "go" || got.Proven != c.proven || (code == 0) != (c.proven || c.name == "not-red") {
				t.Fatalf("got %d %s %s", code, out, stderr)
			}
			if c.name == "not-green" && got.Green != "NOT_GREEN" {
				t.Fatalf("bad tip accepted: %s", out)
			}
			wantFailed := "TestValue"
			if c.name == "multi-file" {
				wantFailed += ",TestValueOther"
			}
			if c.proven && (got.Green != "GREEN" || strings.Join(got.FailedTests, ",") != wantFailed) {
				t.Fatalf("bad green/failed tests: %s", out)
			}
			if strings.Join(got.EnvKeys, ",") != "GIT_CONFIG_GLOBAL,GIT_CONFIG_NOSYSTEM,GOTOOLCHAIN,HOME" {
				t.Fatalf("env keys: %s", out)
			}
			rows := b827Rows(t, home, repo)
			wantCovers := `"covers":["lib/value.go"]`
			if c.proven {
				wantCovers = `"covers":["lib/value.go","lib/value_test.go"]`
			}
			if len(rows) != 1 || !strings.Contains(rows[0], `"runner":"go"`) || !strings.Contains(rows[0], wantCovers) {
				t.Fatalf("proof row %v", rows)
			}
			for _, key := range []string{"runner", "red", "red_kind", "green", "proven", "failed_tests", "env_keys"} {
				if !strings.Contains(rows[0], `"`+key+`":`+string(raw[key])) {
					t.Fatalf("row mismatch %s: %v", key, rows)
				}
			}
			source, _ := os.ReadFile(filepath.Join(repo, "lib/value.go"))
			if !strings.Contains(string(source), "return "+c.tip) {
				t.Fatal("source not restored")
			}
			helper, err := os.ReadFile(filepath.Join(repo, "lib/helper_test.go"))
			if err != nil || string(helper) != "package value\nvar want = 1\n" {
				t.Fatalf("companion test not kept: %q %v", helper, err)
			}
			// Test environment dirs must be cleaned after both steps.
			matches, _ := filepath.Glob(filepath.Join(repo, ".code-forge/export/B1/.code-forge/go-proof-home-*"))
			if len(matches) != 0 {
				t.Fatalf("HOME leftovers: %v", matches)
			}
		})
	}
}
