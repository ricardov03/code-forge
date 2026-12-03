package main

import (
	"fmt"
	"sort"
	"strings"
)

// Later MVP lanes register a subcommand with one init registration line.
var mvpSubs = map[string]func([]string) int{}

const mvpUsage = "usage: code-forge mvp <command> [options]\n"

func init() { routes["mvp"] = runMVP }
func mvpHelp() string {
	names := make([]string, 0, len(mvpSubs))
	for name := range mvpSubs {
		names = append(names, name)
	}
	sort.Strings(names)
	return mvpUsage + "commands: " + strings.Join(names, ", ") + "\n"
}
func runMVP(args []string) int {
	if len(args) > 0 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpHelp())
		return 0
	}
	if len(args) > 0 {
		if args[0] == "release" {
			if code, handled := mvpNoClockRelease(args[1:]); handled {
				return code
			}
		}
		if fn := mvpSubs[args[0]]; fn != nil {
			return fn(args[1:])
		}
	}
	fmt.Fprint(safeStderr, mvpHelp())
	return 2
}
