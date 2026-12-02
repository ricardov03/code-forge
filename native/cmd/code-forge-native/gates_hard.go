package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
)

func hardGateRefusal(cfg map[string]any, name string) string {
	for _, id := range gates.HardNames(blockMap(cfg["gates"])) {
		if name == id {
			return "hard gate " + id + " cannot be waived; fix the check"
		}
	}
	return ""
}
func hardChecks(root string, cfg map[string]any, errOut io.Writer) error {
	configured := blockMap(cfg["gates"])
	for _, w := range gates.HardWarnings(configured) {
		fmt.Fprintln(errOut, w)
	}
	_, err := gates.RunHard(context.Background(), root, configured)
	return err
}
func gatesPrecommit(args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(safeStdout, "usage: code-forge gates precommit [--json]")
		return 0
	}
	flags, pos, problem := nodeFlags(args, []string{"json"}, nil)
	if problem != "" || len(pos) != 0 {
		fmt.Fprintln(safeStderr, "usage: code-forge gates precommit [--json]")
		return 2
	}
	root := physicalCwd()
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(safeStderr, err)
		return 1
	}
	configured := blockMap(cfg["gates"])
	for _, w := range gates.HardWarnings(configured) {
		fmt.Fprintln(safeStderr, w)
	}
	results, err := gates.RunHard(context.Background(), root, configured)
	if _, json := flags["json"]; json {
		if architectJSON(safeStdout, map[string]any{"results": results, "ok": err == nil}) != 0 {
			return 1
		}
	} else if err == nil {
		fmt.Fprintln(safeStdout, "hard checks passed: "+strings.Join(gates.HardNames(configured), ", "))
	}
	if err != nil {
		fmt.Fprintln(safeStderr, err)
		return 1
	}
	return 0
}
