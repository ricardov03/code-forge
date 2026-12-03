package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

const mvpReleaseUsage = "usage: code-forge mvp release --run <r> [--json]\n"

func init() {
	mvpSubs["release"] = runMVPRelease
	helpCommands = append(helpCommands, helpEntry{name: "mvp release", summary: "Release landed MVP scope locally after full gates and a run check", options: []helpOption{{"--run <r>", "Active MVP run"}, {"--json", "Print the local tag, commit and blocks as JSON"}}})
	helpRefs["mvp release"] = helpRef{when: "Deliver the approved MVP locally after every In block has landed and a current full gate is green.", related: []string{"mvp approve", "gates run"}, flags: map[string]string{"--run": "Active run with signed MVP scope and landing evidence.", "--json": "Print the local release tag, commit and block ids."}, examples: []helpRefExample{helpRefEx("none", "mvp release --help")}, noJSONRun: "Needs approved landed scope, current full green gates and configured mvp.run_check.command; creates a local commit and tag only."}
}
func runMVPRelease(args []string) int {
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp release:", err); return 1 }
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpReleaseUsage)
		return 0
	}
	run := ""
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--run":
			if run != "" || i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				fmt.Fprint(safeStderr, mvpReleaseUsage)
				return 2
			}
			i++
			run = args[i]
		case "--json":
			if jsonOut {
				fmt.Fprint(safeStderr, mvpReleaseUsage)
				return 2
			}
			jsonOut = true
		default:
			fmt.Fprint(safeStderr, mvpReleaseUsage)
			return 2
		}
	}
	if run == "" {
		fmt.Fprint(safeStderr, mvpReleaseUsage)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	root := config.ProjectRootFor(cwd)
	record, err := state.ReadRun(home, run)
	if err != nil {
		return fail(err)
	}
	cfg, ok := mvp.Config(record)
	if !ok {
		c, _ := record.Get("config").(ledger.Object)
		snaps, _ := c.Get("snapshots").(ledger.Object)
		hash, _ := c.Get("hash").(string)
		cfg, _ = snaps.Get(hash).(ledger.Object)
	}
	configured, _ := cfg.Get("gates").(ledger.Object)
	p, safe := gates.Resolve(root, configured.Map())
	if !safe || !gates.ResolveCustom(&p, configured.Map()) {
		return fail(fmt.Errorf("cannot resolve full gates"))
	}
	tree := gates.TreeStamp(root)
	stamps := []string{gatesFullStamp(tree, p, configured.Map(), nil), gatesFullStamp(tree, p, configured.Map(), ledger.Object{{Key: "worktree", Value: ledger.Object{{Key: "path", Value: root}}}})}
	result, err := mvp.Release(home, run, root, stamps, autopilotNow())
	if err != nil {
		return fail(err)
	}
	if jsonOut {
		data, _ := json.Marshal(result)
		fmt.Fprintln(safeStdout, string(data))
	} else {
		fmt.Fprintf(safeStdout, "MVP released locally: %s at %s\n", result.Tag, result.Commit)
	}
	return 0
}
