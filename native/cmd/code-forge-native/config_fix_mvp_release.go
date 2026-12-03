package main

import (
	"github.com/ricardov03/code-forge/native/yamledit"
)

// Each leaf is independent so upgrades preserve explicit release policy.
func cfxMVPReleaseRules() []cfxRule {
	rules := []cfxRule{}
	for _, entry := range []struct {
		section, key string
		value        any
	}{{"release", "tag", "mvp-1.0.0"}, {"run_check", "command", ""}, {"run_check", "timeout", "2m"}} {
		entry := entry
		rules = append(rules, cfxRule{
			name: "mvp-" + entry.section + "-" + entry.key, reason: "add MVP local release default", byHand: "add mvp." + entry.section + "." + entry.key,
			applies: func(cfg map[string]any) bool {
				value, present := cfg["mvp"]
				if !present {
					return true
				}
				m, ok := value.(map[string]any)
				if !ok {
					return false
				}
				value, present = m[entry.section]
				if !present {
					return true
				}
				section, ok := value.(map[string]any)
				if !ok {
					return false
				}
				_, has := section[entry.key]
				return !has
			},
			edit: func(text string) (string, error) {
				return yamledit.SetSpliceFirst(text, []string{"mvp", entry.section, entry.key}, entry.value)
			},
			expect: func(cfg map[string]any) {
				m, _ := cfg["mvp"].(map[string]any)
				if m == nil {
					m = map[string]any{}
					cfg["mvp"] = m
				}
				section, _ := m[entry.section].(map[string]any)
				if section == nil {
					section = map[string]any{}
					m[entry.section] = section
				}
				section[entry.key] = entry.value
			},
			hint: func(map[string]any) string { return "MVP release uses mvp." + entry.section + "." + entry.key },
		})
	}
	return rules
}
