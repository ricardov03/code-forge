package architecture

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/archdoc"
)

type Rule struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
	Machine  bool   `json:"machine"`
	CheckID  string `json:"check_id"`
	Text     string `json:"text"`
}

// Optional supplies context only when a project has a decision file. A present
// malformed file is an error; an absent file leaves ordinary projects unchanged.
func Optional(root string, cfg map[string]any) (*Project, error) {
	file := archdoc.DefaultFile
	if a, ok := cfg["architecture"].(map[string]any); ok {
		if s, ok := a["file"].(string); ok && s != "" {
			file = s
		}
	}
	if filepath.IsAbs(file) || filepath.Clean(file) == ".." || strings.HasPrefix(filepath.Clean(file), "../") {
		return nil, fmt.Errorf("architecture.file must stay inside the project")
	}
	physical, rootErr := filepath.EvalSymlinks(root)
	if rootErr != nil {
		return nil, rootErr
	}
	root = physical
	full := filepath.Join(root, file)
	real, err := filepath.EvalSymlinks(full)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil, fmt.Errorf("architecture.file must stay inside the project")
	}
	p, err := Read(root, cfg)
	if err != nil && err.Error() == "architecture: no stack pack selected" {
		return &p, nil
	}
	return &p, err
}

func (p Project) decisionFor(category, rule string) string {
	wanted := map[string]string{"money": "money", "auth": "auth", "tenant": "tenant", "migrations": "migrations", "types": "frontend"}[category]
	if rule == "ui" || strings.HasPrefix(rule, "ui-") {
		wanted = "UI library"
	}
	if rule == "phpstan" || strings.HasPrefix(rule, "phpstan-") {
		wanted = "static analysis"
	}
	if rule == "wayfinder" || strings.HasPrefix(rule, "wayfinder-") {
		wanted = "frontend"
	}
	for _, key := range []string{wanted, "backend"} {
		if key != "" {
			for _, d := range p.Decisions {
				if strings.EqualFold(d.Decision, key) {
					return d.ID
				}
			}
		}
	}
	if len(p.Decisions) > 0 {
		return p.Decisions[0].ID
	}
	return ""
}

// Rules lists every selected check plus prose-only rules whose package has no
// check. Check ids are stable; shared prose assets occur at first use only.
func (p Project) Rules() []Rule {
	out := []Rule{}
	seen := map[string]bool{}
	for _, e := range p.Selection.Packages {
		for _, c := range e.Checks {
			if seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			check := ""
			if c.Machine {
				check = c.ID
			}
			out = append(out, Rule{c.ID, p.decisionFor(c.Category, c.ID), c.Machine, check, c.Command})
		}
		if len(e.Checks) != 0 {
			continue
		}
		for _, f := range e.Rules {
			id := strings.TrimSuffix(path.Base(f), path.Ext(f))
			if seen[id] {
				continue
			}
			seen[id] = true
			b, err := p.Pack.ReadAsset(f)
			if err != nil {
				continue
			} // validated embedded asset
			out = append(out, Rule{id, p.decisionFor("", id), false, "", strings.TrimSpace(string(b))})
		}
	}
	return out
}

func (p Project) Section() string {
	lines := []string{"## architecture decisions", "| id | decision | choice |", "|---|---|---|"}
	escape := func(s string) string { return strings.ReplaceAll(s, "|", `\|`) }
	for _, d := range p.Decisions {
		lines = append(lines, fmt.Sprintf("| %s | %s | %s |", d.ID, escape(d.Decision), escape(d.Choice)))
	}
	for _, r := range p.Rules() {
		if !r.Machine {
			lines = append(lines, fmt.Sprintf("- %s (decision %s; machine: false): %s", r.ID, r.Decision, r.Text))
		}
	}
	for _, d := range p.Decisions {
		key := strings.ToLower(d.Decision)
		if strings.EqualFold(d.Area, "UI") && (strings.Contains(key, "source") || strings.Contains(key, "tokens") || strings.Contains(key, "board")) {
			lines = append(lines, "design-source: "+d.ID+" "+d.Choice)
		}
	}
	return strings.Join(lines, "\n")
}
