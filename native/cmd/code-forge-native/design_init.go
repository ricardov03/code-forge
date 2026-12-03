package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/design"
)

func init() { designSubs["init"] = runDesignInit }

func runDesignInit(args []string) int {
	plan := ""
	if len(args) == 2 && args[0] == "--plan" {
		plan = args[1]
		if plan != "" && plan[0] != '-' {
			args = nil
		}
	}
	if len(args) != 0 {
		if len(args) == 1 && metaIsHelp(args[0]) {
			fmt.Fprintln(safeStdout, "usage: code-forge design init [--plan <full-plan>]")
			return 0
		}
		fmt.Fprintln(safeStderr, "usage: code-forge design init [--plan <full-plan>]")
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(safeStderr, err)
		return 1
	}
	var pages []string
	if plan != "" {
		planPath := plan
		if !filepath.IsAbs(planPath) {
			planPath = filepath.Join(root, planPath)
		}
		data, e := os.ReadFile(planPath)
		if e != nil {
			fmt.Fprintln(safeStderr, "design init:", e)
			return 1
		}
		blocks, _, _ := parsePlan(string(data))
		pages, e = planDesignPages(blocks)
		if e != nil {
			fmt.Fprintln(safeStderr, "design init:", e)
			return 1
		}
	}
	created, err := design.Init(root)
	if err != nil {
		fmt.Fprintln(safeStderr, "design init:", err)
		return 1
	}
	if plan != "" {
		if err = design.SyncScope(filepath.Join(root, "design"), pages); err != nil {
			fmt.Fprintln(safeStderr, "design init:", err)
			return 1
		}
	}
	fmt.Fprintf(safeStdout, "design init: %d files created\n", len(created))
	return 0
}
