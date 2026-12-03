package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

const mvpNoClockUsage = "usage: code-forge mvp start --no-clock --plan <plan> --run <r>\n"

func init() {
	mvpSubs["start"] = runMVPNoClockStart
	helpCommands = append(helpCommands, helpEntry{name: "mvp start", owner: true, summary: "Approve whole-plan delivery module by module without a clock", options: []helpOption{{"--no-clock", "Deliver all activities without a time cut"}, {"--plan <plan>", "Full approved and hardened plan"}, {"--run <r>", "Active run"}}})
	helpRefs["mvp start"] = helpRef{when: "Owner approves whole-project scope at a terminal after plan, hardening, architecture and full design approval.", related: []string{"mvp approve", "mvp release"}, flags: map[string]string{"--no-clock": "Keep every block, release activities in dependency order and report every four hours without risk or overrun alerts.", "--plan": "Exact full-scope plan whose signed plan and harden outcomes are approved.", "--run": "Active run; scope approval refuses under an active grant."}, examples: []helpRefExample{helpRefEx("none", "mvp start --help"), helpRefEx("mvp", "mvp start --no-clock --plan plan.md --run {run}")}}
}
func runMVPNoClockStart(args []string) int {
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpNoClockUsage)
		return 0
	}
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp start:", err); return 1 }
	usage := func() int { fmt.Fprint(safeStderr, mvpNoClockUsage); return 2 }
	values := map[string]string{}
	noClock := false
	for i := 0; i < len(args); i++ {
		key := args[i]
		if key == "--no-clock" {
			if noClock {
				return usage()
			}
			noClock = true
			continue
		}
		if (key != "--run" && key != "--plan") || values[key] != "" || i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return usage()
		}
		i++
		values[key] = args[i]
	}
	if !noClock || values["--run"] == "" || values["--plan"] == "" {
		return usage()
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
	plan := values["--plan"]
	if !filepath.IsAbs(plan) {
		plan = filepath.Join(cwd, plan)
	}
	data, err := os.ReadFile(plan)
	if err != nil {
		return fail(err)
	}
	parsed, _, _ := parsePlan(string(data))
	blocks := []mvp.Block{}
	for _, b := range parsed {
		blocks = append(blocks, mvp.Block{ID: b.id, Story: b.story, Activity: b.activity, Moscow: b.moscow, Lines: int(b.lines), DependsOn: b.dependsOn})
	}
	a, p, err := mvp.PrepareNoClock(home, values["--run"], root, plan, blocks, autopilotNow())
	if err != nil {
		return fail(err)
	}
	// Use the full-plan page coverage check as well as signed design prerequisites.
	if _, err = mvpApprovedDesign(root, parsed); err != nil {
		return fail(err)
	}
	preview, _ := json.MarshalIndent(p.Modules, "", "  ")
	fmt.Fprintf(safeStdout, "Whole plan sha %s; all %d blocks; no target\n%s\n", a.Scope.PlanSHA, len(a.Scope.In), preview)
	answer, err := autopilotConfirmPiped("Approve this whole plan and deliver each module locally without a clock?")
	if err != nil || answer != humanask.Confirmed {
		return fail(fmt.Errorf("cancelled; nothing was written"))
	}
	if !autopilotIsTTY() {
		return fail(fmt.Errorf("terminal disconnected"))
	}
	if _, err = mvpApprovedDesign(root, parsed); err != nil {
		return fail(err)
	}
	if err = mvp.StartNoClock(home, values["--run"], root, plan, blocks, a.ScopeSHA, autopilotNow()); err != nil {
		return fail(err)
	}
	return runAutopilot([]string{"start", "--run", values["--run"], "--mvp", "--until-done", "--delegate", "L2", "--allow", "close:routine", "--yes"})
}

// Only the no-clock release case is added to the shared MVP dispatcher.
func mvpNoClockRelease(args []string) (int, bool) {
	run := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--run":
			if run != "" || i+1 >= len(args) {
				return 0, false
			}
			i++
			run = args[i]
		case "--json":
			if asJSON {
				return 0, false
			}
			asJSON = true
		default:
			return 0, false
		}
	}
	if run == "" {
		return 0, false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return 0, false
	}
	record, err := state.ReadRun(home, run)
	if err != nil || record.Get("mvp_no_clock") == nil {
		return 0, false
	}
	fail := func(err error) (int, bool) { fmt.Fprintln(safeStderr, "mvp release:", err); return 1, true }
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	root := config.ProjectRootFor(cwd)
	return mvpNoClockReleaseAt(home, run, root, record, asJSON)
}

func mvpNoClockGateConfig(record ledger.Object) ledger.Object {
	cfg, ok := mvp.Config(record)
	if !ok {
		c, _ := record.Get("config").(ledger.Object)
		snaps, _ := c.Get("snapshots").(ledger.Object)
		hash, _ := c.Get("hash").(string)
		cfg, _ = snaps.Get(hash).(ledger.Object)
	}
	configured, _ := cfg.Get("gates").(ledger.Object)
	return configured
}

func mvpNoClockReleaseAt(home, run, root string, record ledger.Object, asJSON bool) (int, bool) {
	fail := func(err error) (int, bool) { fmt.Fprintln(safeStderr, "mvp release:", err); return 1, true }
	configured := mvpNoClockGateConfig(record)
	g, safe := gates.Resolve(root, configured.Map())
	if !safe || !gates.ResolveCustom(&g, configured.Map()) {
		return fail(fmt.Errorf("cannot resolve full gates"))
	}
	tree := gates.TreeStamp(root)
	stamps := []string{gatesFullStamp(tree, g, configured.Map(), nil), gatesFullStamp(tree, g, configured.Map(), ledger.Object{{Key: "worktree", Value: ledger.Object{{Key: "path", Value: root}}}})}
	result, err := mvp.ReleaseNoClock(home, run, root, stamps, autopilotNow())
	if err != nil {
		return fail(err)
	}
	if asJSON {
		data, _ := json.Marshal(result)
		fmt.Fprintln(safeStdout, string(data))
	} else {
		fmt.Fprintf(safeStdout, "MVP module released locally: %s at %s\n", result.Tag, result.Commit)
	}
	return 0, true
}

// mvpNoClockAfterLand is the land caller's module-delivery continuation.
// It runs full gates once for a complete module, never for individual parts.
func mvpNoClockAfterLand(home, run string, code int) int {
	if code != 0 {
		return code
	}
	record, err := state.ReadRun(home, run)
	if err != nil {
		fmt.Fprintln(safeStderr, "mvp delivery:", err)
		return 1
	}
	module, ready, err := mvp.NoClockDeliveryReady(home, run, record)
	if err != nil {
		fmt.Fprintln(safeStderr, "mvp delivery:", err)
		return 1
	}
	if !ready {
		return code
	}
	if len(module.Blocks) == 0 {
		fmt.Fprintln(safeStderr, "mvp delivery: module has no blocks")
		return 1
	}
	root, _ := record.Get("workspace").(string)
	if !filepath.IsAbs(root) {
		fmt.Fprintln(safeStderr, "mvp delivery: workspace must be an absolute path")
		return 1
	}
	// The blocks are already closed. Run the workspace's complete gate plan,
	// rather than taking the proof slot reserved for an open block.
	loaded, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(safeStderr, "mvp delivery:", err)
		return 1
	}
	configured, _ := loaded["gates"].(map[string]any)
	plan, safe := gates.Resolve(root, configured)
	if !safe || !gates.ResolveCustom(&plan, configured) {
		fmt.Fprintln(safeStderr, "mvp delivery: cannot resolve full gates")
		return 1
	}
	tree := gates.TreeStamp(root)
	stamp := gatesFullStamp(tree, plan, configured, nil)
	frozen := mvpNoClockGateConfig(record)
	frozenPlan, safe := gates.Resolve(root, frozen.Map())
	if !safe || !gates.ResolveCustom(&frozenPlan, frozen.Map()) || stamp != gatesFullStamp(tree, frozenPlan, frozen.Map(), nil) {
		fmt.Fprintln(safeStderr, "mvp delivery: workspace gates differ from the run's frozen gates")
		return 1
	}
	args := []string{"run", "--cwd", root}
	options, _ := gatesParse(args)
	// This continuation writes the run's signed evidence below; avoid separate
	// unscoped ledger rows from the workspace gate invocation.
	options.slug, options.slugGiven = "", true
	result := landCapture(func(step *landStep) int {
		code, native := gatesNativeStep(args, options, step)
		if !native {
			fmt.Fprintln(step.stderr, "mvp delivery: full gates need the native runner")
			return 1
		}
		return code
	}, nil)
	fmt.Fprint(safeStdout, result.output)
	fmt.Fprint(safeStderr, result.error)
	if result.code != 0 || result.data.Get("allOk") != true {
		return 1
	}
	if stamp == "" || tree != gates.TreeStamp(root) {
		fmt.Fprintln(safeStderr, "mvp delivery: workspace changed during full gates")
		return 1
	}
	results, _ := result.data.Get("results").([]any)
	for i, raw := range results {
		r := blockObject(raw)
		if r.Get("gate") == "test" && r.Get("ok") == true && r.Get("skipped") == false && r.Get("flaky") == nil {
			r.Set("full_stamp", stamp)
			results[i] = r
		}
	}
	if _, err = state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "scope", Value: "full"}, {Key: "all_ok", Value: true}, {Key: "results", Value: results}}); err != nil {
		fmt.Fprintln(safeStderr, "mvp delivery:", err)
		return 1
	}
	if code, handled := mvpNoClockReleaseAt(home, run, root, record, false); handled {
		return code
	}
	fmt.Fprintln(safeStderr, "mvp delivery: approved no-clock run missing after gates")
	return 1
}
