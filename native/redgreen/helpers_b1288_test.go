package redgreen

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1288Write(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func b1288Run(t *testing.T, dir string) (Result, bool, string) {
	t.Helper()
	cmd := testexec.Slow(t, "go", "test", "-json", "-p", "2", "-count=1", "-run", "^TestFixture$", "./pkg")
	cmd.Dir, cmd.Env = dir, GoEnv(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return Read(stdout.String(), stderr.String(), []string{"TestFixture"}, false), err == nil, stdout.String() + stderr.String()
}

func TestB1288TestHelperCopiedWhole(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, external := range []bool{false, true} {
		name := "internal"
		if external {
			name = "external"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			base, tip := filepath.Join(root, "base"), filepath.Join(root, "tip")
			pkg, call := "unit", "Value()"
			imports := `"testing"; "example.invalid/b1288/helper"`
			if external {
				pkg, call = "unit_test", "unit.Value()"
				imports += `; "example.invalid/b1288/pkg"`
			}
			for _, dir := range []string{base, tip} {
				b1288Write(t, dir, "go.mod", "module example.invalid/b1288\n\ngo 1.22\n")
				b1288Write(t, dir, "pkg/value_test.go", "package "+pkg+"\nimport ("+imports+")\nfunc TestFixture(t *testing.T) { if *helper.Value() != 7 { t.Fatal(\"helper body/init/embed/dependency lost\") }; if "+call+" != 7 { t.Fatal(\"product assertion\") } }\n")
			}
			b1288Write(t, base, "pkg/value.go", "package unit\nfunc Value() int { return 3 }\n")
			b1288Write(t, tip, "pkg/value.go", "package unit\nfunc Value() int { return 7 }\n")
			b1288Write(t, tip, "helper/value.go", `package helper
import (_ "embed"; "example.invalid/b1288/helperdep")
//go:embed assets/value.txt
var asset string
var value int
func init() { if asset == "seven" { value = helperdep.Value() } }
func Value() *int { return &value }
`)
			b1288Write(t, tip, "helper/assets/value.txt", "seven")
			b1288Write(t, tip, "helperdep/value.go", "package helperdep\nfunc Value() int { return 7 }\n")
			stubs, err := Prepare(base, tip, "./pkg")
			if err != nil {
				t.Fatal(err)
			}
			defer stubs.Cleanup()
			result, clean, output := b1288Run(t, base)
			verdict, _ := result.Verdict([]string{"TestFixture"}, clean, false)
			if verdict != "RED" || !strings.Contains(output, "product assertion") || strings.Contains(output, "helper body/init/embed/dependency lost") {
				t.Fatalf("helper must preserve a real base assertion: %s\n%s", verdict, output)
			}
			if _, clean, output := b1288Run(t, tip); !clean {
				t.Fatalf("tip: %s", output)
			}
			stubs.Cleanup()
			if _, err := os.Stat(filepath.Join(base, "helper", "value.go")); !os.IsNotExist(err) {
				t.Fatalf("copied helper remains: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(base, "pkg/value.go"))
			if err != nil || !strings.Contains(string(data), "return 3") {
				t.Fatalf("base implementation changed: %s %v", data, err)
			}
		})
	}
}

func TestB1288ProductPackageStillStubbed(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, mode := range []string{"direct", "shared", "shared-api", "new-root", "existing-helper"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			base, tip := filepath.Join(root, "base"), filepath.Join(root, "tip")
			for _, dir := range []string{base, tip} {
				b1288Write(t, dir, "go.mod", "module example.invalid/b1288\n\ngo 1.22\n")
			}
			production := "package unit\nimport \"example.invalid/b1288/product\"\nfunc Value() int { return product.Value() }\n"
			body := "if Value() != 0 { t.Fatal(\"product implementation copied\") }"
			imports := `"testing"`
			if mode == "new-root" {
				production = "package unit\nfunc Value() int { return 7 }\n"
			}
			if mode == "existing-helper" {
				production = "package unit\nfunc Value() int { return 3 }\n"
				b1288Write(t, base, "helper/value.go", "package helper\nfunc Value() int { return 3 }\n")
				b1288Write(t, tip, "helper/value.go", "package helper\nfunc Value() int { return 7 }; func Added() int { return 7 }\n")
				imports += `; "example.invalid/b1288/helper"`
				body = "if helper.Value() != 3 || helper.Added() != 0 { t.Fatal(\"existing helper implementation copied\") }"
			}
			if mode == "shared" || mode == "shared-api" {
				imports += `; "example.invalid/b1288/helper"`
				body += "; if helper.Value() != 0 { t.Fatal(\"shared product dependency copied\") }"
				b1288Write(t, tip, "helper/value.go", "package helper\nimport \"example.invalid/b1288/product\"\nfunc Value() int { return product.Value() }\n")
			}
			if mode != "new-root" {
				b1288Write(t, base, "pkg/value.go", production)
			}
			b1288Write(t, tip, "pkg/value.go", production)
			b1288Write(t, tip, "product/value.go", "package product\nfunc Value() int { return 7 }\n")
			if mode == "shared-api" {
				b1288Write(t, base, "product/value.go", "package product\nfunc Value() int { return 0 }\n")
				b1288Write(t, tip, "product/value.go", "package product\nfunc Value() int { return 0 }; func Added() int { return 7 }\n")
				b1288Write(t, tip, "helper/value.go", "package helper\nimport \"example.invalid/b1288/product\"\nfunc Value() int { return product.Added() }\n")
			}
			for _, dir := range []string{base, tip} {
				b1288Write(t, dir, "pkg/value_test.go", "package unit\nimport ("+imports+")\nfunc TestFixture(t *testing.T) { "+body+" }\n")
			}
			stubs, err := Prepare(base, tip, "./pkg")
			if err != nil {
				t.Fatal(err)
			}
			defer stubs.Cleanup()
			if _, clean, out := b1288Run(t, base); !clean {
				t.Fatalf("product must stay zero-valued: %s", out)
			}
		})
	}
}

func TestB1288ResultCarriesPanicText(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, kind := range []string{"panic", "compile"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			b1288Write(t, dir, "go.mod", "module example.invalid/b1288\n\ngo 1.22\n")
			source, want := "package unit\nfunc Value() int { return missingB1288 }\n", "undefined: missingB1288"
			if kind == "panic" {
				source, want = "package unit\nfunc Value() int { panic(\"b1288 panic detail\") }\n", "panic: b1288 panic detail"
			}
			b1288Write(t, dir, "pkg/value.go", source)
			b1288Write(t, dir, "pkg/value_test.go", "package unit\nimport \"testing\"\nfunc TestFixture(t *testing.T) { Value() }\n")
			result, _, _ := b1288Run(t, dir)
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			diagnostic, _ := fields["output"].(string)
			if !strings.Contains(diagnostic, want) {
				t.Fatalf("missing %s diagnostics in result %s", kind, data)
			}
			if len(diagnostic) > 2048 || strings.Count(diagnostic, "\n") > 20 {
				t.Fatalf("unbounded diagnostic: %d bytes", len(diagnostic))
			}
		})
	}
	// Exercise both bounds without launching another process.
	for _, text := range []string{strings.Repeat("long compiler line", 300), strings.Repeat("compiler line\n", 100)} {
		data, _ := json.Marshal(Read(text, "", nil, false))
		var fields map[string]any
		_ = json.Unmarshal(data, &fields)
		output, _ := fields["output"].(string)
		if output == "" || len(output) > 2048 || strings.Count(output, "\n") > 20 {
			t.Fatalf("diagnostic bounds: %q", output)
		}
	}
}
