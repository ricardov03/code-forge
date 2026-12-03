package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/memory"
)

const memoryUsage = "usage: code-forge memory list [--json]\n       code-forge memory capture --run <id> [--json]\n       code-forge memory audit [--json] [--age]\n"

const memoryListUsage = "usage: code-forge memory list [--json]\n"
const memoryCaptureUsage = "usage: code-forge memory capture --run <id> [--json]\n"
const memoryAuditUsage = "usage: code-forge memory audit [--json] [--age]\n"

func init() {
	routes["memory"] = runMemory
	helpCommands = append(helpCommands,
		helpEntry{name: "memory", summary: "Inspect local lesson memory", namespace: true},
		helpEntry{name: "memory list", summary: "List project lessons in deterministic order", options: []helpOption{helpJSONOption}},
	)
	helpCommands = append(helpCommands, helpEntry{name: "memory capture", summary: "Capture lessons from confirmed signed events", options: []helpOption{helpRunOption, helpJSONOption}})
	helpRefs["memory capture"] = helpRef{when: "Learn from confirmed events in this workspace's run.", examples: []helpRefExample{helpRefEx("run", "memory capture --run {run} --json")}, related: []string{"memory list", "context pack"}}
	helpRefs["memory"] = helpRef{when: "Inspect optional project-local lessons.", examples: []helpRefExample{helpRefEx("none", "memory --help")}, related: []string{"memory list", "context pack"}}
	helpRefs["memory list"] = helpRef{when: "Inspect stored lessons without changing them.", examples: []helpRefExample{helpRefEx("none", "memory list --json")}, related: []string{"memory", "context pack"}}
}
func runMemory(args []string) int {
	if len(args) > 0 && (args[len(args)-1] == "--help" || args[len(args)-1] == "-h") {
		usage := memoryUsage
		if len(args) > 1 {
			switch args[0] {
			case "list":
				usage = memoryListUsage
			case "capture":
				usage = memoryCaptureUsage
			case "audit":
				usage = memoryAuditUsage
			}
		}
		fmt.Fprint(safeStdout, usage)
		return 0
	}
	if len(args) > 0 && args[0] == "audit" {
		return memoryAuditCommand(args[1:])
	}
	if len(args) > 0 && args[0] == "capture" {
		return memoryCaptureCommand(args[1:])
	}
	if len(args) < 1 || args[0] != "list" || len(args) > 2 || len(args) == 2 && args[1] != "--json" {
		usage := memoryUsage
		if len(args) > 0 && args[0] == "list" {
			usage = memoryListUsage
		}
		fmt.Fprint(safeStderr, usage)
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		return memoryError(err)
	}
	root = config.ProjectRootFor(root)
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

func memoryCaptureCommand(args []string) int {
	if len(args) < 2 || args[0] != "--run" || len(args) > 3 || len(args) == 3 && args[2] != "--json" {
		fmt.Fprint(safeStderr, memoryCaptureUsage)
		return 2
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
	report := memory.CaptureReport{Candidates: []memory.CaptureCandidate{}, Disabled: !memory.Enabled(cfg)}
	if memory.Enabled(cfg) {
		home, err := os.UserHomeDir()
		if err != nil {
			return memoryError(err)
		}
		report, err = memory.CaptureRunReport(root, home, args[1], autopilotRedact)
		if err != nil {
			return memoryError(err)
		}
	}
	if len(args) == 3 {
		raw, _ := json.Marshal(report)
		fmt.Fprintln(safeStdout, string(raw))
	} else {
		fmt.Fprintf(safeStdout, "memory: captured %d event(s)\n", report.Captured)
	}
	return 0
}

// End capture uses the run's frozen configuration and workspace, independent of
// the shell directory. Failure is visible without undoing a completed run end.
func memoryCaptureEndedRun(home, run string, record ledger.Object) error {
	cfg, err := runConfigInForce(record)
	if err != nil {
		return err
	}
	settings, _ := runDeepMap(cfg).(map[string]any)
	if !memory.Enabled(settings) {
		return nil
	}
	workspace, ok := record.Get("workspace").(string)
	if !ok || !filepath.IsAbs(workspace) {
		return fmt.Errorf("memory: run workspace must be an absolute path")
	}
	_, err = memory.CaptureRun(config.ProjectRootFor(workspace), home, run, autopilotRedact)
	return err
}
