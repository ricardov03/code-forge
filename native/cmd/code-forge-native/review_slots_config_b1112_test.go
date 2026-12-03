package main

import (
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"testing"
)

func TestB1112ReviewSlotConfig(t *testing.T) {
	generated := initGenerated(initValues{}, initCtx{}, "")
	review, _ := generated.Get("review").(ledger.Object)
	if review.Get("machine_parallel") != float64(4) {
		t.Fatalf("init machine default = %v", review.Get("machine_parallel"))
	}
	existing := ledger.Object{{Key: "review", Value: ledger.Object{{Key: "machine_parallel", Value: float64(1)}}}}
	kept, _ := initMergeConfig(existing, generated).Get("review").(ledger.Object)
	if kept.Get("machine_parallel") != float64(1) {
		t.Fatalf("init lost configured limit: %v", kept)
	}
	for _, value := range []float64{1, 4, 16} {
		cfg, _, err := config.ParseTextOrdered(b791Fixed, "fixture.yml")
		if err != nil {
			t.Fatal(err)
		}
		cfg["review"] = map[string]any{"machine_parallel": value}
		if err = config.ValidateSchema(cfg, ""); err != nil {
			t.Fatalf("valid limit %v: %v", value, err)
		}
	}
	for _, value := range []any{float64(0), float64(1.5), float64(17), "4"} {
		cfg, _, _ := config.ParseTextOrdered(b791Fixed, "fixture.yml")
		cfg["review"] = map[string]any{"machine_parallel": value}
		if config.ValidateSchema(cfg, "") == nil {
			t.Fatalf("invalid limit %v accepted", value)
		}
	}
	const clock = "mvp:\n  report_hours: 4\n  at_risk_factor: 1.2\n"
	for _, reviewText := range []string{"version: 1\nreview: {}\n", "version: 1\nreview:\n  machine_parallel: 1 # retain policy\n"} {
		original := reviewText + clock
		fixed := cfxRun("fixture.yml", original)
		if fixed.unsafe != "" || fixed.loadErr != "" {
			t.Fatalf("fix: %+v", fixed)
		}
		cfg, _, err := config.ParseTextOrdered(fixed.after, "fixture.yml")
		if err != nil {
			t.Fatal(err)
		}
		want := float64(4)
		if reviewText != "version: 1\nreview: {}\n" {
			want = 1
			if fixed.after != original {
				t.Fatalf("explicit policy changed: %s", fixed.after)
			}
		}
		if cfg["review"].(map[string]any)["machine_parallel"] != want {
			t.Fatalf("fix missing default: %s", fixed.after)
		}
	}
}
