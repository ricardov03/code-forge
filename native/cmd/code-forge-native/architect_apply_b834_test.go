package main

import (
	"github.com/ricardov03/code-forge/native/config"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const b834Architecture = `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | existing | yes |
## Domain
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A2 | money | brick/money | 2026-12-02 | accepted | prices | no |
## Commands
- test: vendor/bin/pest
`

func TestB834ApplyOrderedIdempotent(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\ngates:\n  test: [true]\n")
	writeHomeFile(t, repo, "docs/architecture.md", b834Architecture)
	writeHomeFile(t, repo, "composer.json", `{"require":{"laravel/framework":"^12.0"}}`)
	writeHomeFile(t, repo, "code-forge.pipeline.yml", "# project pipeline\nroot: .\nsteps:\n  - {id: b4, skill: code-forge, outcome: out.yml, approval: none}\n")
	code, out, e := runCaptured(t, "architect", "apply")
	if code != 0 {
		t.Fatalf("apply %d %s %s", code, out, e)
	}
	install, enable := strings.Index(out, "composer require laravel/boost --dev"), strings.Index(out, "php artisan boost:install")
	if install < 0 || enable < 0 || install >= enable || !strings.Contains(out, "foundations b5") {
		t.Fatal(out)
	}
	b, _ := os.ReadFile(filepath.Join(repo, "composer.json"))
	if string(b) != `{"require":{"laravel/framework":"^12.0"}}` {
		t.Fatal("composer changed")
	}
	cfg, err := config.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	rules := cfg["context"].(map[string]any)["rules"].([]any)
	if len(rules) == 0 {
		t.Fatal("no rules")
	}
	custom := cfg["gates"].(map[string]any)["custom"].([]any)
	expected := map[string]string{"boost-mcp": "other", "docs-laravel-boost": "other", "dto-architecture": "arch", "types-drift": "types", "pint": "style", "phpstan": "arch", "money-arithmetic": "money", "money-migrations": "migrations", "production-db": "migrations"}
	if len(custom) != len(expected) {
		t.Fatalf("custom checks: %v", custom)
	}
	for _, v := range custom {
		m := v.(map[string]any)
		if m["hard"] != true || m["category"] != expected[m["name"].(string)] {
			t.Fatal(m)
		}
	}
	acc, readErr := os.ReadFile(filepath.Join(repo, ".code-forge/foundations/b5.acc.yml"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if strings.Count(string(acc), " passes:") != len(expected) {
		t.Fatal(string(acc))
	}
	for check := range expected {
		if strings.Count(string(acc), check+" passes:") != 1 {
			t.Fatal(string(acc))
		}
	}
	pipe, _ := os.ReadFile(filepath.Join(repo, "code-forge.pipeline.yml"))
	if !strings.Contains(string(pipe), "# project pipeline") || strings.Index(string(pipe), "root:") > strings.Index(string(pipe), "steps:") {
		t.Fatal(string(pipe))
	}
	before := map[string]string{}
	filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			before[p] = string(b)
		}
		return nil
	})
	code, out, e = runCaptured(t, "architect", "apply")
	if code != 0 {
		t.Fatalf("again %d %s %s", code, out, e)
	}
	after := map[string]string{}
	if err := filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			b, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			after[p] = string(b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("second apply changed file set or contents")
	}
	if code, out, e = runCaptured(t, "pipeline", "status", "--json"); code != 0 || !strings.Contains(out, "b5") {
		t.Fatalf("pipeline %d %s %s", code, out, e)
	}
}
func TestB834ApplyDryRun(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\n")
	writeHomeFile(t, repo, "docs/architecture.md", b834Architecture)
	code, out, e := runCaptured(t, "architect", "apply", "--dry-run", "--json")
	if code != 0 || !strings.Contains(out, "composer require") {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if _, err := os.Stat(filepath.Join(repo, "code-forge.pipeline.yml")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote pipeline")
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".code-forge.yml"))
	if string(b) != "version: 1\n" {
		t.Fatal("dry run changed config")
	}
	if _, err := os.Stat(filepath.Join(repo, "docs/rules")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote rules")
	}
	if _, err := os.Stat(filepath.Join(repo, ".code-forge/foundations")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote foundations")
	}
	for _, pipeline := range []string{"", "# existing pipeline\nroot: .\n"} {
		writeHomeFile(t, repo, "code-forge.pipeline.yml", pipeline)
		code, out, e = runCaptured(t, "architect", "apply", "--dry-run", "--json")
		if code != 0 || !strings.Contains(out, "code-forge:foundations") {
			t.Fatalf("empty/missing steps: %d %s %s", code, out, e)
		}
		data, err := os.ReadFile(filepath.Join(repo, "code-forge.pipeline.yml"))
		if err != nil || string(data) != pipeline {
			t.Fatalf("dry-run changed pipeline %v %s", err, data)
		}
		code, out, e = runCaptured(t, "architect", "apply")
		if code != 0 {
			t.Fatalf("apply empty/missing steps: %d %s %s", code, out, e)
		}
		data, err = os.ReadFile(filepath.Join(repo, "code-forge.pipeline.yml"))
		if err != nil || strings.Count(string(data), "code-forge:foundations") != 1 {
			t.Fatalf("missing persisted foundations: %v %s", err, data)
		}
		code, out, e = runCaptured(t, "pipeline", "status", "--json")
		if code != 0 || !strings.Contains(out, "b1") {
			t.Fatalf("invalid generated pipeline: %d %s %s", code, out, e)
		}

	}

}
