package main

import (
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/yamledit"
)

func init() {
	cfxRules = append(cfxRules, cfxRule{
		name: "worker-max-idle-hours", reason: "add default worker.max_idle_hours",
		byHand: "set worker.max_idle_hours in .code-forge.yml",
		applies: func(cfg map[string]any) bool {
			w, ok := cfg["worker"].(map[string]any)
			if cfg["worker"] != nil && !ok {
				return false
			}
			_, present := w["max_idle_hours"]
			return !present
		},
		edit: func(text string) (string, error) {
			cfg, _, err := config.ParseTextOrdered(text, ".code-forge.yml")
			if err != nil {
				return "", err
			}
			if cfg["worker"] == nil {
				// Creating the section must also satisfy the existing minutes rule.
				text, err = yamledit.SetSpliceFirst(text, []string{"worker", "idle_exit_minutes"}, float64(15))
				if err != nil {
					return "", err
				}
			}
			return yamledit.SetSpliceFirst(text, []string{"worker", "max_idle_hours"}, float64(24))
		},
		expect: func(cfg map[string]any) {
			if cfg["worker"] == nil {
				cfg["worker"] = map[string]any{"idle_exit_minutes": float64(15)}
			}
			cfg["worker"].(map[string]any)["max_idle_hours"] = float64(24)
		},
		hint: func(map[string]any) string { return "0 disables the hard ticket-inactivity cap, including open blocks" },
	})
}
