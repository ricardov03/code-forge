package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1075InitBenchDefaultAndPreservation(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	generated := initGenerated(initValues{}, initCtx{}, "")
	value, present := initField(generated, "review", "adaptive", "use_bench")
	if !present || value != false {
		t.Fatalf("default=%v present=%v", value, present)
	}
	existing := ledger.Object{{Key: "review", Value: ledger.Object{{Key: "adaptive", Value: ledger.Object{{Key: "use_bench", Value: true}, {Key: "explore", Value: 0.2}}}}}}
	merged := initMergeConfig(existing, generated)
	value, present = initField(merged, "review", "adaptive", "use_bench")
	if !present || value != true {
		t.Fatalf("opt-in lost: %v", value)
	}
	if value, _ = initField(merged, "review", "adaptive", "explore"); value != 0.2 {
		t.Fatal("other adaptive key changed")
	}
}
func TestB1075ConfigFixBenchKey(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	old := strings.Replace(b791Fixed, "review:\n", "review:\n  adaptive:\n    explore: 0.2 # preserve\n", 1)
	_, repo := smallProject(t, old)
	file := filepath.Join(repo, ".code-forge.yml")
	code, out, errout := runCaptured(t, "config", "fix")
	if code != 0 {
		t.Fatalf("fix %d %s %s", code, out, errout)
	}
	loaded, err := config.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	adaptive, _ := objAt(loaded, "review", "adaptive")
	if adaptive["use_bench"] != false || adaptive["explore"] != 0.2 {
		t.Fatalf("adaptive=%v", adaptive)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# preserve") {
		t.Fatal("comment lost")
	}
	opted := strings.Replace(string(raw), "use_bench: false", "use_bench: true", 1)
	if err = os.WriteFile(file, []byte(opted), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, errout = runCaptured(t, "config", "fix")
	if code != 0 {
		t.Fatalf("preserve %d %s %s", code, out, errout)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != opted {
		t.Fatal("explicit setting changed")
	}
}
func TestB1075BenchSchema(t *testing.T) {
	cfg, _, err := config.ParseTextOrdered(b791Fixed, "fixture.yml")
	if err != nil {
		t.Fatal(err)
	}
	rev, _ := objAt(cfg, "review")
	for _, value := range []any{false, true} {
		rev["adaptive"] = map[string]any{"use_bench": value}
		issues := config.SchemaIssues(cfg, "")
		if len(issues) != 0 {
			t.Fatalf("boolean refused: %v", issues)
		}
	}
	rev["adaptive"] = map[string]any{"use_bench": "true"}
	if issues := config.SchemaIssues(cfg, ""); len(issues) == 0 {
		t.Fatal("string accepted as boolean")
	}
}
