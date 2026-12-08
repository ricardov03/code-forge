package main

import "github.com/ricardov03/code-forge/native/yamledit"

func init() {
	cfxRules = append(cfxRules, cfxRule{
		name: "runtime-max-procs", reason: "add automatic native CPU cap",
		byHand: "set runtime.max_procs: 0 in .code-forge.yml",
		applies: func(cfg map[string]any) bool {
			r, present := cfg["runtime"]
			if !present {
				return true
			}
			section, ok := r.(map[string]any)
			if !ok {
				return false
			}
			_, set := section["max_procs"]
			return !set
		},
		edit: func(text string) (string, error) {
			return yamledit.SetSpliceFirst(text, []string{"runtime", "max_procs"}, float64(0))
		},
		expect: func(cfg map[string]any) {
			r, ok := cfg["runtime"].(map[string]any)
			if !ok {
				r = map[string]any{}
				cfg["runtime"] = r
			}
			r["max_procs"] = float64(0)
		},
		hint: func(map[string]any) string { return "0 = auto: min(4, half the cores); GOMAXPROCS environment wins" },
	})
}
