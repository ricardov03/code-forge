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
	flags := packs.Flags{}
	for _, d := range rows {
		if d.Status != "accepted" {
			continue
		}
		p.Decisions = append(p.Decisions, d)
		v := strings.ToLower(d.Choice)
		if d.Decision == "backend" && strings.Contains(v, "laravel") && stack == "" {
			stack = "laravel"
		}
		if d.Decision == "frontend" {
			for _, k := range []string{"inertia", "vue", "react", "livewire"} {
				flags[k] = strings.Contains(v, k)
			}
		}
		key := map[string]string{"tenant": "multi_tenant", "mobile/API": "api"}[d.Decision]
		if key == "" {
			key = d.Decision
		}
		for _, k := range packs.KnownFlags() {
			if key == k {
				flags[k] = v != "none" && v != "false" && v != "off" && v != ""
			}
		}
	}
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
