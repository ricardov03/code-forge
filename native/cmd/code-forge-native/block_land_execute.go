package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/daemonclient"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/gosafe"
	"github.com/ricardov03/code-forge/native/humancheck"
	"github.com/ricardov03/code-forge/native/landmerge"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/state"
)

func landExecute(args []string, flags map[string]any, home, run, id string, record, entry ledger.Object, fallback func() int) int {
	return landExecuteWithReason(args, flags, home, run, id, record, entry, func(handoverReason) int { return fallback() })
}

func landExecuteWithReason(args []string, flags map[string]any, home, run, id string, record, entry ledger.Object, fallback func(handoverReason) int) (code int) {
	stderr := &landErrorStream{}
	landStart, landOK := stepNow(), false                                                     // B950
	defer func() { landAfter(stderr, home, run, id, landStart, landOK, code, stderr.last) }() // B950, B821
	beforeLog := []any{}
	begin := func() { beforeLog = gatesBreadcrumbName("block") }
	finish := func() {
		if code != 0 {
			var message any
			if stderr.last != "" {
				message = stderr.last
			}
			nativeVerbFailure("block", "", append([]string{"land"}, args...), code, message, beforeLog)
		}
	}
	report, transcript := blockString(flags["report"]), blockString(flags["transcript"])
	maxMs := int64(1800000)
	if raw, ok := flags["max"].(string); ok {
		maxMs, _ = landMax(raw)
	}
	json, merge, skip := flags["json"] == true, flags["merge"] == true, flags["no-merge-gate"] == true
	step := "join"
	next := closeCommand([]string{"code-forge", "review-file", "--wait-block", id, "--run", run})
	joinMs, gatesMs := int64(0), int64(0)
	var mergeGateMs any
	mergeGateTree, mergeGateReason := "", ""
	emit := func(out ledger.Object) {
		data, _ := ledger.Stringify(out, false)
		fmt.Fprintln(safeStdout, string(data))
	}
	stop := func(reason string) int {
		// No suite ran when gates.test is missing, so ignored files are not the cause.
		if step == "merge-gate" && !strings.Contains(reason, landMergeHint) && !strings.HasPrefix(reason, landNoSuite) {
			reason += "\n" + landMergeHint
		}
		if step == "join" && strings.Split(reason, "\n")[0] == "wait_timeout" {
			argv := []string{"code-forge", "block", "land", id, "--run", run, "--report", report, "--transcript", transcript, "--max", fmt.Sprintf("%.0fs", math.Max(1800, math.Ceil(float64(maxMs)/500)))}
			if merge {
				argv = append(argv, "--merge")
			}
			if skip {
				argv = append(argv, "--no-merge-gate")
			}
			if flags["copy-links"] == true {
				argv = append(argv, "--copy-links")
			}
			if json {
				argv = append(argv, "--json")
			}
			next = closeCommand(argv)
		}
		reason = strings.TrimSpace(reason)
		fmt.Fprintf(stderr, "block %s land stopped at %s: %s\nnext: %s\n", id, step, reason, next)
		if json {
			emit(ledger.Object{{Key: "block", Value: id}, {Key: "event", Value: "refused"}, {Key: "step", Value: step}, {Key: "reason", Value: reason}, {Key: "next", Value: next}})
		}
		return 1
	}
	// Refusals before a child step still append Node's timing row.
	timing := func() {
		row := ledger.Object{{Key: "event", Value: "land.timing"}, {Key: "block", Value: id}, {Key: "join_ms", Value: joinMs}, {Key: "gates_ms", Value: gatesMs}, {Key: "merge_gate_ms", Value: mergeGateMs}, {Key: "parallel", Value: true}}
		if mergeGateTree != "" {
			row.Set("merge_gate_reused", true)
			row.Set("merge_gate_tree", mergeGateTree)
		}
		if mergeGateReason != "" {
			row.Set("merge_gate_reason", mergeGateReason)
		}
		if _, err := state.WriteSigned(home, run, row); err != nil {
			fmt.Fprintln(stderr, "block land:", err)
			code = 1
		}
	}
	if entry == nil {
		begin()
		defer finish()
		defer timing()
		return stop("unknown block in run " + run)
	}
	if _, ok := entry.Get("status").(string); !ok {
		return fallback(hLandStatusShape)
	}
	retry := entry.Get("status") == "closed" || entry.Get("status") == humancheck.DeferredStatus // B632
	if entry.Get("status") != "open" && !retry {
		begin()
		defer finish()
		defer timing()
		return stop("block is " + blockString(entry.Get("status")) + ", not open")
	}
	if retry && entry.Get("worktree") == nil {
		// A closed block without a recorded worktree cannot be retried; keep
		// the plain refusal a closed block had before B343, ahead of the state
		// checks that hand over to Node.
		begin()
		defer finish()
		defer timing()
		return stop("block is closed, not open")
	}
	if !landRetryStateSafe(record, retry) || !blockStorageSafe(home, run, record) {
		return fallback(blockStateHandoverReason(record, "land", hLandStateStorage))
	}
	workspace := blockString(record.Get("workspace"))
	tree, err := proof.BlockTree(workspace, entry)
	if err != nil {
		begin()
		defer finish()
		defer timing()
		return stop(err.Error())
	}
	if tree == nil {
		begin()
		defer finish()
		defer timing()
		return stop("block has no recorded worktree and branch")
	}
	top, err := gitx.RepoTop(tree.Path)
	if err != nil {
		return fallback(hLandWorktreeRepo)
	}
	main, err := gitx.RepoTop(workspace)
	if err != nil {
		return fallback(hLandMainRepo)
	}
	cfg, ok := blockSnapshot(record)
	if !ok {
		return fallback(hLandConfigDaemon)
	}
	// B789: the daemon only carries the review join; with native.daemon:
	// false the join runs in this process (landJoinStep).
	daemonOn := daemonclient.Enabled(cfg)
	mergeGate := merge && !skip && blockMap(cfg["gates"])["merge_gate"] != false
	// B979: the tip green CI proved (land.require_ci), "" without the gate.
	ciProved := ""
	// B765: land.require_ci refuses before any write when the block tip's CI
	// is not green; it runs ahead of every Node hand-over below.
	if merge {
		// B964: the land fast checks, before any CI push, rebase or gate.
		fastBase := blockString(entry.Get("base_branch"))
		if fastBase == "" {
			fastBase = "main"
		}
		if problems := landFastChecks(top, fastBase, "HEAD"); len(problems) > 0 {
			step = "fast-checks"
			return stop("the land fast checks fail:\n  " + strings.Join(problems, "\n  "))
		}
		provider, bad := landCIRequired(cfg)
		if bad != "" {
			step = "ci"
			return stop(bad)
		}
		if provider != "" {
			branch := blockString(blockObject(entry.Get("worktree")).Get("branch"))
			sha, err := gitx.Run(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
			if branch == "" || err != nil || strings.TrimSpace(sha) == "" {
				step = "ci"
				return stop("cannot resolve the tip of block branch " + branch)
			}
			out := io.Writer(safeStdout)
			if json {
				out = stderr
			}
			resume := landCIResume([]string{id}, run, flags)
			notes, refusal, ciNext := landCIGate(cfg, main, id, strings.TrimSpace(sha), blockString(entry.Get("base_branch")), resume, out)
			if refusal != "" {
				step, next = "ci", landFirst(ciNext, next)
				return stop(refusal)
			}
			for _, line := range notes {
				fmt.Fprintln(out, line)
			}
			// B979 (B803 for one block): the CI wait above holds no lock, so
			// the tip CI proved must still be the branch tip.
			ciProved = strings.TrimSpace(sha)
			if reason := landCITipMoved(main, id, branch, ciProved); reason != "" {
				step = "ci"
				return stop(reason)
			}
		}
	}
	if retry {
		begin()
		defer finish()
		defer timing()
	}
	if !retry {
		dry := &landStep{preflight: true}
		if landJoinStep(daemonOn, id, run, tree.Workspace, "0ms", 0, dry) == landHandover {
			return fallback(hLandStepHandoverJoin)
		}
		gateArgs := []string{"run", "--run", run, "--block", id, "--changed", "--cwd", tree.Workspace}
		gateOptions, message := gatesParse(gateArgs)
		if message != "" {
			return fallback(hLandGatesParse)
		}
		// B979 (B910 for one block): green CI already ran the full suite on
		// this tip, so the local test gate is skipped; the other gates and
		// the merge gate still run.
		gateOptions.noTest = ciProved != ""
		// B450: only a run record that names another run or has no
		// workspace path still hands the gates step over to Node.
		if _, safe := gatesNativeStep(gateArgs, gateOptions, dry); !safe {
			return fallback(hLandStepHandoverGates)
		}
		if mergeGate {
			// Check the full-suite dialect before close can publish. The trial
			// worktree will use the main checkout's committed gate configuration.
			fullArgs := []string{"run", "--cwd", tree.Workspace}
			fullOptions, _ := gatesParse(fullArgs)
			if _, safe := gatesNativeStep(fullArgs, fullOptions, dry); !safe {
				return fallback(hLandMergeGate)
			}
		}
		files, err := landClaimFiles(home, run, id, top, main, record, entry)
		if err != nil {
			return fallback(hLandClaimFiles)
		}
		// Close must also accept the ownership that auto-claim will publish.
		encoded, _ := ledger.Stringify(record, false)
		predicted, _ := ledger.DecodeObject(encoded)
		blocks := blockObject(predicted.Get("blocks"))
		predictedEntry := blockObject(blocks.Get(id))
		claimed, _ := predictedEntry.Get("owned_files").([]any)
		kinds := blockObject(predictedEntry.Get("owned_kinds")).Clone()
		for _, file := range files {
			claimed = append(claimed, file)
			kinds.Set(file, owned.PathKind(top, file))
		}
		predictedEntry.Set("owned_files", claimed)
		predictedEntry.Set("owned_kinds", kinds)
		blocks.Set(id, predictedEntry)
		predicted.Set("blocks", blocks)
		dry.record = predicted
		closeArgs := []string{id, "--run", run, "--report", report, "--transcript", transcript, "--json"}
		closeReason := hLandStepHandoverClose
		if blockCloseStepWithReason(closeArgs, dry, &closeReason) == landHandover {
			return fallback(closeReason)
		}
		if err := landAutoClaim(home, run, id, top, record, files, io.Discard, true); err != nil {
			return fallback(hLandStepHandoverClaim)
		}
		// All hand-over predicates are settled. No code below this point starts Node.
		begin()
		defer finish()
		defer timing()
		deadline := time.Now().Add(time.Duration(maxMs) * time.Millisecond)
		print := io.Writer(safeStdout)
		if json {
			print = stderr
		}
		if err := landAutoClaim(home, run, id, top, record, files, print, false); err != nil {
			return stop(err.Error())
		}
		// B814: a merge conflict land cannot resolve stops here, before join,
		// gates and close, so the block stays open.
		if merge {
			if base := blockString(entry.Get("base_branch")); base != "" {
				branch := blockString(blockObject(entry.Get("worktree")).Get("branch"))
				conflicts, err := lcfPrecheck(main, base, top, landmerge.FromConfig(cfg))
				if err != nil {
					return stop(err.Error())
				}
				if len(conflicts) > 0 {
					step = "merge"
					next = closeCommand([]string{"code-forge", "block", "rebase", id, "--run", run})
					if err := landConflictRow(home, run, id, conflicts, next); err != nil {
						fmt.Fprintln(stderr, "block land:", err)
					}
					return stop(lcfPrecloseReason(branch, base, conflicts))
				}
			}
		}
		stamp := func() (string, error) {
			head, err := gitx.Run(top, "rev-parse", "--verify", "HEAD")
			if err != nil {
				return "", fmt.Errorf("cannot stamp block worktree")
			}
			status, err := gitx.Run(top, "status", "--porcelain", "--untracked-files=all")
			if err != nil {
				return "", fmt.Errorf("cannot stamp block worktree")
			}
			return head + "\n" + status, nil
		}
		before, err := stamp()
		if err != nil {
			return stop(err.Error())
		}
		if ciProved != "" {
			fmt.Fprintf(print, "gates: block %s tip %s has green CI; local test gate skipped (B910)\n", id, landCIShort(ciProved))
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		gating := make(chan landResult, 1)
		runGates := func() landResult {
			started := time.Now()
			defer func() { gatesMs += time.Since(started).Milliseconds() }()
			return landCapture(func(s *landStep) int {
				// B363: land merges onto the new tip and its merge gate tests the
				// merged tree, so a stale base gates on with the one WARN line that
				// gates run --allow-stale-base prints (land prints the gate stderr).
				fmt.Fprint(s.stderr, gatesStaleWarning(home, run, id))
				code, safe := gatesNativeStep(gateArgs, gateOptions, s)
				if !safe {
					return landHandover
				}
				return code
			}, ctx)
		}
		gosafe.Go("land-gates", func() { gating <- runGates() })
		join := func() string {
			started := time.Now()
			defer func() { joinMs = time.Since(started).Milliseconds() }()
			var joined landResult
			for attempt := 0; attempt < 3; attempt++ {
				remaining := max(int64(0), time.Until(deadline).Milliseconds())
				if remaining == 0 {
					return "wait_timeout"
				}
				duration := fmt.Sprintf("%dms", remaining)
				if remaining > 9999999 {
					duration = fmt.Sprintf("%ds", remaining/1000)
				}
				joined = landCapture(func(s *landStep) int {
					return landJoinStep(daemonOn, id, run, tree.Workspace, duration, time.Duration(remaining)*time.Millisecond, s)
				}, nil)
				for _, line := range strings.Split(joined.error, "\n") {
					if strings.HasPrefix(line, "auto-requeue ") {
						fmt.Fprintln(stderr, line)
					}
				}
				findings := false
				values, _ := joined.data.Get("files").([]any)
				for _, v := range values {
					if blockObject(v).Get("status") == "findings" {
						findings = true
					}
				}
				if joined.code != 0 || joined.data.Get("done") != true || !findings {
					break
				}
			}
			if joined.code != 0 || joined.data.Get("done") != true {
				if joined.data.Get("status") == "wait_timeout" || joined.data.Get("reason") == "wait_timeout" || !time.Now().Before(deadline) {
					return "wait_timeout"
				}
				return landFirst(joined.error, blockString(joined.data.Get("message")), blockString(joined.data.Get("reason")), blockString(joined.data.Get("status")), "reviews did not finish")
			}
			values, _ := joined.data.Get("files").([]any)
			details := []string{}
			for _, v := range values {
				f := blockObject(v)
				if f.Get("status") == "excluded" || f.Get("outcome") == "approved" {
					continue
				}
				if len(details) == 0 {
					next = closeCommand([]string{"code-forge", "review-file", "--wait", blockString(f.Get("ticket"))})
				}
				outcome := blockString(f.Get("outcome"))
				if f.Get("outcome") == nil {
					outcome = blockString(f.Get("status"))
				}
				details = append(details, blockString(f.Get("file"))+": "+outcome)
				if ticket := blockString(f.Get("ticket")); ticket != "" {
					detail := landTicket(main, ticket)
					details = append(details, landFirst(strings.TrimSpace(detail.output), strings.TrimSpace(detail.error)))
				}
			}
			return strings.Join(details, "\n")
		}
		joinReason := join()
		if joinReason != "" {
			cancel()
		}
		gates := <-gating
		if joinReason == "" {
			after, err := stamp()
			if err != nil {
				return stop(err.Error())
			}
			if before != after {
				gates = runGates()
			}
		}
		gateReason := ""
		if gates.data.Get("cancelled") != true && (gates.code != 0 || gates.data.Get("allOk") != true) {
			gateReason = gates.error + landFirst(gates.output, "gates did not pass")
		}
		if joinReason != "" {
			if gateReason != "" {
				joinReason += "\ngates: " + gateReason
			}
			return stop(joinReason)
		}
		step = "gates"
		next = closeCommand([]string{"code-forge", "gates", "run", "--run", run, "--block", id, "--changed"})
		if gateReason != "" {
			return stop(gateReason)
		}
		fmt.Fprint(stderr, gates.error)
		step = "close"
		next = closeCommand(append([]string{"code-forge", "block", "close"}, closeArgs[:len(closeArgs)-1]...))
		closed := landCapture(func(s *landStep) int { return blockCloseStepWithReason(closeArgs, s, &closeReason) }, nil)
		if closed.code != 0 || closed.data.Get("status") != "closed" && closed.data.Get("status") != humancheck.DeferredStatus {
			if n, ok := closed.data.Get("next_command").(string); ok {
				next = n
			}
			return stop(landFirst(closed.error, blockString(closed.data.Get("reason")), blockString(closed.data.Get("status")), "close refused"))
		}
		fmt.Fprint(stderr, closed.error)
	}
	print := io.Writer(safeStdout)
	if json {
		print = stderr
	}
	step = "merge"
	base := blockString(entry.Get("base_branch"))
	if base == "" {
		return stop("block has no recorded base branch")
	}
	branch := blockString(blockObject(entry.Get("worktree")).Get("branch"))
	command := closeCommand([]string{"git", "-C", main, "merge", "--no-ff", "--no-edit", "--", branch})
	next = command
	if retry {
		if reason := landClosedHeadMoved(home, run, id, main, branch); reason != "" {
			next = closeCommand([]string{"code-forge", "status", "--run", run})
			return stop(reason)
		}
	}
	if !merge {
		fmt.Fprintln(print, "hint: the merge gate runs only with --merge")
		if json {
			emit(ledger.Object{{Key: "block", Value: id}, {Key: "event", Value: "closed"}, {Key: "merge", Value: command}})
		} else {
			fmt.Fprintf(safeStdout, "block %s closed; merge: %s\n", id, command)
		}
		landOK = true
		return 0
	}
	current, err := gitx.Run(main, "symbolic-ref", "-q", "HEAD")
	if err != nil || strings.TrimSpace(current) != "refs/heads/"+base {
		next = closeCommand([]string{"git", "-C", main, "checkout", base}) + " && " + command
		return stop("main checkout must be on recorded base branch " + base)
	}
	status, err := gitx.Run(main, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return stop(landGitError(err, "cannot check main checkout"))
	}
	if status != "" {
		next = closeCommand([]string{"git", "-C", main, "status", "--short"})
		return stop("main checkout is dirty; commit or stash its changes before merging")
	}
	status, err = gitx.Run(top, "status", "--porcelain", "--untracked-files=all")
	if err != nil || status != "" {
		next = closeCommand([]string{"git", "-C", top, "status", "--short"})
		return stop("block worktree is dirty or unreadable; commit and review its changes before merging")
	}
	// B979 (B804 for one block): only the commit green CI proved is merged.
	if ciProved != "" {
		if reason := landCITipMoved(main, id, branch, ciProved); reason != "" {
			step = "ci"
			return stop(reason)
		}
	}
	// B797: main moved only by lands, releases and plain commits since the
	// last land.
	if bad, reviewed, err := refguard.Unsafe(main, base); err == nil && len(bad) > 0 {
		step = "main-reflog"
		next = closeCommand([]string{"git", "-C", main, "reflog", "show", base})
		return stop(refguard.Refusal(base, main, reviewed, bad))
	}
	// B986: a block branch that adds a file over land.max_file_mb is not merged.
	if refusal := landBigFileRefusal(main, landBigFileLimit(cfg), branch, base); refusal != "" {
		step, next = "size", closeCommand([]string{"git", "-C", top, "log", "--stat", base + ".." + branch})
		return stop(refusal)
	}
	// B795: land.auto_resolve from the run-start config snapshot.
	auto := landmerge.FromConfig(cfg)
	gatedTree := ""
	if mergeGate {
		step = "merge-gate"
		next = closeCommand([]string{"code-forge", "gates", "run", "--cwd", tree.Workspace})
		started := time.Now()
		failure := landMergeGateWith(home, blockString(record.Get("project")), run, id, main, tree.Path, workspace, branch, base, entry, flags["copy-links"] == true, auto)
		if failure.elapsed != nil {
			mergeGateMs = *failure.elapsed
		}
		if len(failure.conflicts) > 0 {
			step, next = "merge", command
			if err := landConflictRow(home, run, id, failure.conflicts, command); err != nil {
				fmt.Fprintln(stderr, "block land:", err)
			}
			return stop(lcfReason(failure.conflicts))
		}
		if failure.reason != "" {
			return stop(failure.reason)
		}
		gatedTree = failure.tree
		if failure.reusedTree != "" {
			mergeGateTree = failure.reusedTree
			fmt.Fprintf(print, "merge gate: reused green full suite on tree %.12s\n", mergeGateTree)
		} else if failure.gateReused != "" {
			mergeGateTree, mergeGateReason = failure.gateReused, failure.scopeReason
			fmt.Fprintf(print, "merge gate: reused green gate on tree %.12s (gate_reused)\n", mergeGateTree)
		} else if failure.selected == 0 {
			fmt.Fprintf(print, "merge gate: no test selected (%s); test gate skipped\n", failure.scopeReason)
		} else {
			fmt.Fprintf(print, "merge gate: scoped tests passed (%d files, %s, %.1fs)\n", failure.selected, failure.scopeReason, float64(time.Since(started).Milliseconds())/1000)
		}
	} else {
		fmt.Fprintln(stderr, "warning: merge gate skipped; the merged tree was not checked")
	}
	localTip := ""
	var resolved, conflicts []landmerge.File
	if len(landLocalCommands(cfg)) > 0 {
		step, next = "local-checks", command
		ctx, cancel := context.WithTimeout(context.Background(), time.Until(landStart.Add(time.Duration(maxMs)*time.Millisecond)))
		defer cancel()
		var err error
		localTip, resolved, err = landLocalTrial(ctx, cfg, main, branch, gatedTree, auto, print, json, emit)
		if err != nil {
			return stop(err.Error())
		}
	}
	step = "merge"
	next = command
	// B795: an append-only conflict is resolved (to the tree the merge gate
	// checked); any other conflict aborts the merge, so main is unchanged.
	// B797: the merge (and a resolved merge's commit) carries the land
	// token and reflog action.
	refguard.Authorize(main)
	var output string
	if localTip != "" {
		output, err = gitx.WithEnv(main, refguard.LandEnv(id), "merge", "--ff-only", "--", localTip)
	} else {
		resolved, conflicts, output, err = lcfMerge(main, branch, auto, gatedTree, refguard.LandEnv(id))
	}
	if len(conflicts) > 0 {
		if err := landConflictRow(home, run, id, conflicts, command); err != nil {
			fmt.Fprintln(stderr, "block land:", err)
		}
		return stop(lcfReason(conflicts))
	}
	if err != nil {
		next = closeCommand([]string{"git", "-C", main, "status"})
		return stop(landFirst(landGitError(err, ""), output, "git merge failed; main is unchanged"))
	}
	if len(resolved) > 0 {
		fmt.Fprintf(print, "merge: resolved append-only conflicts: %s\n", landmerge.Describe(resolved))
		if err := landResolvedRow(home, run, id, resolved); err != nil {
			fmt.Fprintln(stderr, "block land:", err)
		}
	}
	// B960: land.after in main and the block.landed row, before the push.
	step = "after"
	if err := landAfterRun(home, run, cfg, main, []string{id}, print); err != nil {
		if after, ok := err.(*landAfterError); ok {
			next = after.next
		}
		return stop(err.Error())
	}
	// B430: main first; push after the merge (flag --push or land.push).
	if landPushWanted(flags, cfg) {
		step = "push"
		next = closeCommand([]string{"git", "-C", main, "push", "origin", base})
		if _, err := landPush(home, run, []string{id}, main, base, flags["watch-ci"] == true, landBigFileLimit(cfg), print); err != nil {
			return stop(err.Error())
		}
	}
	// B796: the block's open CI pull requests are done once it landed.
	landCICloseLanded(cfg, main, id, base, print)
	if json {
		landed := ledger.Object{{Key: "block", Value: id}, {Key: "event", Value: "landed"}, {Key: "merge", Value: command}}
		if mergeGateReason != "" {
			landed.Set("merge_gate_reason", mergeGateReason)
		}
		emit(landed)
	} else {
		fmt.Fprintf(safeStdout, "block %s landed\n", id)
	}
	landOK = true
	return 0
}

// landClosedHeadMoved guards a retried land, which skips join, gates and close:
// it merges only the branch head that close checked, as recorded in the done
// file's commit. A missing record or a moved branch refuses the merge.
func landClosedHeadMoved(home, run, id, main, branch string) string {
	recorded := ""
	if id != "." && id != ".." && !strings.ContainsAny(id, "/\\\x00") {
		if data, err := os.ReadFile(filepath.Join(home, ".code-forge", "runs", run, "blocks", id+".done.json")); err == nil {
			if done, err := ledger.DecodeObject(data); err == nil && (done.Get("status") == "closed" || done.Get("status") == humancheck.DeferredStatus) {
				recorded, _ = done.Get("commit").(string)
			}
		}
	}
	if !blockCommit.MatchString(recorded) {
		return "closed block has no recorded close commit; refusing to merge a branch head that close did not check"
	}
	current, err := gitx.Run(main, "rev-parse", "--verify", "--end-of-options", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		return "cannot resolve block branch " + branch
	}
	if current = strings.TrimSpace(current); current != recorded {
		return fmt.Sprintf("branch %s moved after close (closed at %.12s, now %.12s); commits added after close were not reviewed or gated", branch, recorded, current)
	}
	return ""
}

type landMergeResult struct {
	reason      string
	tree        string           // B795: the merged tree the gate checked
	conflicts   []landmerge.File // B795: a trial-merge conflict land does not resolve
	elapsed     *int64
	reusedTree  string
	gateReused  string // B393: tree of the block's own green gate, reused
	selected    int    // B404: test files the scoped merge gate ran; -1 without a test command
	scopeReason string // import_graph or go_only
}

// The trial merge and the merge gate run in an isolated sibling worktree.
// Cleanup finishes before the checked parent identities are compared or main
// is merged. B404: the gate runs the tests selected from what the merge
// changed (landMergeScope), never the full suite; a green full suite already
// recorded for the merged tree is still reused.
func landMergeGate(home, project, run, id, main, treePath, workspace, branch, base string, entry ledger.Object, copyLinks ...bool) landMergeResult {
	return landMergeGateWith(home, project, run, id, main, treePath, workspace, branch, base, entry, len(copyLinks) != 0 && copyLinks[0], landmerge.Legacy())
}

// landMergeGateWith is landMergeGate with land.auto_resolve (B795): the trial
// merge resolves append-only conflicts the way the merge into main will.
func landMergeGateWith(home, project, run, id, main, treePath, workspace, branch, base string, entry ledger.Object, copyLinks bool, auto landmerge.Settings) (result landMergeResult) {
	mainHead, err := gitx.Run(main, "rev-parse", "--verify", "HEAD")
	if err != nil {
		result.reason = "cannot resolve merge parents"
		return
	}
	blockHead, err := gitx.Run(main, "rev-parse", "--verify", "refs/heads/"+branch)
	if err != nil {
		result.reason = "cannot resolve merge parents"
		return
	}
	prefix, err := gitx.Run(workspace, "rev-parse", "--show-prefix")
	if err != nil {
		result.reason = "cannot resolve merge-gate workspace prefix"
		return
	}
	prefix = strings.TrimSuffix(prefix, "\n")
	if strings.HasPrefix(prefix, "..") || filepath.IsAbs(prefix) {
		result.reason = "merge-gate workspace prefix is outside the repository"
		return
	}
	started := time.Now()
	temporary, err := os.MkdirTemp(filepath.Dir(treePath), ".merge-gate-")
	if err != nil {
		result.reason = err.Error()
		return
	}
	added := false
	func() {
		defer func() {
			elapsed := time.Since(started).Milliseconds()
			result.elapsed = &elapsed
			_, err := gitx.Run(main, "worktree", "remove", "--force", temporary)
			if added && err != nil {
				result.reason = "cannot remove merge-gate worktree " + temporary + ": " + landGitError(err, "")
			}
			_ = os.RemoveAll(temporary)
		}()
		if _, err := gitx.Run(main, "worktree", "add", "--detach", temporary, strings.TrimSpace(mainHead)); err != nil {
			result.reason = landGitError(err, "cannot create merge-gate worktree")
			return
		}
		added = true
		_, conflicts, output, err := lcfMerge(temporary, strings.TrimSpace(blockHead), auto, "", nil)
		if len(conflicts) > 0 {
			result.conflicts = conflicts
			result.reason = lcfReason(conflicts)
			return
		}
		if err != nil {
			result.reason = landFirst(landGitError(err, ""), output, "trial merge failed")
			return
		}
		mergedTree, err := gitx.Run(temporary, "rev-parse", "HEAD^{tree}")
		if err != nil {
			result.reason = "cannot resolve merge-gate tree"
			return
		}
		mergedTree = strings.TrimSpace(mergedTree)
		result.tree = mergedTree
		gateWorkspace := filepath.Join(temporary, prefix)
		loaded, err := config.Load(gateWorkspace)
		if err != nil {
			result.reason = err.Error()
			return
		}
		settings, err := config.MergeGateSettings(loaded)
		if err != nil {
			result.reason = err.Error()
			return
		}
		if len(settings.Links) == 0 && len(settings.Setup) == 0 && gatesReusableFull(gateWorkspace) {
			result.reusedTree = mergedTree
			return
		}
		if err := landPrepareMergeGate(main, temporary, gateWorkspace, settings, copyLinks); err != nil {
			result.reason = err.Error()
			return
		}
		cwd := filepath.Join(temporary, prefix)
		owned := gates.Strings(entry.Get("owned_files"))
		scope, err := landMergeScope(cwd, "HEAD^1", "HEAD", gates.Strings(entry.Get("test_files")), owned, gatesAllGoOnly(owned))
		if err != nil {
			result.reason = err.Error()
			return
		}
		result.selected, result.scopeReason = -1, scope.Reason
		// B393: the block's last gate already ran green on this exact tree
		// and covered what the merge gate would select, so it is not rerun.
		if last, ok := landLastGate(home, project, run, id, treePath); ok && landGateCovers(last, mergedTree, cwd, scope.Files) {
			result.gateReused, result.scopeReason = mergedTree, "gate_reused"
			return
		}
		fullArgs := []string{"run", "--cwd", cwd}
		options, _ := gatesParse(fullArgs)
		if landMergeSelectable(cwd) {
			options.scope = &scope
			result.selected = len(scope.Files)
			// B667: a Go project's merge gate tests the merge's changed
			// packages, like its block gate.
			if goBin, ok := gpkProjectGo(cwd); ok {
				options.goChanged = gpkChanged(cwd, "HEAD^1", "HEAD")
				// B723b: a go list error leaves goScope unset; the gate
				// plans it again and fails loud.
				if s, err := gpkScope(cwd, goBin, options.goChanged, false); err == nil && gpkScoped(s) {
					options.goScope = &s
					result.selected, result.scopeReason = len(s.Files), s.Reason
				} else if err == nil {
					options.goScope = &s
					result.selected, result.scopeReason = -1, s.Reason
				}
			}
		}
		suite := landCapture(func(s *landStep) int {
			code, safe := gatesNativeStep(fullArgs, options, s)
			if !safe {
				return landHandover
			}
			return code
		}, nil)
		result.reason = landMergeFailure(home, run, id, suite, result.selected)
		if result.reason != "" && !strings.HasPrefix(result.reason, landNoSuite) {
			result.reason += "\n" + landMergeHint
		}
	}()
	if result.reason != "" {
		return
	}
	currentMain, e1 := gitx.Run(main, "rev-parse", "--verify", "HEAD")
	currentBlock, e2 := gitx.Run(main, "rev-parse", "--verify", "refs/heads/"+branch)
	currentBranch, e3 := gitx.Run(main, "symbolic-ref", "-q", "HEAD")
	currentStatus, e4 := gitx.Run(main, "status", "--porcelain", "--untracked-files=all")
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || currentMain != mainHead || currentBlock != blockHead || strings.TrimSpace(currentBranch) != "refs/heads/"+base || currentStatus != "" {
		result.reason = "merge parents or main checkout changed during the merge gate; check the checkout and rerun the merge gate"
	}
	return
}

func landGitError(err error, fallback string) string {
	if e, ok := err.(*gitx.CommandError); ok && e.Stderr != "" {
		return e.Stderr
	}
	return fallback
}

// landGreenGate is a block's last gate result on a clean Git tree (B393).
type landGreenGate struct {
	tree  string
	full  bool     // the test gate ran the full suite
	files []string // test files a scoped test gate ran
	tests bool     // the test gate ran (not skipped)
	gates map[string]bool
}

// landGateRow reads a gate.done row as a green gate, or false when the row is
// red, cancelled, flaky or has no recorded tree.
func landGateRow(row map[string]any) (landGreenGate, bool) {
	g := landGreenGate{gates: map[string]bool{}}
	tree, _ := row["tree"].(string)
	if row["event"] != "gate.done" || row["all_ok"] != true || row["cancelled"] == true || row["flaky"] != nil || row["tests_only"] != nil || tree == "" {
		return g, false
	}
	g.tree = tree
	results, _ := row["results"].([]any)
	for _, value := range results {
		r, ok := value.(map[string]any)
		if !ok || r["ok"] != true || r["flaky"] != nil || r["tests_only"] != nil || r["timed_out"] == true || r["cancelled"] == true {
			return g, false
		}
		name, _ := r["gate"].(string)
		if name == "test" {
			g.tests = r["skipped"] != true
		} else if r["skipped"] == true {
			continue
		}
		g.gates[name] = true
	}
	g.full = g.tests && row["scope"] == "full"
	for _, f := range gates.Strings(row["test_files"]) {
		g.files = append(g.files, f)
	}
	return g, true
}

// landLastGate is the block's last gate.done or gate.cancelled row in its
// worktree for this run, when that row is green on a clean tree.
func landLastGate(home, project, run, id, worktree string) (landGreenGate, bool) {
	if project == "" {
		return landGreenGate{}, false
	}
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
	if err != nil {
		return landGreenGate{}, false
	}
	var last map[string]any
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok || (row["event"] != "gate.done" && row["event"] != "gate.cancelled") || row["run"] != run || row["block"] != id || row["worktree"] != worktree {
			continue
		}
		last = row
	}
	if last == nil {
		return landGreenGate{}, false
	}
	return landGateRow(last)
}

// landGateCovers reports that a green block gate already checked what the
// merge gate would run on tree (B393): the same tree, every configured gate
// green, and either the full suite or every selected test file.
func landGateCovers(g landGreenGate, tree, cwd string, files []string) bool {
	if g.tree == "" || g.tree != tree {
		return false
	}
	loaded, err := config.Load(cwd)
	if err != nil {
		return false
	}
	configured := blockMap(loaded["gates"])
	p, safe := gates.Resolve(cwd, configured)
	if !safe || !gates.ResolveCustom(&p, configured) || p.Commands["test"] == nil {
		return false
	}
	for name, command := range p.Commands {
		if command != nil && name != "test" && !g.gates[name] {
			return false
		}
	}
	if g.full {
		return true
	}
	if !gatesSelectable(p) {
		return false
	}
	ran := map[string]bool{}
	for _, f := range g.files {
		ran[f] = true
	}
	required := gatesRunnerFiles(p.Commands["test"].Argv, files)
	if len(required) > 0 && !g.tests {
		return false
	}
	for _, f := range required {
		if !ran[f] {
			return false
		}
	}
	return true
}

// landRetryStateSafe is land's state guard. An open block's land ends the
// block (close), so it keeps blockGrantEndSafe. A closed-block retry ends no
// block and reads no approval: active autopilot approvals stay with the run
// and do not send it to Node, whose land refuses every closed block
// (B589, issue #36).
func landRetryStateSafe(record ledger.Object, retry bool) bool {
	if !retry {
		return blockGrantEndSafe(record)
	}
	without := record.Clone()
	without.Delete("autopilot_approvals")
	return blockGrantEndSafe(without)
}

// landCITipMoved refuses a block branch whose tip is not the sha green CI
// proved (B979): it moved while the land waited for CI, or after.
func landCITipMoved(main, id, branch, proved string) string {
	head, err := gitx.Run(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		return "cannot resolve the tip of block branch " + branch
	}
	if head = strings.TrimSpace(head); head != proved {
		return fmt.Sprintf("block %s tip moved from %s to %s while the land waited for CI (B803); land again", id, landCIShort(proved), landCIShort(head))
	}
	return ""
}
