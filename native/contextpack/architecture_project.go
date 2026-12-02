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
	}
	return nil
}
