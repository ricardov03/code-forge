package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/ricardov03/code-forge/native/memory"
)

const memoryUsage = "usage: code-forge memory list [--json]\n"

func init() {
	routes["memory"] = runMemory
	helpCommands = append(helpCommands,
		helpEntry{name: "memory", summary: "Inspect local lesson memory", namespace: true},
		helpEntry{name: "memory list", summary: "List project lessons in deterministic order"},
	)
	helpRefs["memory"] = helpRef{when: "Inspect optional project-local lessons.", examples: []helpRefExample{helpRefEx("none", "memory --help")}, related: []string{"memory list", "context pack"}}
	helpRefs["memory list"] = helpRef{when: "Inspect stored lessons without changing them.", examples: []helpRefExample{helpRefEx("none", "memory list --json")}, related: []string{"memory", "context pack"}}
}
func runMemory(args []string) int {
	if len(args) > 0 && (args[len(args)-1] == "--help" || args[len(args)-1] == "-h") {
		fmt.Fprint(safeStdout, memoryUsage)
		return 0
	}
	if len(args) < 1 || args[0] != "list" || len(args) > 2 || len(args) == 2 && args[1] != "--json" {
		fmt.Fprint(safeStderr, memoryUsage)
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		return memoryError(err)
	}
	lessons, err := memory.Open(root).Lessons()
	if err != nil {
		return memoryError(err)
	}
	if len(args) == 2 {
		raw, err := json.Marshal(lessons)
		if err != nil {
			return memoryError(err)
		}
		fmt.Fprintln(safeStdout, string(raw))
	} else {
		for _, l := range lessons {
			fmt.Fprintf(safeStdout, "%s: %s\n", l.ID, l.Text)
		}
	}
	return 0
}
func memoryError(err error) int { fmt.Fprintln(safeStderr, err); return 1 }
