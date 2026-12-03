package main

import "fmt"

// Subcommands share the dispatcher signature func(args []string) int.
var designSubs = map[string]func([]string) int{
	"build":  runDesignBuild,
	"open":   runDesignOpen,
	"review": runDesignReview,
}

const designUsage = "usage: code-forge design init|check|status|build|open|review import|approve [options]\n"

func init() { routes["design"] = runDesign }

func runDesign(args []string) int {
	if len(args) > 0 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, designUsage)
		return 0
	}
	if len(args) > 0 {
		if sub := designSubs[args[0]]; sub != nil {
			return sub(args[1:])
		}
	}
	fmt.Fprint(safeStderr, designUsage)
	return 2
}
