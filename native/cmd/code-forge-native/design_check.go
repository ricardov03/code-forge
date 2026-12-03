package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/design"
)

func init()                            { designSubs["check"] = runDesignCheck }
func runDesignCheck(args []string) int { return designReport(args, false) }

func designReport(args []string, status bool) int {
	verb := "check"
	if status {
		verb = "status"
	}
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		if len(args) == 1 && metaIsHelp(args[0]) {
			fmt.Fprintf(safeStdout, "usage: code-forge design %s [--json]\n", verb)
			return 0
		}
		fmt.Fprintf(safeStderr, "usage: code-forge design %s [--json]\n", verb)
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(safeStderr, err)
		return 1
	}
	report := design.Check(filepath.Join(root, "design"))
	if asJSON {
		data, _ := json.Marshal(report)
		fmt.Fprintln(safeStdout, string(data))
	} else {
		for _, p := range report.Problems {
			fmt.Fprintf(safeStderr, "%s: %s\n", p.File, p.Message)
		}
		for _, w := range report.Warnings {
			fmt.Fprintf(safeStderr, "warning: %s: %s\n", w.File, w.Message)
		}
		if status {
			for _, s := range report.Screens {
				state := "unapproved"
				if s.Stale {
					state = "stale"
				}
				if s.Approved {
					state = "approved"
				}
				fmt.Fprintf(safeStdout, "%s %s\n", s.Ref, state)
			}
			fmt.Fprintf(safeStdout, "allApproved: %t\n", report.AllApproved)
		} else if report.OK {
			fmt.Fprintln(safeStdout, "ok")
		}
	}
	if !status && !report.OK {
		return 1
	}
	return 0
}
