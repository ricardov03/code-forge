package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB835ReviewRequiresPassingHardChecks(t *testing.T) {
	useRepoLenses(t)
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// changed\n"}})
	cfg := map[string]any{"provider": "claude", "levels": map[string]any{"L2": map[string]any{"provider": "claude", "model": "m2"}}}
	cfg["gates"] = map[string]any{"custom": []any{map[string]any{"name": "money-check", "argv": []any{"sh", "-c", "test -f pass"}, "hard": true, "category": "money"}}}
	in := Input{RepoRoot: repo, File: "a.go", Cfg: cfg, WorkDir: t.TempDir()}
	if _, err := prepare(in); err == nil || !strings.Contains(err.Error(), "hard gate failed: money-check") {
		t.Fatalf("failed check reached review: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "pass"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := prepare(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.packets) == 0 {
		t.Fatal("no reviewer packets")
	}
	for _, packet := range p.packets {
		if !strings.Contains(packet.Text, "hard checks passed: money-check") {
			t.Fatal(packet.Text)
		}
	}
}
