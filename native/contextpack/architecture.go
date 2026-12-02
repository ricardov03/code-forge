package contextpack

import "github.com/ricardov03/code-forge/native/gates"

func architectureContext(cfg map[string]any, command []string) []string {
	configured, _ := cfg["gates"].(map[string]any)
	names := gates.HardNames(configured)
	if len(names) == 0 {
		return nil
	}
	lines := []string{"## before commit (architecture checks)", argvText(append(append([]string{}, command...), "gates", "precommit"))}
	for _, name := range names {
		lines = append(lines, "- "+name+" (hard gate; fix failures before review and commit)")
	}
	return lines
}
