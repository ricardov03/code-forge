package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/ledger"
)

func b1033File(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestB1033SkillPaths(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newContextFixture(t, map[string]any{"B1": map[string]any{"status": "open", "level": "L2", "owned_files": []any{"resources/App.vue"}}}, "version: 1\ncontext:\n  skills: [\"skills/**/SKILL.md\", skills/laravel/SKILL.md]\n")
	for _, name := range []string{"general", "tailwind", "vue", "laravel", "go"} {
		b1033File(t, f.workspace, "skills/"+name+"/SKILL.md", "NEVER INLINE THIS SKILL TEXT\n")
	}
	code, out, errs := runCaptured(t, "context", "pack", "--run", "r-ctx", "--block", "B1")
	if code != 0 {
		t.Fatalf("pack exit=%d %s %s", code, out, errs)
	}
	want := "## skills (paths only)\n- skills/general/SKILL.md\n- skills/laravel/SKILL.md\n- skills/tailwind/SKILL.md\n- skills/vue/SKILL.md\n"
	if !strings.Contains(out, want) || strings.Contains(out, "skills/go/SKILL.md") || strings.Contains(out, "NEVER INLINE") {
		t.Fatalf("wrong skill selection or content leaked: %s", out)
	}
	// Globs select stack skills; literal paths remain explicit additions.
	cfg := map[string]any{"context": map[string]any{"skills": []any{"skills/*/SKILL.md"}}}
	r, err := contextpack.Assemble(f.workspace, "r", "B2", ledger.Object{{Key: "owned_files", Value: []any{"app/Models/User.php"}}}, cfg, "", "code-forge", "v")
	if err != nil || !strings.Contains(r.Text, "- skills/laravel/SKILL.md\n") || strings.Contains(r.Text, "- skills/vue/SKILL.md\n") || strings.Contains(r.Text, "- skills/tailwind/SKILL.md\n") {
		t.Fatalf("PHP rules: %s %v", r.Text, err)
	}
}

func TestB1033SkillErrors(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	b1033File(t, root, "skills/good/SKILL.md", "content")
	outside := filepath.Join(filepath.Dir(root), "outside")
	b1033File(t, outside, "SKILL.md", "outside contents")
	if err := os.Symlink(outside, filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"missing/SKILL.md", "missing/*/SKILL.md", "../outside/SKILL.md", "outside/SKILL.md", "skills/good/README.md", "skills/[bad/SKILL.md"} {
		_, err := contextpack.Assemble(root, "r", "B1", nil, map[string]any{"context": map[string]any{"skills": []any{pattern}}}, "", "cf", "v")
		if err == nil || !strings.Contains(err.Error(), "context.skills") {
			t.Errorf("%q: want context.skills error, got %v", pattern, err)
		}
	}
}

func TestB1033SkillsBudget(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	entry := ledger.Object{{Key: "owned_files", Value: []any{"x.vue"}}}
	b1033File(t, root, "skills/vue/SKILL.md", "NEVER INLINE")
	b1033File(t, root, "rules.md", strings.Repeat("RULE\n", 10))
	b1033File(t, root, "lessons.md", strings.Repeat("LESSON\n", 20))
	ctx := map[string]any{"rules": []any{"rules.md"}, "lessons": "lessons.md"}
	cfg := map[string]any{"context": ctx}
	before, err := contextpack.Assemble(root, "r", "B1", entry, cfg, "", "cf", "v")
	if err != nil {
		t.Fatal(err)
	}
	ctx["skills"] = []any{"skills/vue/SKILL.md"}
	ctx["max_lines"] = float64(before.Lines)
	after, err := contextpack.Assemble(root, "r", "B1", entry, cfg, "", "cf", "v")
	if err != nil {
		t.Fatal(err)
	}
	if after.Lines > before.Lines || after.Cut == 0 || !strings.Contains(after.Text, "- skills/vue/SKILL.md\n") || strings.Count(after.Text, "RULE\n") != 10 || strings.Count(after.Text, "LESSON\n") >= 20 {
		t.Fatalf("skills must consume budget, lessons first: before=%d after=%+v", before.Lines, after)
	}
	// Only adding skills makes this otherwise valid small-cap pack refuse.
	ctx["max_lines"] = float64(20)
	delete(ctx, "skills")
	if _, err := contextpack.Assemble(root, "r", "B1", entry, cfg, "", "cf", "v"); err != nil {
		t.Fatalf("without skills: %v", err)
	}
	ctx["skills"] = []any{"skills/vue/SKILL.md"}
	if _, err := contextpack.Assemble(root, "r", "B1", entry, cfg, "", "cf", "v"); err == nil || err.Error() != "context.skills: paths and fixed header exceed context.max_lines" {
		t.Fatalf("want skill budget error, got %v", err)
	}
	// Unset max_lines retains the 300-line cap with skills included.
	delete(ctx, "max_lines")
	b1033File(t, root, "lessons.md", strings.Repeat("LESSON\n", 400))
	capped, err := contextpack.Assemble(root, "r", "B1", entry, cfg, "", "cf", "v")
	if err != nil || capped.Lines != 300 || !strings.Contains(capped.Text, "- skills/vue/SKILL.md\n") || strings.Count(capped.Text, "RULE\n") != 10 {
		t.Fatalf("default cap changed: %+v %v", capped, err)
	}
}

func TestB1033ConfigSkills(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if cfg := b939Config(t, side); !strings.Contains(cfg, "skills: []") {
		t.Fatalf("init missing context.skills: %s", cfg)
	}
	old := b791Old + "context:\n  skills: [skills/vue/SKILL.md] # keep\n"
	_, repo := smallProject(t, old)
	file := filepath.Join(repo, ".code-forge.yml")
	checkSmallCases(t, []smallCase{{[]string{"config", "fix"}, 0, fmt.Sprint(b791Fix, file, ": fixed (1 rule); run code-forge validate to check it\n"), ""}})
	b791Unchanged(t, file, strings.Replace(old, "    invariants: scripts/inv.sh # old\n", "", 1))
}
