package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
)

const mvpDropUsage = "usage: code-forge mvp drop --run <r> --block <id,...> [--reason <text>]\n"

func init() {
	mvpSubs["drop"] = runMVPDrop
	autopilotFixedDeny = append(autopilotFixedDeny, ledger.Field{Key: "scope:drop", Value: "drop approved MVP scope"})
	helpCommands = append(helpCommands, helpEntry{name: "mvp drop", owner: true, summary: "Drop MVP blocks and their dependents after owner confirmation", options: []helpOption{{"--run <r>", "Active MVP run"}, {"--block <id,...>", "In blocks to drop, including their transitive dependents"}, {"--reason <text>", "Reason recorded in the signed scope revision"}}})
	helpRefs["mvp drop"] = helpRef{when: "Only the owner at a terminal can confirm removing MVP scope. Preview includes all transitive dependents; one signed revision moves them to phase 2 and removes them from the autopilot queue.", related: []string{"mvp status", "mvp approve"}, flags: map[string]string{"--run": "Active run with signed MVP approval.", "--block": "Comma-separated In block ids. Every transitive dependent is listed and dropped with them.", "--reason": "Optional explanation in the signed scope_drop row and Out list; defaults to Dropped by owner."}, examples: []helpRefExample{helpRefEx("none", "mvp drop --help"), helpRefEx("mvp", "mvp drop --run {run} --block B2")}}
}
func runMVPDrop(args []string) int {
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpDropUsage)
		return 0
	}
	values := map[string]string{}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if (flag != "--run" && flag != "--block" && flag != "--reason") || i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			fmt.Fprint(safeStderr, mvpDropUsage)
			return 2
		}
		if _, seen := values[flag]; seen {
			fmt.Fprint(safeStderr, mvpDropUsage)
			return 2
		}
		i++
		values[flag] = args[i]
	}
	if values["--run"] == "" || strings.TrimSpace(values["--block"]) == "" {
		fmt.Fprint(safeStderr, mvpDropUsage)
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp drop:", err); return 1 }
	if !autopilotIsTTY() {
		return fail(fmt.Errorf("owner drop requires a terminal"))
	}
	if os.Getenv("CODE_FORGE_RUN_ID") != "" {
		return fail(fmt.Errorf("scope:drop is owner-only; a delegate cannot drop scope"))
	}
	ids := []string{}
	for _, id := range strings.Split(values["--block"], ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			fmt.Fprint(safeStderr, mvpDropUsage)
			return 2
		}
		ids = append(ids, id)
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
	plan, err := mvp.PrepareDrop(home, values["--run"], root, ids, values["--reason"])
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(safeStdout, "Drop: %s\nReason: %s\n", strings.Join(plan.Revision.Dropped, ", "), plan.Revision.Reason)
	answer, err := autopilotConfirmPiped("Drop these blocks and all listed dependents to phase 2 as owner?")
	if err != nil || answer != humanask.Confirmed {
		return fail(fmt.Errorf("cancelled; nothing was written"))
	}
	if err = mvp.Drop(home, values["--run"], root, ids, values["--reason"], plan.Approval.ScopeSHA, autopilotNow(), autopilotIsTTY); err != nil {
		return fail(err)
	}
	fmt.Fprintln(safeStdout, "MVP scope dropped; moved to Out (phase 2)")
	return 0
}
