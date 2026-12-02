package main

import (
	"github.com/ricardov03/code-forge/native/config"
	"strings"
	"testing"
)

func TestB834CustomDefaultsFix(t *testing.T) {
	r := cfxRun(".code-forge.yml", "version: 1\ngates:\n  custom:\n    - {name: legacy, argv: [\"true\"]}\n")
	if r.unsafe != "" || !strings.Contains(r.after, "hard: false") || !strings.Contains(r.after, "category: other") {
		t.Fatalf("%+v", r)
	}
	cfg, _, err := config.ParseTextOrdered(r.after, ".code-forge.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range config.SchemaIssues(cfg, "") {
		if strings.Contains(i.Path, "custom") {
			t.Fatal(i)
		}
	}
}
func TestB834InitArchitectureDefaults(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if side.code != 0 {
		t.Fatalf("init %d %s", side.code, side.stderr)
	}
	text := strings.Split(b939Config(t, side), "\nhome:\n")[0]
	if !strings.Contains(text, "architecture:\n  file: docs/architecture.md") {
		t.Fatal(text)
	}
	cfg, _, err := config.ParseTextOrdered(text, ".code-forge.yml")
	if err != nil {
		t.Fatal(err)
	}
	if issues := config.SchemaIssues(cfg, ""); len(issues) > 0 {
		t.Fatal(issues)
	}
}
