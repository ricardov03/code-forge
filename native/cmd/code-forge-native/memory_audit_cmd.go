package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/memory"
)

func init() {
	helpCommands = append(helpCommands, helpEntry{name: "memory audit", summary: "Audit pack tokens and lesson usage or apply aging", options: []helpOption{helpJSONOption, {"--age", "Apply aging to generated idle lessons"}}})
	helpRefs["memory audit"] = helpRef{when: "Inspect published pack tokens, lesson use and idle runs; --age prunes generated idle lessons.", flags: map[string]string{"--age": "Apply aging using memory.age_after_runs; handwritten lessons are protected."}, examples: []helpRefExample{helpRefEx("none", "memory audit --json")}, related: []string{"memory list", "context pack"}}
}
func memoryAuditCommand(args []string) int {
	jsonOut, apply := false, false
	for _, a := range args {
		switch {
		case a == "--json" && !jsonOut:
			jsonOut = true
		case a == "--age" && !apply:
			apply = true
		default:
			fmt.Fprint(safeStderr, memoryAuditUsage)
			return 2
		}
	}
	root, err := os.Getwd()
	if err != nil {
		return memoryError(err)
	}
	root = config.ProjectRootFor(root)
	cfg, err := config.Load(root)
	if err != nil {
		return memoryError(err)
	}
	if apply && !memory.Enabled(cfg) {
		return memoryError(fmt.Errorf("memory: aging is disabled by memory.enabled"))
	}
	age, err := memory.AgeAfterRuns(cfg)
	if err != nil {
		return memoryError(err)
	}
	report, err := memory.Open(root).Audit(memory.AuditRequest{AgeAfterRuns: age, Apply: apply})
	if err != nil {
		return memoryError(err)
	}
	if jsonOut {
		raw, err := json.Marshal(report)
		if err != nil {
			return memoryError(err)
		}
		fmt.Fprintln(safeStdout, string(raw))
	} else {
		for _, p := range report.Packs {
			fmt.Fprintf(safeStdout, "%s/%s tokens=%d lessons=%s\n", p.Run, p.Block, p.Tokens, strings.Join(p.Lessons, ","))
		}
		fmt.Fprintf(safeStdout, "memory: %d pack(s), %d lesson(s), %d aging candidate(s)\n", len(report.Packs), len(report.Lessons), len(report.Aged))
	}
	return 0
}
