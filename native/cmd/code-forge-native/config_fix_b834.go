package main

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/yamledit"
)

func cfxArchitectureRules() []cfxRule {
	rules := []cfxRule{}
	for _, field := range []string{"hard", "category"} {
		field := field
		def := any(false)
		if field == "category" {
			def = "other"
		}
		rules = append(rules, cfxRule{
			name: "custom-" + field, reason: "add explicit architecture gate default", byHand: "add gates.custom[]." + field,
			applies: func(cfg map[string]any) bool {
				g, _ := cfg["gates"].(map[string]any)
				a, _ := g["custom"].([]any)
				for _, v := range a {
					m, ok := v.(map[string]any)
					if ok {
						if _, yes := m[field]; !yes {
							return true
						}
					}
				}
				return false
			},
			edit: func(text string) (string, error) {
				cfg, err := cfxArchitectureParse(text)
				if err != nil {
					return "", err
				}
				g, _ := cfg["gates"].(map[string]any)
				a, _ := g["custom"].([]any)
				for _, v := range a {
					m, ok := v.(map[string]any)
					if ok {
						if _, yes := m[field]; !yes {
							m[field] = def
						}
					}
				}
				return yamledit.SetOrSplice(text, []string{"gates", "custom"}, config.Ordered{}.Object(a))
			},
			expect: func(cfg map[string]any) {
				g, _ := cfg["gates"].(map[string]any)
				a, _ := g["custom"].([]any)
				for _, v := range a {
					m, ok := v.(map[string]any)
					if ok {
						if _, yes := m[field]; !yes {
							m[field] = def
						}
					}
				}
			},
			hint: func(map[string]any) string { return "architecture checks use gates.custom[]." + field },
		})
	}
	rules = append(rules, cfxRule{name: "architecture-file", reason: "add default decision file", byHand: "add architecture.file: docs/architecture.md",
		applies: func(cfg map[string]any) bool {
			a, ok := cfg["architecture"].(map[string]any)
			return ok && a["file"] == nil
		},
		edit: func(text string) (string, error) {
			return yamledit.SetOrSplice(text, []string{"architecture", "file"}, "docs/architecture.md")
		},
		expect: func(cfg map[string]any) { cfg["architecture"].(map[string]any)["file"] = "docs/architecture.md" },
		hint:   func(map[string]any) string { return "architecture.file defaults to docs/architecture.md" }})
	return rules
}
func cfxArchitectureParse(text string) (map[string]any, error) {
	v, err := config.ParseYAML(text)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected mapping")
	}
	return m, nil
}
