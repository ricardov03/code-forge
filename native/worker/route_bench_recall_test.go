package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/sign"
)

func b1075Rows(t *testing.T, which string) []any {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".code-forge", "runs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	key := []byte("01234567890123456789012345678901")
	if err := os.WriteFile(filepath.Join(dir, "bench-source.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	var rows []any
	for i := 0; i < 10; i++ {
		for _, model := range []string{"fast", "slow"} {
			duration := 1000.0
			if model == "slow" {
				duration = 2000
			}
			rows = append(rows, map[string]any{"event": "session", "role": "reviewer", "model": model, "provider": "anthropic", "status": "ok", "duration_ms": duration, "ts": "2026-11-11T09:00:00.000Z"})
		}
	}
	for _, model := range []string{"fast", "slow"} {
		if which == "missing" && model == "fast" {
			continue
		}
		recall := 0.0
		if model == "slow" || which == "forged" {
			recall = 1
		}
		row := map[string]any{"event": "bench.review", "run": "bench-source", "provider": "anthropic", "model": model, "level": "L2", "cases": 24.0, "unavailable": 0.0, "recall": recall, "ts": "2026-11-11T10:00:00.000Z"}
		switch which {
		case "stale":
			row["ts"] = "2026-10-10T10:00:00.000Z"
		case "other-provider":
			row["provider"] = "xai"
		case "other-effort":
			row["effort"] = "high"
		case "incomplete":
			row["unavailable"] = 1.0
		}
		signed, err := sign.SignRow(row, key)
		if err != nil {
			t.Fatal(err)
		}
		if which == "forged" && model == "fast" {
			signed["recall"] = 0.0
		}
		rows = append(rows, signed)
	}
	return rows
}
func b1075Pick(t *testing.T, rows []any, use any) string {
	t.Helper()
	cfg := b492Cfg(t, `{"provider":"anthropic","levels":{"L2":{"provider":"anthropic","model":"fast","fallback":[{"provider":"anthropic","model":"slow"}]}},"review":{"adaptive":{"explore":0}}}`)
	if use != nil {
		cfg["review"].(map[string]any)["adaptive"].(map[string]any)["use_bench"] = use
	}
	got, err := adaptiveRoutes(cfg, 20, false, 300, rows, "ticket", "r", fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	return got.rows[0].Get("model").(string)
}
func TestB1075BenchRecallOptIn(t *testing.T) {
	rows := b1075Rows(t, "")
	if got := b1075Pick(t, rows, nil); got != "fast" {
		t.Fatalf("default changed: %s", got)
	}
	if got := b1075Pick(t, rows, false); got != "fast" {
		t.Fatalf("disabled changed: %s", got)
	}
	if got := b1075Pick(t, rows, true); got != "slow" {
		t.Fatalf("zero recall reviewer beat positive recall: %s", got)
	}
}
func TestB1075MissingOrInvalidBenchKeepsScore(t *testing.T) {
	for _, scenario := range []string{"missing", "forged", "stale", "other-provider", "other-effort", "incomplete"} {
		t.Run(scenario, func(t *testing.T) {
			rows := b1075Rows(t, scenario)
			if got := b1075Pick(t, rows, true); got != "fast" {
				t.Fatalf("route without usable bench data lost original score: %s", got)
			}
		})
	}
	// Pin the positive path here too: this regression must distinguish an
	// implementation that ignores benchmark rows entirely.
	rows := b1075Rows(t, "")
	if got := b1075Pick(t, rows, true); got != "slow" {
		t.Fatal("benchmark multiplier not applied")
	}
}
