package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ricardov03/code-forge/native/architecture"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/yamledit"
	"gopkg.in/yaml.v3"
)

func architectApply(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	return func(out, errOut io.Writer) int {
		flags, pos, problem := nodeFlags(args, []string{"json", "dry-run"}, nil)
		if problem != "" || len(pos) != 1 {
			fmt.Fprintln(errOut, "usage: code-forge architect apply [--dry-run] [--json]")
			return 2
		}
		root := physicalCwd()
		plan, err := architectApplyPlan(root)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if _, dry := flags["dry-run"]; !dry {
			for _, f := range plan.Files {
				target := filepath.Join(root, f.Path)
				if err = architectApplySafe(root, f.Path); err == nil {
					err = os.MkdirAll(filepath.Dir(target), 0755)
				}
				if err == nil {
					err = cfxWriteNew(target, f.Content)
				}
				if err != nil {
					fmt.Fprintln(errOut, err)
					return 1
				}
			}
		}
		if _, ok := flags["json"]; ok {
			return architectJSON(out, plan)
		}
		for _, cmd := range plan.Commands {
			fmt.Fprintln(out, cmd)
		}
		fmt.Fprintf(out, "foundations %s\n", plan.Block)
		return 0
	}, 0, true
}

type architectApplyFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
type architectPlan struct {
	Commands []string             `json:"commands"`
	Block    string               `json:"block"`
	Files    []architectApplyFile `json:"files"`
}

// Reject symlink parents and leaves before any apply write, including unchanged files.
func architectApplySafe(root, rel string) error {
	if filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(filepath.Clean(rel), "../") {
		return fmt.Errorf("unsafe apply path %s", rel)
	}
	p := root
	for _, s := range strings.Split(filepath.ToSlash(rel), "/") {
		p = filepath.Join(p, s)
		st, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("apply refuses symlink %s", rel)
		}
	}
	return nil
}
func cfxWriteNew(file, text string) error {
	old, err := os.ReadFile(file)
	if err == nil {
		if string(old) == text {
			return nil
		}
		return cfxWrite(file, text)
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(file, []byte(text), 0644)
}

func architectApplyPlan(root string) (architectPlan, error) {
	p := architectPlan{}
	cfgFile := filepath.Join(root, ".code-forge.yml")
	data, err := os.ReadFile(cfgFile)
	if err != nil {
		return p, err
	}
	cfg, _, err := config.ParseTextOrdered(string(data), cfgFile)
	if err != nil {
		return p, err
	}
	project, err := architecture.Read(root, cfg)
	if err != nil {
		return p, err
	}
	add := func(rel, text string) error {
		if err := architectApplySafe(root, rel); err != nil {
			return err
		}
		p.Files = append(p.Files, architectApplyFile{rel, text})
		return nil
	}
	for _, e := range project.Selection.Packages {
		p.Commands = append(p.Commands, e.Install)
		p.Commands = append(p.Commands, e.Enable...)
	}
	context, _ := cfg["context"].(map[string]any)
	rules, _ := context["rules"].([]any)
	for _, f := range project.Selection.Rules {
		b, e := project.Pack.ReadAsset(f)
		if e != nil {
			return p, e
		}
		target := filepath.ToSlash(filepath.Join("docs/rules", project.Selection.Stack, strings.TrimPrefix(f, "rules/")))
		if err = add(target, string(b)); err != nil {
			return p, err
		}
		if !slices.ContainsFunc(rules, func(v any) bool { return v == target }) {
			rules = append(rules, target)
		}
	}
	for _, f := range project.Selection.Templates {
		b, e := project.Pack.ReadAsset(f)
		if e != nil {
			return p, e
		}
		old, e := os.ReadFile(filepath.Join(root, f))
		if e == nil && string(old) != string(b) {
			return p, fmt.Errorf("apply refuses to overwrite project template %s", f)
		}
		if e != nil && !os.IsNotExist(e) {
			return p, e
		}
		if err = add(f, string(b)); err != nil {
			return p, err
		}
	}
	gates, _ := cfg["gates"].(map[string]any)
	custom, _ := gates["custom"].([]any)
	for _, c := range project.Selection.Checks {
		if !c.Machine {
			continue
		}
		entry := map[string]any{"name": c.ID, "argv": []any{"sh", "-c", c.Command}, "category": c.Category, "hard": true}
		at := slices.IndexFunc(custom, func(v any) bool { m, _ := v.(map[string]any); return m["name"] == c.ID })
		if at >= 0 {
			old, _ := custom[at].(map[string]any)
			argv, _ := old["argv"].([]any)
			if !slices.Equal(argv, entry["argv"].([]any)) {
				return p, fmt.Errorf("apply gate conflicts with %s", c.ID)
			}
			old["category"], old["hard"] = c.Category, true
		} else {
			custom = append(custom, entry)
		}
	}
	servers := architectDocsServers(project)
	if len(servers) > 0 {
		registration, e := architectDocsRegistration(root, servers)
		if e != nil {
			return p, e
		}
		if err = add(".mcp.json", registration); err != nil {
			return p, err
		}
		for _, server := range servers {
			name := "docs-" + server.Name
			gate := map[string]any{"name": name, "argv": []any{"code-forge", "architect", "docs-check", "--server", server.Name}, "hard": true, "category": "other"}
			at := slices.IndexFunc(custom, func(v any) bool { m, _ := v.(map[string]any); return m["name"] == name })
			if at >= 0 {
				m, _ := custom[at].(map[string]any)
				argv, ok := m["argv"].([]any)
				if !ok || !slices.Equal(argv, gate["argv"].([]any)) {
					return p, fmt.Errorf("docs gate conflicts with %s", name)
				}
				m["hard"], m["category"] = true, "other"
			} else {
				custom = append(custom, gate)
			}
		}
	}
	text := string(data)
	for _, setting := range []struct {
		path  []string
		value any
	}{{[]string{"context", "rules"}, rules}, {[]string{"gates", "custom"}, custom}} {
		text, err = yamledit.SetOrSplice(text, setting.path, config.Ordered{}.Object(setting.value))
		if err != nil {
			return p, err
		}
	}
	if err = add(".code-forge.yml", text); err != nil {
		return p, err
	}
	// Use B800's allocator with the project pipeline ids (pipeline ids are lowercase).
	pipe := map[string]any{"root": ".", "steps": []any{}}
	raw, e := os.ReadFile(filepath.Join(root, "code-forge.pipeline.yml"))
	if e == nil {
		if err = yaml.Unmarshal(raw, &pipe); err != nil {
			return p, err
		}
	} else if !os.IsNotExist(e) {
		return p, e
	}
	steps, ok := pipe["steps"].([]any)
	if !ok {
		return p, fmt.Errorf("pipeline steps must be an array")
	}
	blocks := ledger.Object{}
	for _, item := range steps {
		s, ok := item.(map[string]any)
		if !ok {
			return p, fmt.Errorf("invalid pipeline step")
		}
		id, _ := s["id"].(string)
		blocks.Set(strings.ToUpper(id), nil)
		if s["skill"] == "code-forge:foundations" {
			p.Block = id
		}
	}
	addedStep := p.Block == ""
	if addedStep {
		p.Block = strings.ToLower(apfNextID(ledger.Object{{Key: "blocks", Value: blocks}}, nil))
		steps = append(steps, map[string]any{"id": p.Block, "skill": "code-forge:foundations", "needs": []any{}, "outcome": ".code-forge/foundations/" + p.Block + ".outcome.yml", "approval": "none"})
		pipe["steps"] = steps
	}
	dir := ".code-forge/foundations/" + p.Block
	brief := "# " + p.Block + " Foundations\n\nInstall and enable in this order; run under normal block gates:\n\n```sh\n" + strings.Join(p.Commands, "\n") + "\n```\n\n"
	clauses := []any{}
	for _, e := range project.Selection.Packages {
		clause := "Package present: " + e.Name + "; " + e.Facts
		clauses = append(clauses, map[string]any{"clause": clause, "tests": []any{}})
	}
	for _, c := range project.Selection.Checks {
		label := " passes: "
		if !c.Machine {
			label = " review: "
		}
		clauses = append(clauses, map[string]any{"clause": c.ID + label + c.Command, "tests": []any{}})
	}
	for _, server := range servers {
		clauses = append(clauses, map[string]any{"clause": "docs-" + server.Name + " passes: live docs MCP " + server.Name + " answers its documentation probe", "tests": []any{}})
	}
	brief += "Acceptance: " + dir + ".acc.yml\nRun code-forge gates run after installation. Do not add a PHPStan baseline.\n"
	b, marshalErr := yaml.Marshal(clauses)
	if marshalErr != nil {
		return p, marshalErr
	}
	if err = add(dir+".acc.yml", string(b)); err != nil {
		return p, err
	}
	if err = add(dir+".md", brief); err != nil {
		return p, err
	}
	if addedStep {
		if e == nil {
			var doc yaml.Node
			if err = yaml.Unmarshal(raw, &doc); err != nil {
				return p, err
			}
			var node yaml.Node
			if err = node.Encode(steps[len(steps)-1]); err != nil {
				return p, err
			}
			if len(doc.Content) == 0 {
				doc.Kind = yaml.DocumentNode
				doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
			}
			mapping := doc.Content[0]
			if mapping.Kind != yaml.MappingNode {
				return p, fmt.Errorf("pipeline must be a mapping")
			}
			found := false
			for i := 0; i < len(mapping.Content); i += 2 {
				if mapping.Content[i].Value == "steps" {
					if mapping.Content[i+1].Kind != yaml.SequenceNode {
						return p, fmt.Errorf("pipeline steps must be an array")
					}
					mapping.Content[i+1].Content = append(mapping.Content[i+1].Content, &node)
					found = true
				}
			}
			if !found {
				mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "steps"}, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{&node}})
			}
			// An empty document also needs the required project root.
			hasRoot := false
			for i := 0; i < len(mapping.Content); i += 2 {
				hasRoot = hasRoot || mapping.Content[i].Value == "root"
			}
			if !hasRoot {
				mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "root"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "."})
			}
			b, err = yaml.Marshal(&doc)
		} else {
			b, err = yaml.Marshal(pipe)
		}
		if err != nil {
			return p, err
		}
		if err = add("code-forge.pipeline.yml", string(b)); err != nil {
			return p, err
		}
	}
	return p, nil
}
