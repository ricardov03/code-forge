package gates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestB835KindCannotSkipHardCheck(t *testing.T) {
	root := t.TempDir()
	configured := map[string]any{"custom": []any{map[string]any{"name": "migrate-check", "argv": []any{"sh", "-c", "touch ran"}, "category": "migrations", "hard": false}}}
	p := Plan{Commands: map[string]*Command{}, Restricted: true, Names: []string{}, Kind: "docs"}
	if err := ResolveCustomErr(&p, configured); err != nil {
		t.Fatal(err)
	}
	results, ok, err := Run(context.Background(), p, root, "", gateTestTimeoutMs, Scope{})
	if err != nil || !ok {
		t.Fatalf("run %v %v %v", results, ok, err)
	}
	if _, err := os.Stat(filepath.Join(root, "ran")); err != nil {
		t.Fatal("hard check was skipped", err)
	}
	configured["custom"].([]any)[0].(map[string]any)["hard"] = "true"
	if err := ResolveCustomErr(&Plan{}, configured); err == nil {
		t.Fatal("non-boolean hard accepted")
	}
}
