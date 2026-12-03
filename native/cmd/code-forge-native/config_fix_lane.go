package main

import "github.com/ricardov03/code-forge/native/yamledit"

func init() {
	cfxRules = append(cfxRules, cfxRule{
		name: "lane-max-blocks", reason: "add default lane.max_blocks", byHand: "set lane.max_blocks: 2",
		applies: func(cfg map[string]any) bool {
			m, ok := cfg["lane"].(map[string]any)
			if !ok {
				return false
			}
			_, present := m["max_blocks"]
			return !present
		},
		edit: func(text string) (string, error) {
			return yamledit.SetOrSplice(text, []string{"lane", "max_blocks"}, float64(2))
		},
		expect: func(cfg map[string]any) { cfg["lane"].(map[string]any)["max_blocks"] = float64(2) },
		hint:   func(map[string]any) string { return "lane start --max-blocks overrides this default for one run" },
	})
}
