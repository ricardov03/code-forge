package main

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/architecture"
	"github.com/ricardov03/code-forge/native/config"
	"io"
)

func architectRules(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	return func(out, errOut io.Writer) int {
		flags, pos, problem := nodeFlags(args, []string{"json"}, nil)
		if problem != "" || len(pos) != 1 {
			fmt.Fprintln(errOut, "usage: code-forge architect rules [--json]")
			return 2
		}
		root := physicalCwd()
		cfg, err := config.Load(root)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		p, err := architecture.Read(root, cfg)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		rules := p.Rules()
		if _, json := flags["json"]; json {
			return architectJSON(out, rules)
		}
		for _, r := range rules {
			fmt.Fprintf(out, "%s decision=%s machine=%t check=%s\n", r.ID, r.Decision, r.Machine, r.CheckID)
		}
		return 0
	}, 0, true
}
