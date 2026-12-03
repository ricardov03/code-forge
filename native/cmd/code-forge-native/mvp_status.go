package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/ricardov03/code-forge/native/mvp"
)

const mvpStatusUsage = "usage: code-forge mvp status --run <r> [--json]\n"

func init() {
	mvpSubs["status"] = runMVPStatus
	helpCommands = append(helpCommands, helpEntry{name: "mvp status", summary: "Show MVP clock, progress, risk and ETA in one screen", options: []helpOption{{"--run <r>", "MVP run"}, {"--json", "Print the same status facts as JSON"}}})
	helpRefs["mvp status"] = helpRef{when: "Read elapsed versus target hours, done versus In blocks, burn line, risk, ETA and estimate source from a signed MVP approval.", related: []string{"mvp approve", "autopilot status"}, flags: map[string]string{"--run": "Run with signed mvp.approved evidence.", "--json": "Print status fields including elapsed_hours, target_hours, done, total, expected_done, at_risk, eta and estimate_source."}, exits: map[int]string{1: "Run is unavailable or has no signed MVP approval."}, examples: []helpRefExample{helpRefEx("none", "mvp status --help"), helpRefEx("mvp", "mvp status --run {run} --json")}}
}

func runMVPStatus(args []string) int {
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpStatusUsage)
		return 0
	}
	run, jsonFlag, message := statusFlags(args)
	if message != "" || run == "" {
		fmt.Fprint(safeStderr, mvpStatusUsage)
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp status:", err); return 1 }
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err)
	}
	s, err := mvp.ReadStatus(home, run, autopilotNow())
	if err != nil {
		return fail(err)
	}
	if jsonFlag {
		data, err := json.Marshal(s)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(safeStdout, string(data))
	} else {
		fmt.Fprint(safeStdout, s.Text())
	}
	return 0
}
