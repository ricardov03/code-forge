package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// Both public Go proof entry points run the same offline git fixtures. Building
// cf-redgreen here also makes the old-tool red proof exercise the old binary.
func TestB1103GoProofParity(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	tool := filepath.Join(t.TempDir(), "cf-redgreen")
	build := testexec.Slow(t, "go", "build", "-trimpath", "-o", tool, "../cf-redgreen")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build tool: %v %s", err, out)
	}
	for _, c := range []struct {
		name, base, tip, body, kind string
		proven                      bool
	}{
		{"new-package", "", "func Value() int { return 7 }", "if Value() != 7 { t.Fatal(\"value\") }", "new_package", true},
		{"vacuous", "", "func Value() int { return 7 }", "_ = Value()", "new_package", false},
		{"new-api", "func Old() int { return 3 }", "func Old() int { return 3 }; func Value() int { return 7 }", "if Value() != 7 { t.Fatal(\"value\") }", "new_api", true},
		{"typo", "func Old() int { return 3 }", "func Old() int { return 3 }; func Value() int { return 7 }", "if Vaule() != 7 { t.Fatal(\"value\") }", "", false},
		{"unrelated-base-error", "func Old() int { return broken }", "func Old() int { return 3 }; func Value() int { return 7 }", "if Value() != 7 { t.Fatal(\"value\") }", "", false},
		{"stub-panic", "", "func Value() *int { n := 7; return &n }", "if *Value() != 7 { t.Fatal(\"value\") }", "new_package", false},
		{"stub-skip", "", "func Value() int { return 7 }", "if Value() == 0 { t.Skip(\"no evidence\") }", "new_package", false},
		{"var-initializer", "", "var V = 7; func Value() int { return V }", "if V != 7 { t.Fatal(\"initializer was code\") }", "new_package", true},
		{"infer-before-stubbing", "", "import \"bytes\"\nfunc Value() int { _ = bytes.NewBuffer(nil); return 7 }; var V = 7", "if V != 7 { t.Fatal(\"initializer\") }", "new_package", true},
		{"method-and-type", "func Old() int { return 3 }", "func Old() int { return 3 }; type Added struct{}; func (Added) Value() int { return 7 }", "if (Added{}).Value() != 7 { t.Fatal(\"method\") }", "new_api", true},
		{"embed", "", "import _ \"embed\"\n//go:embed asset.txt\nvar asset string\nfunc Value() string { return asset }", "if asset != \"hello\" { t.Fatal(\"embed\") }", "new_package", true},
		{"later-constant", "func Old() int { return 3 }", "const (A = iota; B)\nfunc Value() int { return 7 }", "if Value() != B+6 { t.Fatal(\"constant\") }", "new_api", true},
		{"mixed-constant-group", "const A = 0", "const (A = iota; B)\nfunc Value() int { return 7 }", "if Value() != B+6 { t.Fatal(\"constant\") }", "new_api", true},
		{"later-variable", "func Old() int { return 3 }", "var _, B = 3, 7", "if B != 7 { t.Fatal(\"variable\") }", "new_api", true},
		{"versioned-import", "func Old() int { return 3 }", "import \"example.invalid/proof/lib/dep/v2\"\nfunc Value() actual.Number { return 7 }", "if Value() != 7 { t.Fatal(\"import name\") }", "new_api", true},
		{"imported-new-api", "func Old() int { return 3 }", "func Old() int { return 3 }", "if actual.Added() != 7 { t.Fatal(\"imported API\") }", "new_api", true},
		{"imported-new-type", "func Old() int { return 3 }", "import \"example.invalid/proof/lib/dep/v2\"\nfunc Value() actual.Added { return 7 }", "if Value() != 7 { t.Fatal(\"imported type\") }", "new_api", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0o644) }
				w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
				if c.name == "versioned-import" || strings.HasPrefix(c.name, "imported-new-") {
					w("lib/dep/v2/type.go", "package actual\ntype Number int\n")
				}
				if c.base != "" {
					w("lib/value.go", "package value\n"+c.base+"\n")
				}
				b827Commit(t, repo, "base")
				if c.name == "imported-new-api" {
					w("lib/dep/v2/type.go", "package actual\ntype Number int\nfunc Added() int { return 7 }\n")
				}
				if c.name == "imported-new-type" {
					w("lib/dep/v2/type.go", "package actual\ntype Number int\ntype Added int\n")
				}
				w("lib/value.go", "package value\n"+c.tip+"\n")
				w("lib/asset.txt", "hello")
				imports := "import \"testing\"\n"
				if c.name == "imported-new-api" {
					imports = "import (\"testing\";\"example.invalid/proof/lib/dep/v2\")\n"
				}
				w("lib/value_test.go", "package value\n"+imports+"func TestAdded(t *testing.T) { "+c.body+" }\n")
			})
			base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
			outFile := filepath.Join(t.TempDir(), "result.json")
			cmd := testexec.Slow(t, tool, "--base", base, "--out", outFile, "lib/value_test.go")
			cmd.Dir = repo
			output, toolErr := cmd.CombinedOutput()
			data, err := os.ReadFile(outFile)
			if err != nil {
				t.Fatalf("tool: %v %s: %v", toolErr, output, err)
			}
			var maint struct{ Verdict string }
			if err := json.Unmarshal(data, &maint); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/value_test.go")...)
			var got struct {
				Proven         bool
				Red            string
				RedKind        string `json:"red_kind"`
				Classification string
				Symbols        []string `json:"stubbed_symbols"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("proof: %d %s %s: %v", code, stdout, stderr, err)
			}
			if got.Proven != c.proven || (maint.Verdict == "PROVEN") != c.proven || (code == 0) != c.proven || (toolErr == nil) != c.proven {
				t.Fatalf("verdict mismatch want proven=%v: cf-redgreen %s; proof %d %s %s", c.proven, output, code, stdout, stderr)
			}
			if !c.proven && (got.Red != "RED_INVALID" || maint.Verdict != "RED_INVALID") {
				t.Fatalf("invalid evidence accepted: %s %s", output, stdout)
			}
			if c.proven && (got.RedKind != "stub" || got.Classification != c.kind || len(got.Symbols) == 0) {
				t.Fatalf("missing stub evidence: %s", stdout)
			}
			rows := b827Rows(t, home, repo)
			if len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
			if c.proven && (!strings.Contains(rows[0], `"red_kind":"stub"`) || !strings.Contains(rows[0], `"stubbed_symbols":`)) {
				t.Fatalf("ledger lost stub evidence: %v", rows)
			}
			source, _ := os.ReadFile(filepath.Join(repo, "lib/value.go"))
			if string(source) != "package value\n"+c.tip+"\n" {
				t.Fatalf("tip changed: %s", source)
			}
			matches, _ := filepath.Glob(filepath.Join(repo, ".code-forge/export/B1/lib/zz_cf_redgreen*"))
			if len(matches) != 0 {
				t.Fatalf("stub leftovers %v", matches)
			}
			t.Logf("%s: cf-redgreen=%s proof proven=%v red_kind=%s", c.name, maint.Verdict, got.Proven, got.RedKind)
		})
	}
}
