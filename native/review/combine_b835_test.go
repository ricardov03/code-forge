package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB835FrozenAndTrivialHardChecks(t *testing.T) {
	useRepoLenses(t)
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// change\n"}})
	cfg := map[string]any{"provider": "claude", "levels": map[string]any{"L2": map[string]any{"provider": "claude", "model": "m2"}}, "gates": map[string]any{"custom": []any{map[string]any{"name": "money-check", "argv": []any{"sh", "-c", "test -f pass"}, "hard": false, "category": "money"}}}}
	in := LightInput{RepoRoot: repo, Files: []string{"a.go"}, Cfg: cfg, WorkDir: t.TempDir()}
	if _, err := PrepareLight(in); err == nil || !strings.Contains(err.Error(), "money-check") {
		t.Fatalf("trivial check skipped: %v", err)
	}
	if _, _, err := PrepareFrozen(in, strings.Repeat("a", 40), "s"); err == nil || !strings.Contains(err.Error(), "money-check") {
		t.Fatalf("frozen check skipped: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "pass"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	batch, err := PrepareLight(in)
	if err != nil || !strings.Contains(batch.packet.Text, "hard checks passed: money-check") {
		t.Fatalf("passing checks: %v", err)
	}
	if err := os.Remove(filepath.Join(repo, "pass")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareFrozen(in, strings.Repeat("a", 40), "s"); err == nil {
		t.Fatal("stale passing check reused")
	}
}
