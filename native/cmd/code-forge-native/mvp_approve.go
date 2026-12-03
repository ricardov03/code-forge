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

const mvpApproveUsage = "usage: code-forge mvp approve --run <r> --scope <file>\n"

func init() {
	mvpSubs["approve"] = runMVPApprove
	helpCommands = append(helpCommands, helpEntry{name: "mvp approve", owner: true, summary: "Approve an exact MVP scope and start its soft clock", options: []helpOption{{"--run <r>", "Active run"}, {"--scope <file>", "Scope JSON proposed by mvp cut"}}})
	helpRefs["mvp approve"] = helpRef{when: "Owner approves the exact cut at a terminal after plan, hardening, architecture and design approval.", related: []string{"mvp cut", "autopilot start"}, flags: map[string]string{"--scope": "Scope JSON proposed by mvp cut."}, examples: []helpRefExample{helpRefEx("none", "mvp approve --help"), helpRefEx("mvp", "mvp approve --run {run} --scope scope.json")}}
}
func runMVPApprove(args []string) int {
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp approve:", err); return 1 }
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpApproveUsage)
		return 0
	}
	values := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a != "--run" && a != "--scope") || values[a] != "" || i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			fmt.Fprint(safeStderr, mvpApproveUsage)
			return 2
		}
		i++
		values[a] = args[i]
	}
	if values["--run"] == "" || values["--scope"] == "" {
		fmt.Fprint(safeStderr, mvpApproveUsage)
		return 2
	}
	if !autopilotIsTTY() {
		return fail(fmt.Errorf("owner approval requires a terminal"))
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
	path := values["--scope"]
	if !strings.HasPrefix(path, "/") {
		path = cwd + string(os.PathSeparator) + path
	}
	a, err := mvp.PrepareApproval(home, values["--run"], root, path, autopilotNow())
	if err != nil {
		return fail(err)
	}
	preview, _ := a.Scope.JSON()
	fmt.Fprintf(safeStdout, "Scope sha %s\n%s", a.ScopeSHA, preview)
	answer, err := autopilotConfirmPiped("Approve this exact MVP scope and start its clock?")
	if err != nil || answer != humanask.Confirmed {
		return fail(fmt.Errorf("cancelled; nothing was written"))
	}
	if !autopilotIsTTY() {
		return fail(fmt.Errorf("terminal disconnected"))
	}
	if err = mvp.Approve(home, values["--run"], root, path, a.ScopeSHA, autopilotNow()); err != nil {
		return fail(err)
	}
	fmt.Fprintln(safeStdout, "MVP scope approved; clock started")
	return 0
}

func mvpStartCheck(home, run string, record ledger.Object, flags autopilotFlags) error {
	if !flags.bools["mvp"] {
		return nil
	}
	a, err := mvp.Approved(home, run, record)
	if err != nil {
		return &runFail{err.Error(), false}
	}
	ids := []string{}
	for _, s := range a.Scope.In {
		ids = append(ids, s.Block)
	}
	if supplied := flags.values["blocks"]; supplied != "" && supplied != strings.Join(ids, ",") {
		return &runFail{"--mvp blocks must equal approved scope; only the owner may drop scope", false}
	}
	flags.values["blocks"] = strings.Join(ids, ",")
	flags.bools["until-done"] = true
	return nil
}
