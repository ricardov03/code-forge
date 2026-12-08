package main

import "github.com/ricardov03/code-forge/native/yamledit"

func init() {
	cfxRules = append(cfxRules, cfxRule{
		name: "worker-max-idle-hours", reason: "add default worker.max_idle_hours",
		byHand: "set worker.max_idle_hours in .code-forge.yml",
		applies: func(cfg map[string]any) bool {
			w, ok := cfg["worker"].(map[string]any)
			// An omitted section uses the runtime default. Only backfill an
			// existing mapping, without adding worker policy to other files.
			if !ok {
				return false
			}
			_, present := w["max_idle_hours"]
			return !present
		},
		edit: func(text string) (string, error) {
			return yamledit.SetSpliceFirst(text, []string{"worker", "max_idle_hours"}, float64(24))
		},
		expect: func(cfg map[string]any) {
			cfg["worker"].(map[string]any)["max_idle_hours"] = float64(24)
		},
		hint: func(map[string]any) string { return "0 disables the hard ticket-inactivity cap, including open blocks" },
	})
}
