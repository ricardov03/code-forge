package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/ricardov03/code-forge/native/blockopen"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func laneBlockLimit(value any) (int, error) {
	if value == nil {
		return 2, nil
	}
	n, ok := value.(float64)
	if !ok || n < 1 || n >= float64(math.MaxInt) || math.Trunc(n) != n {
		return 0, fmt.Errorf("lane.max_blocks must be a positive integer")
	}
	return int(n), nil
}

func runLanePin(args []string) int {
	fail := func(err error, code int) int {
		fmt.Fprintf(safeStderr, "lane pin: %v\n", err)
		if code == 2 {
			fmt.Fprint(safeStderr, lanePinUsage)
		}
		return code
	}
	run, base := "", ""
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if name == "--help" || name == "-h" {
			fmt.Fprint(safeStdout, lanePinUsage)
			return 0
		}
		if name != "--run" && name != "--base" {
			return fail(fmt.Errorf("unknown argument %s", args[i]), 2)
		}
		if !inline {
			if i+1 == len(args) || strings.HasPrefix(args[i+1], "--") {
				return fail(fmt.Errorf("%s needs a value", name), 2)
			}
			i++
			value = args[i]
		}
		target := &run
		if name == "--base" {
			target = &base
		}
		if *target != "" || value == "" {
			return fail(fmt.Errorf("%s needs one value", name), 2)
		}
		*target = value
	}
	if run == "" || base == "" {
		return fail(fmt.Errorf("--run and --base are required"), 2)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err, 1)
	}
	if err = lanePin(home, run, base); err != nil {
		return fail(err, 1)
	}
	fmt.Fprintf(safeStdout, "lane %s pinned; next: code-forge lane ready --run %s\n", run, run)
	return 0
}

// Validate git outside the short run lock, then compare the whole snapshot
// before publishing so a concurrent block open cannot escape ancestry checks.
func lanePin(home, run, ref string) error {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return err
	}
	if record.Get("lane") != nil {
		return fmt.Errorf("run %s is already a pinned lane", run)
	}
	workspace := blockString(record.Get("workspace"))
	base, err := blockopen.Resolve(workspace, ref)
	if err != nil {
		return err
	}
	branch, err := gitx.Run(workspace, "symbolic-ref", "--quiet", "--short", "HEAD")
	branch = strings.TrimSpace(branch)
	if err != nil || branch == "main" || branch == "master" || branch == "" {
		return fmt.Errorf("pin on a lane branch, separate from main")
	}
	if _, err := gitx.Run(workspace, "merge-base", "--is-ancestor", base, "HEAD"); err != nil {
		return fmt.Errorf("lane HEAD does not descend from base %s", base)
	}
	blocks := blockObject(record.Get("blocks"))
	for _, b := range blocks {
		sha := blockString(blockObject(b.Value).Get("base_sha"))
		if sha == "" {
			return fmt.Errorf("block %s has no base_sha; cannot prove it descends from base %s", b.Key, base)
		}
		if _, err := gitx.Run(workspace, "merge-base", "--is-ancestor", base, sha); err != nil {
			return fmt.Errorf("block %s base %s does not descend from base %s", b.Key, sha, base)
		}
	}
	cfg, err := runConfigInForce(record)
	if err != nil {
		return err
	}
	limit, err := laneBlockLimit(blockObject(cfg.Get("lane")).Get("max_blocks"))
	if err != nil {
		return err
	}
	if len(blocks) > limit {
		limit = len(blocks)
	}
	policy := ledger.Object{{Key: "base", Value: base}, {Key: "branch", Value: branch}, {Key: "max_blocks", Value: float64(limit)}}
	snapshot, _ := ledger.Stringify(record, false)
	return state.UpdateRun(home, run, func(current *ledger.Object) error {
		now, _ := ledger.Stringify(*current, false)
		if !bytes.Equal(snapshot, now) {
			return fmt.Errorf("run changed during lane pin; retry")
		}
		if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "lane.pin"}, {Key: "base", Value: base}, {Key: "branch", Value: branch}, {Key: "max_blocks", Value: float64(limit)}}); err != nil {
			return err
		}
		current.Set("lane", policy)
		return nil
	})
}
