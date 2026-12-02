package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB836DecisionFacts(t *testing.T) {
	_, repo := smallProject(t, "")
	doc := "## Money\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A3 | money | minor units | 2026-12-02 | accepted | precision | no |\n## Commands\n- test\n"
	writeHomeFile(t, repo, "docs/architecture.md", doc)
	claims := fcExtractClaims("Keep decision A3.", nil, nil)
	if len(claims) != 1 || claims[0].token != "decision A3" || claims[0].kind != "decision" {
		t.Fatalf("claims=%+v", claims)
	}
	answer := ledger.Object{{Key: "facts", Value: []any{}}}
	rows, _, err := fcValidateFacts(answer, claims, fcCtx{cwd: repo})
	if err != nil || len(rows) != 1 || rows[0].tag != "VERIFIED" {
		t.Fatalf("%+v %v", rows, err)
	}
	doc = strings.Replace(doc, "| accepted |", "| superseded by A4 |", 1) + "\n## Money\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A4 | money | revised | 2026-12-02 | accepted | revision | no |\n"
	writeHomeFile(t, repo, "docs/architecture.md", doc)
	rows, _, err = fcValidateFacts(answer, claims, fcCtx{cwd: repo})
	if err != nil || rows[0].tag != "NOT-FOUND" {
		t.Fatalf("superseded row verified: %+v %v", rows, err)
	}
}

func TestB836FactsArchitectureSource(t *testing.T) {
	base := fcWorkspace(t, "anthropic", "Keep decision A3.\n")
	repo := filepath.Join(base, "repo")
	doc := "## Stack\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A3 | backend | Go | 2026-12-02 | accepted | existing | yes |\n## Commands\n- test\n"
	writeHomeFile(t, repo, "docs/architecture.md", doc)
	p, reason := fcPlanFacts(map[string]any{}, "brief.md")
	if p == nil || reason != 0 {
		t.Fatalf("plan reason %v", reason)
	}
	found := false
	for _, s := range p.sources {
		found = found || s == filepath.Join(repo, "docs/architecture.md")
	}
	if !found {
		t.Fatalf("sources=%v", p.sources)
	}
	snapshot := filepath.Join(base, "architecture-snapshot")
	work := filepath.Join(base, "architecture-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	defer fcRemoveSnapshot(snapshot)
	cwd, err := fcBuildSnapshot(p, snapshot, work)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(cwd, "docs/architecture.md"))
	if err != nil || string(got) != doc {
		t.Fatalf("snapshot lost decisions: %s %v", got, err)
	}
}

func TestB836ArchitectureConfig(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if side.code != 0 || !strings.Contains(b939Config(t, side), "architecture:\n  file: docs/architecture.md\n") {
		t.Fatalf("init: %d %s %s", side.code, side.stderr, b939Config(t, side))
	}
	_, repo := smallProject(t, b791Old+"architecture:\n  file: docs/decisions.md # custom\n")
	code, out, e := runCaptured(t, "config", "fix")
	if code != 0 {
		t.Fatalf("fix: %d %s %s", code, out, e)
	}
	got, _ := os.ReadFile(filepath.Join(repo, ".code-forge.yml"))
	if !strings.Contains(string(got), "file: docs/decisions.md # custom") {
		t.Fatal("fixer lost architecture.file")
	}
}
