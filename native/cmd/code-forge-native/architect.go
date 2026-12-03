package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/archdoc"
)

const architectCheckUsage = "usage: code-forge architect check [--file <path>] [--json]\n"
const architectUsage = "usage: code-forge architect [--answers <yaml>] [--update] [--json]\nAvailable commands:\n  packs       Inspect embedded stack packs\n  check       Validate architecture decisions\n  apply       Prepare architecture foundations\n  rules       List architecture rules\n  docs-check  Probe live documentation MCPs\n"

func init() {
	routes["architect"] = smallVerb{name: "architect", usage: architectUsage, subs: []string{"check", "apply", "rules", "docs-check", "packs"}, subUsage: map[string]string{"packs": architectPacksUsage, "check": architectCheckUsage, "apply": "usage: code-forge architect apply [--dry-run] [--json]\n", "rules": "usage: code-forge architect rules [--json]\n", "docs-check": "usage: code-forge architect docs-check [--server <id>] [--timeout-ms <n>] [--json]\n"}, prepare: prepareArchitect}.run
}

// Keep subcommand dispatch here so apply can register without changing check.
func prepareArchitect(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	if len(args) > 0 && args[0] == "packs" {
		return architectPacks(args)
	}
	if len(args) > 0 && args[0] == "docs-check" {
		return architectDocsCheck(args)
	}
	if len(args) > 0 && args[0] == "rules" {
		return architectRules(args)
	}
	if len(args) > 0 && args[0] == "apply" {
		return architectApply(args)
	}
	if len(args) == 0 || args[0] != "check" {
		return architectInterview(args)
	}
	return func(out, errOut io.Writer) int {
		flags, pos, problem := nodeFlags(args, []string{"json"}, []string{"file"})
		if problem != "" || len(pos) != 1 || pos[0] != "check" {
			fmt.Fprint(errOut, architectCheckUsage)
			return 2
		}
		file := flags["file"]
		if file == "" {
			file = archdoc.DefaultFile
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(physicalCwd(), file)
		}
		rows, err := archdoc.Read(file)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if _, ok := flags["json"]; ok {
			return architectJSON(out, rows)
		}
		for _, d := range rows {
			fmt.Fprintf(out, "%s [%s] %s: %s (%s)\n", d.ID, d.Area, d.Decision, d.Choice, d.Status)
		}
		return 0
	}, 0, true
}

func architectJSON(out io.Writer, v any) int {
	if json.NewEncoder(out).Encode(v) != nil {
		return 1
	}
	return 0
}
