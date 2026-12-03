package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/blockopen"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

const mvpNextUsage = "usage: code-forge mvp next --run <r> [--json]\n"

func init() {
	mvpSubs["next"] = runMVPNext
	helpCommands = append(helpCommands, helpEntry{name: "mvp next", summary: "Promote released MVP Out work to normal levels behind full L2 debt reviews", options: []helpOption{{"--run <r>", "Released MVP run to promote"}, {"--json", "Print the phase 2 pipeline, plan path and hardening debt"}}})
	helpRefs["mvp next"] = helpRef{when: "Continue a locally released MVP using the Out list and the approved full plan.", related: []string{"mvp release", "block land", "review-file"}, flags: map[string]string{"--run": "Active run with signed MVP release evidence.", "--json": "Print pipeline entries, generated block plan path and queued L2 hardening debt."}, exits: map[int]string{1: "Run has no signed MVP release or its approved plan is unavailable."}, examples: []helpRefExample{helpRefEx("none", "mvp next --help"), helpRefEx("run", "mvp next --run {run} --json")}}
	// Keep the land barrier beside the MVP command. Wrap the registered handler
	// so single and batch land, including fallback paths, share the same check.
	land := blockSubs["land"]
	blockSubs["land"] = func(args []string) int {
		for _, arg := range args {
			if metaIsHelp(arg) {
				return land(args)
			}
		}
		flags, ids, message := landFlags(args)
		if message == "" && len(ids) > 0 && blockString(flags["run"]) != "" {
			home, err := os.UserHomeDir()
			if err == nil {
				run := blockString(flags["run"])
				record, err := state.ReadRun(home, run)
				if err == nil {
					if err := mvp.NextReady(home, run, record, ids); err != nil {
						fmt.Fprintln(safeStderr, "block land:", err)
						return 1
					}
				}
			}
		}
		return land(args)
	}
}
func runMVPNext(args []string) int {
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp next:", err); return 1 }
	usage := func() int { fmt.Fprint(safeStderr, mvpNextUsage); return 2 }
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, mvpNextUsage)
		return 0
	}
	run := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--run":
			if run != "" || i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return usage()
			}
			i++
			run = args[i]
		case "--json":
			if asJSON {
				return usage()
			}
			asJSON = true
		default:
			return usage()
		}
	}
	if run == "" {
		return usage()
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
	cfg, _, err := config.LoadOrdered(root)
	if err != nil {
		return fail(err)
	}
	proof := blockMap(cfg["proof"])
	tiers := blockMap(proof["tiers"])
	high, _ := blockMap(tiers["high"])["paths"].([]any)
	plan := []mvp.NextBlock{}
	// An already signed promotion is recovered without rerouting or rereading
	// a plan that phase 2 may legitimately have extended since promotion.
	if record.Get("mvp_next") == nil {
		a, err := mvp.Approved(home, run, record)
		if err != nil {
			return fail(err)
		}
		data, err := os.ReadFile(filepath.Join(root, a.Scope.Plan))
		if err != nil {
			return fail(err)
		}
		parsed, _, _ := parsePlan(string(data))
		for _, b := range parsed {
			normal := ledger.Object{}
			normal.Set("mode", "brief")
			normal.Delete("mvp_profile")
			_, _, decision, err := blockopen.PickLevel(home, run, b.id, map[string]any{"owned": b.owned, "lines": fmt.Sprint(int64(b.lines))}, normal, cfg)
			if err != nil {
				return fail(err)
			}
			level := blockString(decision.Get("answer"))
			if b.level > level {
				level = b.level
			}
			paths := []any{}
			for _, f := range b.owned {
				paths = append(paths, f)
			}
			if mvp.NextHighRisk(paths, nil, high) && level < "L2" {
				level = "L2"
			}
			plan = append(plan, mvp.NextBlock{ID: b.id, Level: level, Kind: "code", Owned: b.owned, DependsOn: b.dependsOn, Cases: int(b.cases), Lines: int(b.lines), Acceptance: b.acceptance, TestCommand: b.testCommand})
		}
	}
	result, err := mvp.Next(home, run, root, plan, high)
	if err != nil {
		return fail(err)
	}
	if asJSON {
		data, _ := json.Marshal(result)
		fmt.Fprintln(safeStdout, string(data))
	} else {
		fmt.Fprintf(safeStdout, "Phase 2: %d blocks · plan %s · normal per-risk levels\n", len(result.Pipeline), result.Plan)
		for _, d := range result.Debt {
			fmt.Fprintf(safeStdout, "L2 hardening debt: %s (%s)\n", d.Source, d.ReviewBlock)
		}
	}
	return 0
}
