// Package architecture adapts accepted decisions to trusted stack packs.
package architecture

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/archdoc"
	"github.com/ricardov03/code-forge/native/packs"
)

type Project struct {
	Decisions []archdoc.Decision
	Pack      *packs.Pack
	Selection packs.Selection
}

func Read(root string, cfg map[string]any) (Project, error) {
	var p Project
	file, stack := archdoc.DefaultFile, ""
	if a, ok := cfg["architecture"].(map[string]any); ok {
		if s, ok := a["file"].(string); ok && s != "" {
			file = s
		}
		stack, _ = a["pack"].(string)
	}
	rows, err := archdoc.Read(filepath.Join(root, file))
	if err != nil {
		return p, err
	}
	for _, d := range rows {
		if d.Status != "accepted" {
			continue
		}
		p.Decisions = append(p.Decisions, d)
		if d.Decision == "backend" && strings.Contains(strings.ToLower(d.Choice), "laravel") && stack == "" {
			stack = "laravel"
		}
	}
	flags := Flags(rows)
	if stack == "" {
		return p, fmt.Errorf("architecture: no stack pack selected")
	}
	p.Pack, err = packs.Load(stack)
	if err != nil {
		return p, err
	}
	p.Selection, err = p.Pack.Select(flags)
	return p, err
}

// Flags is the shared interview-to-pack adapter. Only accepted decisions select
// optional packages; combined frontend and mobile/API choices fan out to flags.
func Flags(rows []archdoc.Decision) packs.Flags {
	flags := packs.Flags{}
	for _, d := range rows {
		if d.Status != "accepted" {
			continue
		}
		value := strings.ToLower(strings.TrimSpace(d.Choice))
		enabled := value != "none" && value != "false" && value != "off" && value != "no" && value != ""
		switch d.Decision {
		case "frontend":
			for _, key := range []string{"inertia", "vue", "react", "livewire"} {
				flags[key] = enabled && strings.Contains(value, key)
			}
		case "UI library":
			flags["primevue"] = enabled && strings.Contains(value, "primevue")
		case "mobile/API":
			flags["mobile"], flags["api"] = enabled, enabled
		default:
			key := d.Decision
			if key == "tenant" {
				key = "multi_tenant"
			}
			for _, known := range packs.KnownFlags() {
				if key == known {
					flags[key] = enabled
				}
			}
		}
	}
	return flags
}
