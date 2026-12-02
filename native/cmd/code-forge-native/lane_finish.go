package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/state"
)

type laneFinishTip struct {
	workspace, branch, base, head string
	reviewed, promoted            bool
	lanes                         []string
}

// Only signed integration evidence can identify the tip to review and promote.
// Lane approvals deliberately cannot satisfy this independent combined review.
func laneFinishRead(home, run string) (*laneFinishTip, error) {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return nil, err
	}
	if record.Get("status") != "active" || record.Get("lane") != nil {
		return nil, fmt.Errorf("finish needs an active integration run, separate from a lane")
	}
	cwd := blockString(record.Get("workspace"))
	top, err := gitx.RepoTop(cwd)
	if err != nil || proof.Real(cwd) != proof.Real(top) {
		return nil, fmt.Errorf("finish workspace must be the repository root")
	}
	branch, err := gitx.Run(top, "symbolic-ref", "--quiet", "--short", "HEAD")
	branch = strings.TrimSpace(branch)
	if err != nil || branch == "main" || branch == "master" {
		return nil, fmt.Errorf("finish on the separate integration branch")
	}
	if err := laneFinishClean(top, "integration checkout"); err != nil {
		return nil, err
	}
	head, err := gitx.Run(top, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	key, err := blockclose.ReadKey(home, run)
	if err != nil {
		return nil, err
	}
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), blockString(record.Get("project")))
	if err != nil {
		return nil, err
	}
	tip := &laneFinishTip{workspace: top, branch: branch}
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok || row["run"] != run {
			continue
		}
		event := row["event"]
		if event != "lane.combine" && event != "lane.combine.review" && event != "lane.combine.promoted" {
			continue
		}
		if !gatecheck.Verified(row, key) {
			return nil, fmt.Errorf("finish needs valid signed combine evidence")
		}
		if event == "lane.combine" {
			// Consecutive local combines form one unpromoted wave. Review
			// its entire delta, including lanes merged by earlier invocations.
			base, head := blockString(row["base"]), blockString(row["head"])
			if tip.head != base || tip.promoted {
				tip.base = base
				tip.lanes = nil
			}
			for _, v := range gates.Strings(row["lanes"]) {
				tip.lanes = append(tip.lanes, v)
			}
			tip.head = head
			tip.reviewed, tip.promoted = false, false
		}
		if row["head"] == tip.head && row["base"] == tip.base {
			if event == "lane.combine.review" {
				tip.reviewed = row["approved"] == true
			}
			if event == "lane.combine.promoted" {
				tip.promoted = true
			}
		}
	}
	if tip.base == "" || tip.head == "" {
		return nil, fmt.Errorf("finish needs signed combine evidence from lane combine")
	}
	if strings.TrimSpace(head) != tip.head {
		return nil, fmt.Errorf("combined tip changed; combine and review the new tip")
	}
	if _, err := gitx.Run(top, "merge-base", "--is-ancestor", tip.base, tip.head); err != nil {
		return nil, fmt.Errorf("combined tip does not descend from its signed base")
	}
	return tip, nil
}

func laneFinishClean(dir, label string) error {
	status, err := gitx.Run(dir, "status", "--porcelain")
	if err != nil || strings.TrimSpace(status) != "" {
		return fmt.Errorf("%s is dirty or unreadable", label)
	}
	return nil
}

// Reuse review's child runner for bounded process groups and PID cleanup. The
// ordinary review flow creates its own review-only run in this detached tree.
func laneFinishReview(tip *laneFinishTip) error {
	trial, err := os.MkdirTemp("", "code-forge-combined-review-")
	if err != nil {
		return err
	}
	if _, err := gitx.Run(tip.workspace, "worktree", "add", "--detach", trial, tip.head); err != nil {
		os.Remove(trial)
		return err
	}
	defer func() {
		if _, err := gitx.Run(tip.workspace, "worktree", "remove", trial); err != nil {
			fmt.Fprintf(safeStderr, "lane combine: kept review checkout %s: %v\n", trial, err)
		}
	}()
	binary, err := runWorkerBinary()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "code-forge-combined-review-pids-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	env := []string{}
	for _, kv := range gitx.ChildEnv() {
		if !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") {
			env = append(env, kv)
		}
	}
	flow := &rvfFlow{in: rvfInput{self: binary, root: trial, tmp: tmp, childEnv: env}, live: map[int]bool{}}
	result := flow.exec([]string{"review", "--base", tip.base, "--intent", "Review the generated combined tip independently of lane approvals for correctness, security and test quality.", "--json"}, 16*time.Minute)
	fmt.Fprint(safeStderr, result.stderr)
	var verdict struct {
		OK     bool                                                              `json:"ok"`
		Base   string                                                            `json:"base"`
		Totals struct{ Files, Approved, Unavailable, Stopped, WithFindings int } `json:"totals"`
	}
	if result.code == nil || *result.code != 0 || json.Unmarshal([]byte(result.stdout), &verdict) != nil || !verdict.OK || verdict.Base != tip.base || verdict.Totals.Files == 0 || verdict.Totals.Approved != verdict.Totals.Files {
		return fmt.Errorf("combined tip review did not approve every reviewed file")
	}
	if err := laneFinishClean(trial, "review checkout"); err != nil {
		return err
	}
	head, err := gitx.Run(trial, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(head) != tip.head {
		return fmt.Errorf("review checkout changed its combined tip")
	}
	return nil
}

func laneFinishMain(top string) (string, func(), error) {
	listing, err := gitx.Run(top, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return "", nil, err
	}
	current := ""
	for _, field := range strings.Split(listing, "\x00") {
		if strings.HasPrefix(field, "worktree ") {
			current = strings.TrimPrefix(field, "worktree ")
		}
		if field == "branch refs/heads/main" {
			return current, func() {}, nil
		}
	}
	temp, err := os.MkdirTemp("", "code-forge-combine-main-")
	if err != nil {
		return "", nil, err
	}
	if _, err := gitx.Run(top, "worktree", "add", temp, "main"); err != nil {
		os.Remove(temp)
		return "", nil, err
	}
	return temp, func() {
		if _, err := gitx.Run(top, "worktree", "remove", temp); err != nil {
			fmt.Fprintf(safeStderr, "lane combine: kept main checkout %s: %v\n", temp, err)
		}
	}, nil
}

// Review and CI hold no block lock. A short final lock rechecks both checkouts
// and the signed tip immediately before the existing land fast-forward path.
func laneFinish(home, run string) error {
	tip, err := laneFinishRead(home, run)
	if err != nil {
		return err
	}
	main, cleanup, err := laneFinishMain(tip.workspace)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := laneFinishClean(main, "main checkout"); err != nil {
		return err
	}
	mainHead, err := gitx.Run(main, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	mainHead = strings.TrimSpace(mainHead)
	if mainHead == tip.head && tip.promoted {
		fmt.Fprintf(safeStdout, "combined tip %s already promoted\n", tip.head)
		return trivialAuditCombined(home, run, main, tip.lanes)
	}
	if _, err := gitx.Run(main, "merge-base", "--is-ancestor", mainHead, tip.base); mainHead != tip.head && err != nil {
		return fmt.Errorf("main moved beyond the combine base; recombine before promotion")
	}
	if !tip.reviewed {
		if err := laneFinishReview(tip); err != nil {
			return err
		}
		if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "lane.combine.review"}, {Key: "base", Value: tip.base}, {Key: "head", Value: tip.head}, {Key: "approved", Value: true}}); err != nil {
			return err
		}
	}
	// A review or generator must not move the integration tip before CI starts.
	if now, err := laneFinishRead(home, run); err != nil || now.head != tip.head {
		return fmt.Errorf("combined tip changed during review; nothing promoted")
	}
	record, err := state.ReadRun(home, run)
	if err != nil {
		return err
	}
	frozen, err := runConfigInForce(record)
	if err != nil {
		return err
	}
	if frozen == nil {
		return fmt.Errorf("finish needs the integration run config snapshot")
	}
	cfg := blockMap(runDeepMap(frozen))
	// One CI belongs to the generated combined SHA, even when per-block CI is
	// disabled. Reuse land's push/PR/poll/resume implementation, never lane tips.
	land := map[string]any{}
	for k, v := range blockMap(cfg["land"]) {
		land[k] = v
	}
	land["require_ci"] = "github"
	cfg["land"] = land
	notes, refusal, next := landCIGate(cfg, tip.workspace, "combine-"+run, tip.head, "main", "code-forge lane combine --finish --run "+run, safeStdout)
	if refusal != "" {
		return fmt.Errorf("combined CI: %s\nnext: %s", refusal, next)
	}
	for _, note := range notes {
		fmt.Fprintln(safeStdout, note)
	}
	// A known-red allowance in the caller's environment cannot approve a wave.
	runs, running, red, bad := landCIPoll(land, tip.workspace, tip.head)
	if bad != "" || len(runs) == 0 || len(running) > 0 || len(red) > 0 {
		return fmt.Errorf("combined CI must be strictly green for %s", tip.head)
	}
	return state.WithBlockLock(home, run, "lane-combine", func() error {
		now, err := laneFinishRead(home, run)
		if err != nil || now.head != tip.head || now.base != tip.base || now.branch != tip.branch {
			return fmt.Errorf("combined tip changed while waiting; nothing promoted")
		}
		common, err := refguard.CommonDir(main)
		if err != nil {
			return err
		}
		return filelock.KeyedLock(filepath.Join(common, "lane-combine-promote"), func() error {
			branch, err := gitx.Run(main, "symbolic-ref", "--quiet", "--short", "HEAD")
			if err != nil || strings.TrimSpace(branch) != "main" {
				return fmt.Errorf("main checkout changed branch")
			}
			if err := laneFinishClean(main, "main checkout"); err != nil {
				return err
			}
			current, err := gitx.Run(main, "rev-parse", "HEAD")
			if err != nil || strings.TrimSpace(current) != mainHead {
				return fmt.Errorf("main changed while waiting; nothing promoted")
			}
			refguard.Authorize(main)
			if _, err := gitx.WithEnv(main, refguard.LandEnv("combine-"+run), "merge", "--ff-only", "--", tip.head); err != nil {
				return err
			}
			if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "lane.combine.promoted"}, {Key: "base", Value: tip.base}, {Key: "head", Value: tip.head}}); err != nil {
				return err
			}
			fmt.Fprintf(safeStdout, "combined tip %s promoted to main\n", tip.head)
			return trivialAuditCombined(home, run, main, tip.lanes)
		})
	})
}
