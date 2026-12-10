package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1288SignedDiagnostics(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, kind := range []string{"panic", "compile"} {
		t.Run(kind, func(t *testing.T) {
			want := "undefined: missingB1288"
			base := "func Value() int { return missingB1288 }"
			if kind == "panic" {
				base = "func Value() int { panic(\"b1288 signed panic\") }"
				want = "panic: b1288 signed panic"
			}
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0644) }
				w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
				w("lib/value.go", "package value\n"+base+"\n")
				b827Commit(t, repo, "base")
				w("lib/value.go", "package value\nfunc Value() int { return 7 }\n")
				w("lib/value_test.go", "package value\nimport \"testing\"\nfunc TestAdded(t *testing.T) { if Value()!=7 { t.Fatal(\"value\") } }\n")
			})
			code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/value_test.go")...)
			var got struct {
				Red    string
				Output string `json:"red_output"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("JSON: %v %s %s", err, stdout, stderr)
			}
			if code == 0 || got.Red != "RED_INVALID" || !strings.Contains(got.Output, want) {
				t.Fatalf("signed runner lost %s diagnostic: exit=%d %s %s", kind, code, stdout, stderr)
			}
			if len(got.Output) > 2048 || strings.Count(got.Output, "\n") > 20 {
				t.Fatalf("unbounded output: %q", got.Output)
			}
			rows := b827Rows(t, home, repo)
			if len(rows) != 1 {
				t.Fatalf("rows: %v", rows)
			}
			var row struct {
				Output string `json:"red_output"`
			}
			if err := json.Unmarshal([]byte(rows[0]), &row); err != nil {
				t.Fatal(err)
			}
			if row.Output != got.Output {
				t.Fatalf("signed row lost diagnostics: %s", rows[0])
			}
		})
	}
	// A fixture-only historical proof must preserve the helper while retaining
	// the old product implementation, with or without newly stubbed product API.
	for _, name := range []string{"helper-only", "helper-and-api", "helper-and-product"} {
		added := name != "helper-only"
		t.Run(name, func(t *testing.T) {
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0644) }
				w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
				w("lib/value.go", "package value\nfunc Value() int { return 3 }\n")
				b827Commit(t, repo, "base without helper")
				tip, assertion := "", ""
				if name == "helper-and-api" {
					tip = "func Added() int { return 7 }\n"
					assertion = " || Added()!=7"
				}
				w("lib/value.go", "package value\nfunc Value() int { return 7 }\n"+tip)
				if name == "helper-and-product" {
					w("lib/value.go", "package value\nimport \"example.invalid/proof/lib/newproduct\"\nfunc Value() int { return newproduct.Value() }\n")
					w("lib/newproduct/value.go", "package newproduct\nfunc Value() int { return 7 }\n")
				}
				w("lib/testhelper/value.go", "package testhelper\nfunc Value() *int { n:=7; return &n }\n")
				w("lib/value_test.go", "package value\nimport (\"testing\"; \"example.invalid/proof/lib/testhelper\")\nfunc TestAdded(t *testing.T) { if *testhelper.Value()!=7 { t.Fatal(\"helper\") }; if Value()!=7"+assertion+" { t.Fatal(\"product assertion\") } }\n")
			})
			base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
			b827Commit(t, repo, "tip with helper")
			code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/value_test.go", "--red-base", base)...)
			var got struct {
				Proven  bool
				Red     string
				Kind    string   `json:"red_kind"`
				Symbols []string `json:"stubbed_symbols"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatal(err)
			}
			kind := "assertion"
			if added {
				kind = "stub"
			}
			if code != 0 || !got.Proven || got.Red != "RED" || got.Kind != kind || (len(got.Symbols) > 0) != added {
				t.Fatalf("helper historical proof: %d %s %s", code, stdout, stderr)
			}
			if name == "helper-and-product" && (len(got.Symbols) != 1 || got.Symbols[0] != "lib/newproduct.Value") {
				t.Fatalf("product symbols=%v, want only lib/newproduct.Value", got.Symbols)
			}
		})
	}

}
