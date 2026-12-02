package contextpack

import "github.com/ricardov03/code-forge/native/architecture"

func appendArchitectureContext(root string, header *[]string, cfg map[string]any, command []string) error {
	*header = append(*header, architectureContext(cfg, command)...)
	p, err := architecture.Optional(root, cfg)
	if err != nil {
		return refusal(err.Error())
	}
	if p != nil {
		*header = append(*header, split(p.Section())...)
		seen := map[string]bool{}
		for _, e := range p.Selection.Packages {
			if e.DocsMCP != nil && !seen[e.DocsMCP.Name] {
				seen[e.DocsMCP.Name] = true
				*header = append(*header, "docs-MCP: "+e.DocsMCP.Name+" — use this live docs MCP for library APIs; verify signatures before implementing. Run code-forge architect docs-check to verify it answers.")
			}
		}
	}
	return nil
}
