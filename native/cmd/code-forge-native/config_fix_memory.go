package main

import (
	"github.com/ricardov03/code-forge/native/yamledit"
)

// Each new memory key has its own B791 upgrade entry. Existing values win.
func memoryDefaultRule(key string, value any) cfxRule {
	return cfxRule{
		name: "memory-" + key, reason: "add default memory." + key,
		byHand: "set memory." + key + " in .code-forge.yml",
		applies: func(cfg map[string]any) bool {
			v, exists := cfg["memory"]
			// An omitted section already gets runtime defaults; only backfill
			// explicit mappings, preserving config fix's minimal-edit contract.
			if !exists {
				return false
			}
			if _, ok := v.(map[string]any); !ok {
				return false
			}
			m, _ := v.(map[string]any)
			_, ok := m[key]
			return !ok
		},
		edit: func(text string) (string, error) { return yamledit.SetOrSplice(text, []string{"memory", key}, value) },
		expect: func(cfg map[string]any) {
			m, _ := cfg["memory"].(map[string]any)
			if m == nil {
				m = map[string]any{}
				cfg["memory"] = m
			}
			m[key] = value
		},
		hint: func(map[string]any) string {
			return "memory stays local to this project; set memory.enabled: false to disable"
		},
	}
}
func init() {
	cfxRules = append(cfxRules, memoryDefaultRule("enabled", true), memoryDefaultRule("budget_lines", float64(40)), memoryDefaultRule("age_after_runs", float64(20)))
}
