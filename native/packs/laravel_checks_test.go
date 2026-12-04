package packs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b833Write(t *testing.T, dir, name, body string, mode os.FileMode) {
	t.Helper()
	f := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(f), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}
func b833Pack(t *testing.T) *Pack {
	t.Helper()
	p, err := Load("laravel")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func b833PHP(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("php")
	if err != nil {
		t.Skip("php is not on PATH; PHP fixture execution/lint skipped")
	}
	return p
}
func b833Copy(t *testing.T, p *Pack, dir, name string) {
	t.Helper()
	b, err := p.ReadAsset(name)
	if err != nil {
		t.Fatal(err)
	}
	b833Write(t, dir, name, string(b), 0644)
}
func b833Run(t *testing.T, dir, command string) (string, error) {
	t.Helper()
	cmd := testexec.Command(t, "sh", "-c", command)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "CODE_FORGE_RUN_ID=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}
func TestB833PHPStanRefusesBaseline(t *testing.T) {
	b833PHP(t)
	p := b833Pack(t)
	dir := t.TempDir()
	b833Copy(t, p, dir, "scripts/code-forge/phpstan.php")
	b833Write(t, dir, "vendor/bin/phpstan", "#!/bin/sh\nprintf '%s\\n' \"$*\" > phpstan-called\n", 0755)
	s, err := p.Select(nil)
	if err != nil {
		t.Fatal(err)
	}
	command := ""
	for _, c := range s.Checks {
		if c.ID == "phpstan" {
			command = c.Command
		}
	}
	if command == "" {
		t.Fatal("PHPStan check missing")
	}
	b833Write(t, dir, "phpstan-baseline.neon", "parameters: {}\n", 0644)
	if out, err := b833Run(t, dir, command); err == nil || !strings.Contains(out, "baseline") {
		t.Fatalf("baseline not refused: %s %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "phpstan-called")); !os.IsNotExist(err) {
		t.Fatalf("phpstan ran before baseline refusal: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "phpstan-baseline.neon")); err != nil {
		t.Fatal(err)
	}

	b833Write(t, dir, "baseline-target.txt", "parameters: {}\n", 0644)
	if err := os.Symlink(filepath.Join(dir, "baseline-target.txt"), filepath.Join(dir, "phpstan-baseline.neon")); err != nil {
		t.Fatal(err)
	}
	if out, err := b833Run(t, dir, command); err == nil || !strings.Contains(out, "baseline") {
		t.Fatalf("symlink baseline not refused: %s %v", out, err)
	}
	if err := os.Remove(filepath.Join(dir, "phpstan-baseline.neon")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	b833Write(t, outside, "linked.neon", "includes:\n - phpstan-baseline.neon\n", 0644)
	if err := os.Symlink(filepath.Join(outside, "linked.neon"), filepath.Join(dir, "phpstan.neon")); err != nil {
		t.Fatal(err)
	}
	if out, err := b833Run(t, dir, command); err == nil || !strings.Contains(out, "baseline") {
		t.Fatalf("symlink config not refused: %s %v", out, err)
	}
	if err := os.Remove(filepath.Join(dir, "phpstan.neon")); err != nil {
		t.Fatal(err)
	}
	b833Write(t, dir, "phpstan.neon", "includes:\n - nested/rules.neon\nparameters:\n paths: [app]\n", 0644)
	b833Write(t, dir, "nested/rules.neon", "includes:\n - phpstan-baseline.neon\n", 0644)
	if out, err := b833Run(t, dir, command); err == nil || !strings.Contains(out, "baseline") {
		t.Fatalf("included baseline not refused: %s %v", out, err)
	}
	b833Write(t, dir, "nested/rules.neon", "parameters: {}\n", 0644)
	if out, err := b833Run(t, dir, command); err != nil {
		t.Fatalf("clean analysis: %s %v", out, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "phpstan-called"))
	if err != nil || strings.TrimSpace(string(got)) != "analyse --level=6" {
		t.Fatalf("phpstan invocation %q: %v", got, err)
	}
	b833Write(t, dir, "vendor/bin/phpstan", "#!/bin/sh\nexit 7\n", 0755)
	if out, err := b833Run(t, dir, command); err == nil {
		t.Fatalf("analysis failure ignored: %s", out)
	}
}
func TestB833PHPTemplatesLint(t *testing.T) {
	php := b833PHP(t)
	p := b833Pack(t)
	// Lint the union from all entries, including currently unselected branches.
	var templates []string
	seen := map[string]bool{}
	for _, entry := range p.Packages {
		for _, name := range entry.Templates {
			if !seen[name] {
				templates = append(templates, name)
				seen[name] = true
			}
		}
	}
	dir := t.TempDir()
	count := 0
	for _, name := range templates {
		if !strings.HasSuffix(name, ".php") {
			continue
		}
		b833Copy(t, p, dir, name)
		cmd := testexec.Command(t, php, "-l", filepath.Join(dir, name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %s %v", name, out, err)
		}
		count++
	}
	if count < 8 {
		t.Fatalf("expected arch and check templates, got %d", count)
	}
}
func TestB833BoostAndTypesChecks(t *testing.T) {
	b833PHP(t)
	p := b833Pack(t)
	dir := t.TempDir()
	for _, f := range []string{"scripts/code-forge/boost-mcp.php", "scripts/code-forge/types-drift.php"} {
		b833Copy(t, p, dir, f)
	}
	command := "php scripts/code-forge/boost-mcp.php"
	if out, err := b833Run(t, dir, command); err == nil {
		t.Fatalf("missing MCP passed: %s", out)
	}
	b833Write(t, dir, ".mcp.json", `{"mcpServers":{"laravel-boost":{"command":"php","args":["artisan","boost:mcp"]}}}`, 0644)
	if out, err := b833Run(t, dir, command); err != nil {
		t.Fatalf("registered Boost: %s %v", out, err)
	}
	b833Write(t, dir, ".mcp.json", `{"mcpServers":{"laravel-boost":{"command":"echo","args":["artisan","boost:mcp"]}}}`, 0644)
	if out, err := b833Run(t, dir, command); err == nil {
		t.Fatalf("wrong MCP passed: %s", out)
	}
	b833Write(t, dir, "artisan", "<?php file_put_contents('resources/js/types/generated.d.ts', getenv('B833_GENERATED') ?: 'same');", 0644)
	b833Write(t, dir, "resources/js/types/generated.d.ts", "same", 0644)
	if out, err := b833Run(t, dir, "php scripts/code-forge/types-drift.php"); err != nil {
		t.Fatalf("stable types: %s %v", out, err)
	}
	b833Write(t, dir, "resources/js/types/generated.d.ts", "old", 0644)
	if out, err := b833Run(t, dir, "php scripts/code-forge/types-drift.php"); err == nil {
		t.Fatalf("types drift passed: %s", out)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "resources/js/types/generated.d.ts"))
	if string(got) != "old" {
		t.Fatalf("drift check mutated tracked output: %q", got)
	}
}

func TestB833SanctumExpiry(t *testing.T) {
	b833PHP(t)
	p := b833Pack(t)
	dir := t.TempDir()
	b833Copy(t, p, dir, "scripts/code-forge/sanctum-expiry.php")
	b833Write(t, dir, "vendor/autoload.php", "<?php function config($key) { return json_decode(getenv('B833_EXPIRY'), true); }", 0644)
	b833Write(t, dir, "bootstrap/app.php", "<?php return new class { function make($class) { return new class { function bootstrap() {} }; } };", 0644)
	for _, tc := range []struct {
		value string
		want  bool
	}{{"null", false}, {"0", false}, {"-1", false}, {`"90"`, true}, {`"129601"`, false}, {"true", false}, {"129601", false}, {"60", true}, {"129600", true}} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("B833_EXPIRY", tc.value)
			out, err := b833Run(t, dir, "php scripts/code-forge/sanctum-expiry.php")
			if (err == nil) != tc.want {
				t.Fatalf("expiry %s: %s %v", tc.value, out, err)
			}
		})
	}
}

func TestB833MoneyMigrationChecks(t *testing.T) {
	b833PHP(t)
	p := b833Pack(t)
	dir := t.TempDir()
	b833Copy(t, p, dir, "scripts/code-forge/money-migrations.php")
	command := `php -r 'require "scripts/code-forge/money-migrations.php"; $errors=cfMoneyMigrationErrors("database/migrations"); echo json_encode($errors); exit(count($errors) === 0 ? 0 : 1);'`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"valid", "$t->bigInteger('amount_minor'); $t->char('amount_currency', 3); $t->decimal('feedback_score'); $t->float('total_weight');", true},

		{"separate_tables", "Schema::create('a', function ($t) { $t->bigInteger('price_minor'); }); Schema::create('b', function ($t) { $t->char('price_currency', 3); });", false},
		{"alter_existing_currency", "Schema::create('a', function ($t) { $t->char('price_currency', 3); }); Schema::table('a', function ($t) { $t->bigInteger('price_minor'); });", true},
		{"decimal", "$t->decimal('amount');", false},
		{"integer", "$t->integer('balance_minor'); $t->string('balance_currency');", false},
		{"missing_currency", "$t->unsignedBigInteger('price_minor');", false},
		{"string", "$t->string('fee');", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b833Write(t, dir, "database/migrations/tenant/money.php", "<?php "+tc.body, 0644)
			out, err := b833Run(t, dir, command)
			if (err == nil) != tc.want {
				t.Fatalf("migration %s: %s %v", tc.name, out, err)
			}
		})
	}
}
