package main

import (
	"fmt"
	"sort"
	"strings"
)

// Other bench lanes register their subcommands in init; f5 contributes mvp.
var benchSubs = map[string]func(args []string) int{}

func init() {
	routes["bench"] = runBench
	helpCommands = append(helpCommands, helpEntry{name: "bench", summary: "Run frozen benchmarks", namespace: true})
	helpRefs["bench"] = helpRef{when: "List benchmark subcommands.", examples: []helpRefExample{helpRefEx("none", "bench --help")}, related: []string{"bench mvp", "bench review"}}
}
func runBench(args []string) int {
	if len(args) > 0 {
		if f := benchSubs[args[0]]; f != nil {
			return f(args[1:])
		}
	}
	keys := make([]string, 0, len(benchSubs))
	for k := range benchSubs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	usage := "usage: code-forge bench <" + strings.Join(keys, "|") + "> [options]\n"
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(safeStdout, usage)
		return 0
	}
	fmt.Fprint(safeStderr, usage)
	return 2
}
