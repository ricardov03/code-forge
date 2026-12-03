package main

import "github.com/ricardov03/code-forge/native/yamledit"

// B791: backfill the machine cap only in explicit review mappings; an
// omitted review section uses the runtime default. Explicit policy stays.
func init() {
	cfxRules = append(cfxRules, cfxRule{
		name: "review-machine-parallel", reason: "add default review.machine_parallel",
		byHand: "set review.machine_parallel: 4 in .code-forge.yml",
		applies: func(cfg map[string]any) bool {
			r, ok := objAt(cfg, "review")
			if !ok {
				return false
			}
			_, set := r["machine_parallel"]
			return !set
		},
		edit: func(text string) (string, error) {
			return yamledit.SetSpliceFirst(text, []string{"review", "machine_parallel"}, float64(4))
		},
		expect: func(cfg map[string]any) { r, _ := objAt(cfg, "review"); r["machine_parallel"] = float64(4) },
		hint:   func(map[string]any) string { return "use the same review.machine_parallel in all workers sharing HOME" },
	})
}
