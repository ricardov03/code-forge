package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/ricardov03/code-forge/native/architecture"
	"github.com/ricardov03/code-forge/native/packs"
)

const architectPacksUsage = "usage: code-forge architect packs list | show <stack> [--answers <yaml>] [--json]\n"

func architectPacks(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	return func(out, errOut io.Writer) int {
		flags, pos, problem := nodeFlags(args, []string{"json"}, []string{"answers"})
		if problem != "" || len(pos) < 2 || pos[0] != "packs" || (pos[1] != "list" && pos[1] != "show") || (pos[1] == "list" && (len(pos) != 2 || flags["answers"] != "")) || (pos[1] == "show" && len(pos) != 3) {
			fmt.Fprint(errOut, architectPacksUsage)
			return 2
		}
		names, err := packs.List()
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if pos[1] == "list" {
			if _, ok := flags["json"]; ok {
				return architectJSON(out, names)
			}
			for _, name := range names {
				fmt.Fprintln(out, name)
			}
			return 0
		}
		p, err := packs.Load(pos[2])
		if err != nil {
			fmt.Fprintf(errOut, "unknown stack %q; available: %s\n", pos[2], strings.Join(names, ", "))
			return 1
		}
		selected := packs.Flags{}
		if file := flags["answers"]; file != "" {
			a, err := architectReadAnswers(physicalCwd(), file)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 2
			}
			selected = architecture.Flags(architectChoices(a, "", false))
		}
		if _, ok := flags["json"]; ok {
			data, err := p.ShowJSON(selected)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
			_, err = out.Write(data)
			if err != nil {
				return 1
			}
			return 0
		}
		selection, err := p.Select(selected)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, "stack "+selection.Stack)
		for _, entry := range selection.Packages {
			fmt.Fprintln(out, "package "+entry.Name)
		}
		for _, rule := range selection.Rules {
			fmt.Fprintln(out, "rule "+rule)
		}
		for _, check := range selection.Checks {
			fmt.Fprintf(out, "check %s category=%s machine=%t\n", check.ID, check.Category, check.Machine)
		}
		return 0
	}, 0, true
}
