package main

import "github.com/ricardov03/code-forge/native/yamledit"

// B791: backfill only explicit adaptive mappings; absence uses runtime defaults.
func reviewerBenchDefaultRule() cfxRule {
	return cfxRule{
		name: "review-adaptive-use-bench", reason: "add default review.adaptive.use_bench", byHand: "set review.adaptive.use_bench: false",
		applies: func(cfg map[string]any) bool {
			a, ok := objAt(cfg, "review", "adaptive")
			if !ok {
				return false
			}
			_, exists := a["use_bench"]
			return !exists
		},
		edit: func(text string) (string, error) {
			return yamledit.SetOrSplice(text, []string{"review", "adaptive", "use_bench"}, false)
		},
		expect: func(cfg map[string]any) { a, _ := objAt(cfg, "review", "adaptive"); a["use_bench"] = false },
		hint: func(map[string]any) string {
			return "bench recall stays disabled until review.adaptive.use_bench is explicitly enabled"
		},
	}
}
func init() { cfxRules = append(cfxRules, reviewerBenchDefaultRule()) }
