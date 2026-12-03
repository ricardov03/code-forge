package main

import (
	"fmt"
	"os"

	"github.com/ricardov03/code-forge/native/design"
)

func init() { designSubs["init"] = runDesignInit }

func runDesignInit(args []string) int {
	if len(args) != 0 {
		if len(args) == 1 && metaIsHelp(args[0]) {
			fmt.Fprintln(safeStdout, "usage: code-forge design init")
			return 0
		}
		fmt.Fprintln(safeStderr, "usage: code-forge design init")
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(safeStderr, err)
		return 1
	}
	created, err := design.Init(root)
	if err != nil {
		fmt.Fprintln(safeStderr, "design init:", err)
		return 1
	}
	fmt.Fprintf(safeStdout, "design init: %d files created\n", len(created))
	return 0
}
