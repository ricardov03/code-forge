package main

import "github.com/ricardov03/code-forge/native/yamledit"

// One B791 entry for the new key. Never mask an explicit legacy hours policy.
func init() {
	cfxRules = append(cfxRules, cfxRule{
		name: "worker-idle-exit-minutes", reason: "add default worker.idle_exit_minutes",
		byHand: "set worker.idle_exit_minutes in .code-forge.yml",
		applies: func(cfg map[string]any) bool {
			w, ok := cfg["worker"].(map[string]any)
			if !ok {
				return false
			}
			_, minutes := w["idle_exit_minutes"]
			_, hours := w["idle_exit_hours"]
			return !minutes && !hours
		},
		edit: func(text string) (string, error) {
			return yamledit.SetOrSplice(text, []string{"worker", "idle_exit_minutes"}, float64(15))
		},
		expect: func(cfg map[string]any) { cfg["worker"].(map[string]any)["idle_exit_minutes"] = float64(15) },
		hint: func(map[string]any) string {
			return "0 disables lane idle exit; hours-only configurations retain their timeout"
		},
	})
}
