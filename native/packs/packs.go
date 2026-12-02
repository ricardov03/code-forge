// Package packs loads trusted, embedded stack recommendations. Loading and selection
// never execute commands or modify the consuming project.
package packs

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed packs
var embedded embed.FS

// Flags is the interview adapter boundary; absent flags are false.
// The interview maps multi-tenant to multi_tenant and mobile/API to mobile/api.
type Flags map[string]bool

var knownFlags = map[string]bool{
	"money": true, "multi_tenant": true, "inertia": true, "vue": true,
	"react": true, "livewire": true, "mobile": true, "api": true, "auth": true,
	"search": true, "files": true, "realtime": true, "i18n": true, "audit": true,
	"primevue": true, "locks": true,
}

// KnownFlags returns a sorted copy of the supported interview flag names.
func KnownFlags() []string {
	out := make([]string, 0, len(knownFlags))
	for k := range knownFlags {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type Check struct {
	ID       string `yaml:"id" json:"id"`
	Command  string `yaml:"command" json:"command"`
	Category string `yaml:"category" json:"category"`
	Machine  bool   `yaml:"machine" json:"machine"`
}

// DocsMCP declares a stdio documentation server and an optional live tool probe.
// Loading the pack remains data-only; registration and probing are explicit.
type DocsMCP struct {
	Name      string         `yaml:"name" json:"name"`
	Command   string         `yaml:"command" json:"command"`
	Args      []string       `yaml:"args,omitempty" json:"args,omitempty"`
	Tool      string         `yaml:"tool,omitempty" json:"tool,omitempty"`
	Arguments map[string]any `yaml:"arguments,omitempty" json:"arguments,omitempty"`
}

type Entry struct {
	Name    string   `yaml:"name" json:"name"`
	Manager string   `yaml:"manager" json:"manager"`
	Dev     bool     `yaml:"dev" json:"dev"`
	When    string   `yaml:"when" json:"when"`
	Install string   `yaml:"install" json:"install"`
	Enable  []string `yaml:"enable,omitempty" json:"enable"`
	// PostUpdate is advice printed for the owner, never a composer.json mutation.
	PostUpdate []string `yaml:"post_update,omitempty" json:"post_update,omitempty"`
	Rules      []string `yaml:"rules,omitempty" json:"rules"`
	Checks     []Check  `yaml:"checks,omitempty" json:"checks"`
	Templates  []string `yaml:"templates,omitempty" json:"templates,omitempty"`
	Facts      string   `yaml:"facts" json:"facts"`
	DocsMCP    *DocsMCP `yaml:"docs_mcp,omitempty" json:"docs_mcp,omitempty"`
}

type Pack struct {
	Stack    string  `yaml:"stack" json:"stack"`
	Packages []Entry `yaml:"packages" json:"packages"`
	assets   fs.FS
	root     string
}

type Selection struct {
	Stack     string   `json:"stack"`
	Packages  []Entry  `json:"packages"`
	Rules     []string `json:"rules"`
	Checks    []Check  `json:"checks"`
	Templates []string `json:"templates"`
}

var stackName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// List returns embedded stack names in lexical order (no test packs).
func List() ([]string, error) {
	entries, err := fs.ReadDir(embedded, "packs")
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() {
			if _, err := fs.Stat(embedded, path.Join("packs", e.Name(), "pack.yml")); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// Load loads one embedded stack. There is deliberately no user pack search path.
func Load(stack string) (*Pack, error) {
	if !stackName.MatchString(stack) {
		return nil, fmt.Errorf("pack stack: invalid name %q", stack)
	}
	return LoadFS(embedded, path.Join("packs", stack))
}

// LoadFS loads a pack directory from an explicit FS, useful for authoring tests.
// Embedded production callers use Load. Paths in entries are relative to root.
func LoadFS(assets fs.FS, root string) (*Pack, error) {
	if !fs.ValidPath(root) || !stackName.MatchString(path.Base(root)) {
		return nil, fmt.Errorf("pack stack: invalid path %q", root)
	}
	b, err := fs.ReadFile(assets, path.Join(root, "pack.yml"))
	if err != nil {
		return nil, fmt.Errorf("pack %s: %w", root, err)
	}
	p := &Pack{assets: assets, root: root}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err = dec.Decode(p); err != nil {
		return nil, fmt.Errorf("pack %s: %w", root, err)
	}
	var extra any
	if err = dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("pack %s: expected one YAML document", root)
	}
	if p.Stack != path.Base(root) {
		return nil, fmt.Errorf("pack %s: stack must match directory", root)
	}
	if err = p.Validate(); err != nil {
		return nil, err
	}
	return p, nil
}

// Validate checks the complete pack, including entries not selected today.
func (p *Pack) Validate() error {
	if len(p.Packages) == 0 {
		return fmt.Errorf("pack %s: packages is empty", p.Stack)
	}
	names := map[string]bool{}
	ids := map[string]bool{}
	categories := map[string]bool{"auth": true, "money": true, "tenant": true, "migrations": true, "types": true, "style": true, "arch": true, "other": true}
	for i, e := range p.Packages {
		fail := func(field, msg string) error {
			return fmt.Errorf("pack %s entry %q (%d) field %s: %s", p.Stack, e.Name, i+1, field, msg)
		}
		if strings.TrimSpace(e.Name) == "" || names[e.Name] {
			return fail("name", "required and unique")
		}
		names[e.Name] = true
		if e.Manager != "composer" && e.Manager != "npm" && e.Manager != "go" && e.Manager != "none" {
			return fail("manager", "expected composer, npm, go or none")
		}
		if strings.TrimSpace(e.Install) == "" {
			return fail("install", "required")
		}
		if strings.TrimSpace(e.Facts) == "" {
			return fail("facts", "required package claim")
		}
		if _, err := eval(e.When, nil); err != nil {
			return fail("when", err.Error())
		}
		for _, cmd := range append(append([]string{}, e.Enable...), e.PostUpdate...) {
			if strings.TrimSpace(cmd) == "" {
				return fail("enable/post_update", "empty command")
			}
		}
		for _, group := range []struct {
			name  string
			paths []string
		}{{"rules", e.Rules}, {"templates", e.Templates}} {
			for _, f := range group.paths {
				if _, err := p.ReadAsset(f); err != nil {
					return fail(group.name, err.Error())
				}
			}
		}
		for _, c := range e.Checks {
			if strings.TrimSpace(c.ID) == "" || ids[c.ID] {
				return fail("checks.id", "required and unique")
			}
			ids[c.ID] = true
			if strings.TrimSpace(c.Command) == "" {
				return fail("checks.command", "required for "+c.ID)
			}
			if !categories[c.Category] {
				return fail("checks.category", "unknown category for "+c.ID)
			}
		}
		if e.DocsMCP != nil && (strings.TrimSpace(e.DocsMCP.Name) == "" || strings.TrimSpace(e.DocsMCP.Command) == "") {
			return fail("docs_mcp", "name and command required")
		}
	}
	return nil
}

// ReadAsset returns a copy of an embedded rule, script or template. Consumers
// preserve its relative path when copying it into a foundations block.
func (p *Pack) ReadAsset(name string) ([]byte, error) {
	if !fs.ValidPath(name) || name == "." || p.assets == nil {
		return nil, fmt.Errorf("asset: invalid path %q", name)
	}
	return fs.ReadFile(p.assets, path.Join(p.root, name))
}

// Select preserves package/check order and deduplicates rule/template paths at
// first use. It validates unknown flags even when their value is false.
func (p *Pack) Select(flags Flags) (Selection, error) {
	s := Selection{Stack: p.Stack, Packages: []Entry{}, Rules: []string{}, Checks: []Check{}, Templates: []string{}}
	for k := range flags {
		if !knownFlags[k] {
			return s, fmt.Errorf("answers: unknown flag %q", k)
		}
	}
	if err := p.Validate(); err != nil {
		return s, err
	}
	rules := map[string]bool{}
	templates := map[string]bool{}
	for _, e := range p.Packages {
		yes, err := eval(e.When, flags)
		if err != nil {
			return s, err
		}
		if !yes {
			continue
		}
		s.Packages = append(s.Packages, e)
		s.Checks = append(s.Checks, e.Checks...)
		for _, f := range e.Rules {
			if !rules[f] {
				s.Rules = append(s.Rules, f)
				rules[f] = true
			}
		}
		for _, f := range e.Templates {
			if !templates[f] {
				s.Templates = append(s.Templates, f)
				templates[f] = true
			}
		}
	}
	return s, nil
}

// ShowJSON is the stable serialization boundary for architect packs show --json.
func (p *Pack) ShowJSON(flags Flags) ([]byte, error) {
	s, err := p.Select(flags)
	if err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	return append(b, '\n'), err
}
