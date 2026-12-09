package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/humancheck"
	"github.com/ricardov03/code-forge/native/landmerge"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/rebase"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/state"
)

type landBatchBlock struct {
	id, branch, head, base string
	original, entryBase    string // head and entry base_sha before the batch
	tree                   *proof.Tree
	entry                  ledger.Object
	saved                  ledger.Object // the entry as last read or committed (B426)
	gatesMs                int64
	rebased                bool
	ciPending              bool   // the round stopped for CI on this rebased tip
	node                   bool   // owns or changes a Node product file
	ci                     string // B910: the tip sha green CI proved (land.require_ci)
	merged                 string // the precheck's merge commit, reusable by lane combine
}

// Batch landing consumes closed blocks. Keep the open/join/close single-block
// path separate so its output and hand-over boundary remain unchanged.
func landBatchRounds(flags map[string]any, home, run string, ids []string, round int, earlier []string) int {
	json := flags["json"] == true
	emit := func(row ledger.Object) {
		data, _ := ledger.Stringify(row, false)
		fmt.Fprintln(safeStdout, string(data))
	}
	stoppedID, step := ids[0], "preflight"
	requestedIDs := append([]string{}, ids...)
	var landedCfg map[string]any
	landedMain := ""
	landedNow := []string{} // B960: the blocks this call merged
	var red *landRedTip     // B963: the red combined tip, for one fix block
	stop := func(reason string) int {
		fmt.Fprintf(safeStderr, "block %s land stopped at %s: %s\n", stoppedID, step, strings.TrimSpace(reason))
		if json {
			emit(ledger.Object{{Key: "block", Value: stoppedID}, {Key: "event", Value: "refused"}, {Key: "step", Value: step}, {Key: "reason", Value: strings.TrimSpace(reason)}})
		}
		return 1
	}
	code := 0
	// B803: with land.require_ci, each block's CI is read (and waited for)
	// here, before any lock is taken.
	proved, ciStopped, err := landBatchCIPre(flags, home, run, ids, json)
	if err != nil {
		stoppedID, step = ciStopped, "ci"
		if _, fast := err.(landFastError); fast {
			step = "fast-checks"
		}
		return stop(err.Error())
	}
	var retry []string
	// Closed-block checks cannot use proof.WithSlot (it requires open blocks).
	// B426: the batch holds only its own blocks' locks through the rebases,
	// gates and merge gate, working on a snapshot of the run record. Each
	// record change (a new base, landed, a restore) is one short commit of
	// these blocks alone, refused with block-changed if another verb changed
	// one of them meanwhile. Verbs on other blocks of the run never wait.
	err = state.WithBlockLocks(home, run, ids, func() (failed error) {
		record, err := state.ReadRun(home, run)
		if err != nil {
			return err
		}
		if record.Get("status") != "active" {
			return fmt.Errorf("run %s has ended", run)
		}
		if !blockGrantEndSafe(record) || !blockStorageSafe(home, run, record) {
			return fmt.Errorf("batch run state or storage is unsupported")
		}
		if flags["no-merge-gate"] == true {
			return fmt.Errorf("a batch always runs the merge gate; --no-merge-gate is refused")
		}
		if holder := blockString(blockObject(record.Get("proof_lock")).Get("block")); holder != "" {
			return fmt.Errorf("proof.busy: %s", holder)
		}
		maxMs := int64(1800000)
		if raw, ok := flags["max"].(string); ok {
			n, valid := landMax(raw)
			if !valid || n <= 0 {
				return fmt.Errorf("--max must be a positive duration like 90s, 30m or 1500ms")
			}
			maxMs = n
		}
		workspace := blockString(record.Get("workspace"))
		main, err := gitx.RepoTop(workspace)
		if err != nil {
			return err
		}
		prefix, err := filepath.Rel(main, proof.Real(workspace))
		if err != nil || filepath.IsAbs(prefix) || strings.HasPrefix(prefix, "..") {
			return fmt.Errorf("merge-gate workspace prefix is outside the repository")
		}
		mainHead, err := gitx.Run(main, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return err
		}
		baseBranch := ""
		blocks := blockObject(record.Get("blocks"))
		batch := []*landBatchBlock{}
		seen := map[string]bool{}
		// Validate every block before rebasing any of them or running gates.
		for _, id := range ids {
			stoppedID = id
			if seen[id] {
				return fmt.Errorf("duplicate block %s", id)
			}
			seen[id] = true
			entry := blockObject(blocks.Get(id))
			if entry.Get("status") != "closed" && entry.Get("status") != humancheck.DeferredStatus {
				return fmt.Errorf("block %s must be closed before batch landing", id)
			}
			if entry.Get("landed") != nil {
				return fmt.Errorf("block %s has already landed", id)
			}
			tree, err := proof.BlockTree(workspace, entry)
			if err != nil {
				return err
			}
			if tree == nil {
				return fmt.Errorf("block %s has no recorded worktree and branch", id)
			}
			base := blockString(entry.Get("base_branch"))
			if base == "" || baseBranch != "" && baseBranch != base {
				return fmt.Errorf("batch blocks must have the same recorded base branch")
			}
			baseBranch = base
			if err := landBatchCheckout(main, mainHead, baseBranch); err != nil {
				return err
			}
			if gatesCleanTree(tree.Path) == "" {
				return fmt.Errorf("block %s worktree is dirty or unreadable", id)
			}
			files, err := landClaimFiles(home, run, id, tree.Path, main, record, entry)
			if err != nil {
				return err
			}
			if len(files) > 0 {
				return fmt.Errorf("block %s has unclaimed changes: %s", id, strings.Join(files, ", "))
			}
			args := []string{"run", "--run", run, "--block", id, "--changed", "--cwd", tree.Workspace}
			options, _ := gatesParse(args)
			if !landBatchGateScope(args, options) {
				return fmt.Errorf("block %s changed gates are unsupported by native batch landing", id)
			}
			wt := blockObject(entry.Get("worktree"))
			head, err := gitx.Run(tree.Path, "rev-parse", "HEAD")
			if err != nil {
				return err
			}
			// B964: the land fast checks, before any CI push, rebase or gate.
			// B964: fast checks before CI, rebase and gate (the single-block path
			// runs them in landExecuteWithReason, block_land_execute.go).
			if problems := landFastChecks(tree.Path, base, strings.TrimSpace(head)); len(problems) > 0 {
				step = "fast-checks"
				return fmt.Errorf("block %s fails the land fast checks:\n  %s", id, strings.Join(problems, "\n  "))
			}
			// B765: land.require_ci checks each block's own tip before any
			// rebase, gate or write.
			cfg, _ := blockSnapshot(record)
			// B986: a block that adds a file over land.max_file_mb is not merged.
			if refusal := landBigFileRefusal(main, landBigFileLimit(cfg), strings.TrimSpace(head), base); refusal != "" {
				step = "size"
				return fmt.Errorf("%s", refusal)
			}
			ciOut := io.Writer(safeStdout)
			if json {
				ciOut = safeStderr
			}
			var notes []string
			refusal, ciNext := "", ""
			if sha, ok := proved[id]; ok {
				// B803: CI proved this tip before the lock; it must not have moved.
				if sha != strings.TrimSpace(head) {
					refusal = fmt.Sprintf("block %s tip moved from %s to %s while the land waited for CI (B803); land again", id, landCIShort(sha), landCIShort(head))
				}
			} else {
				notes, refusal, ciNext = landCIGate(cfg, main, id, strings.TrimSpace(head), base, landCIResume(requestedIDs, run, flags), ciOut)
			}
			if refusal != "" {
				step = "ci"
				if ciNext != "" {
					refusal += "\nnext: " + ciNext
				}
				return fmt.Errorf("%s", refusal)
			}
			landedCfg, landedMain = cfg, main
			ciSha := ""
			if provider, _ := landCIRequired(cfg); provider != "" {
				ciSha = strings.TrimSpace(head)
			}
			for _, line := range notes {
				if json {
					fmt.Fprintln(safeStderr, line)
				} else {
					fmt.Fprintln(safeStdout, line)
				}
			}
			node, err := landBatchNodeProduct(tree.Path, blockString(wt.Get("base_sha")), entry)
			if err != nil {
				return err
			}
			batch = append(batch, &landBatchBlock{id: id, branch: blockString(wt.Get("branch")), head: head, original: strings.TrimSpace(head), entryBase: blockString(entry.Get("base_sha")), base: blockString(wt.Get("base_sha")), tree: tree, entry: entry, saved: state.CloneObject(entry), node: node, ci: ciSha})
		}
		// B797: main moved only by lands, releases and plain commits since the
		// last land, checked before any rebase or gate.
		if bad, reviewed, err := refguard.Unsafe(main, baseBranch); err == nil && len(bad) > 0 {
			stoppedID, step = strings.Join(ids, " "), "main-reflog"
			return fmt.Errorf("%s", refguard.Refusal(baseBranch, main, reviewed, bad))
		}
		// B397: before any rebase or gate, merge every block (in order) into
		// the running result with git merge-tree. A block that conflicts is
		// parked; the others go on. Nothing in Git moves here.
		var parked []string
		snapshot, _ := blockSnapshot(record)
		auto := landmerge.FromConfig(snapshot)
		batch, parked, err = landBatchPrecheck(main, strings.TrimSpace(mainHead), batch, auto, func(block *landBatchBlock, files []string, kinds []landmerge.File) {
			// B795: the conflict is recorded with each file's kind; a parked
			// block is resolved by hand in its own worktree.
			next := closeCommand([]string{"git", "-C", block.tree.Path, "rebase", baseBranch})
			if err := landConflictRow(home, run, block.id, kinds, next); err != nil {
				fmt.Fprintln(safeStderr, "block land:", err)
			}
			if json {
				emit(ledger.Object{{Key: "block", Value: block.id}, {Key: "event", Value: "parked"}, {Key: "reason", Value: "block_rebase_conflict"}, {Key: "files", Value: files}, {Key: "conflicts", Value: landConflictList(kinds)}, {Key: "next", Value: next}})
			} else {
				fmt.Fprintf(safeStdout, "block %s parked: block_rebase_conflict (%s)\nnext: %s\n", block.id, strings.Join(files, ", "), next)
			}
		})
		if err != nil {
			stoppedID, step = strings.Join(ids, " "), "precheck"
			return err
		}
		requested := ids
		ids = make([]string, 0, len(batch))
		for _, block := range batch {
			ids = append(ids, block.id)
		}
		// Block i is rebased onto trial prefix i. Only prefixes that reach main
		// may remain as a base: every later block returns to its original head
		// and base, so a not-landed branch never carries another block's commits.
		keep := 0
		all := batch
		defer func() {
			if err := landBatchRestore(home, run, all, keep); err != nil {
				fmt.Fprintln(safeStderr, "cannot restore not-landed block:", err)
				if failed == nil {
					failed = err
				}
			}
		}()
		temporary, err := os.MkdirTemp(filepath.Dir(batch[0].tree.Path), ".merge-gate-")
		if err != nil {
			return err
		}
		added := false
		defer func() {
			if added {
				if _, err := gitx.Run(main, "worktree", "remove", "--force", temporary); err != nil {
					fmt.Fprintln(safeStderr, "cannot remove merge-gate worktree:", err)
					code = 1
					return
				}
			}
			_ = os.RemoveAll(temporary)
		}()
		if _, err := gitx.Run(main, "worktree", "add", "--detach", temporary, strings.TrimSpace(mainHead)); err != nil {
			return err
		}
		added = true
		ctx, cancel := landBatchDeadline(maxMs)
		defer cancel()
		// B662: a deadline that expires during a block's rebase, gates or
		// trial merge cuts that step short, so it says nothing about the
		// block: the whole batch is refused with no culprit, as in the merge
		// gate.
		blockTimedOut := func(err error) error {
			if ctx.Err() == nil {
				return err
			}
			stoppedID = strings.Join(ids, " ")
			return fmt.Errorf("batch timed out after %dms during the %s step; no block landed", maxMs, step)
		}
		prefixes := []string{strings.TrimSpace(mainHead)}
		ciStop := -1
		for i, block := range batch {
			stoppedID, step = block.id, "rebase"
			tip := prefixes[len(prefixes)-1]
			if ctx.Err() != nil {
				return blockTimedOut(ctx.Err())
			}
			if _, err := gitx.Run(block.tree.Path, "merge-base", "--is-ancestor", block.base, "HEAD"); err != nil {
				return fmt.Errorf("block %s recorded base is not an ancestor", block.id)
			}
			// B938: commits tip already has by patch are dropped.
			if _, err := rebase.Onto(block.tree.Path, gitx.ChildEnv(), tip, block.base); err != nil {
				// B431/B795: append-only files (CHANGELOG.md, configured
				// tables, generated files) are merged, earlier block's lines
				// first, and the rebase goes on; anything else stops.
				if cont := rebase.ContinueWith(block.tree.Path, gitx.ChildEnv(), auto); cont != nil {
					_, _ = gitx.Run(block.tree.Path, "rebase", "--abort")
					if conflict, ok := cont.(*rebase.ConflictError); ok && len(conflict.Files) > 0 {
						return fmt.Errorf("block %s rebase failed: %s", block.id, cont.Error())
					}
					return fmt.Errorf("block %s rebase failed: %s", block.id, landGitError(err, err.Error()))
				}
			}
			// B890/B813: the rebased CHANGELOG.md keeps one ### heading per
			// kind (repeats folded, then the shape checked).
			if err := rebase.ChangelogFix(block.tree.Path, tip); err != nil {
				_, _ = gitx.Run(block.tree.Path, "reset", "--hard", strings.TrimSpace(block.head))
				return fmt.Errorf("block %s rebase failed: %s", block.id, err.Error())
			}
			block.rebased = true
			block.head, err = gitx.Run(block.tree.Path, "rev-parse", "HEAD")
			if err != nil {
				return err
			}
			block.entry.Set("base_sha", tip)
			wt := blockObject(block.entry.Get("worktree"))
			wt.Set("base_sha", tip)
			block.entry.Set("worktree", wt)
			if err := landBatchCommit(home, run, []*landBatchBlock{block}, ledger.Object{{Key: "event", Value: "block.rebase"}, {Key: "block", Value: block.id}, {Key: "old_base", Value: block.base}, {Key: "new_base", Value: tip}, {Key: "worktree", Value: true}}); err != nil {
				return err
			}
			if landBatchCITip(json, batch, i) {
				block.ciPending = true
				ciStop = i
				break
			}
			step = "gates"
			args := []string{"run", "--run", run, "--block", block.id, "--changed", "--cwd", block.tree.Workspace}
			options, _ := gatesParse(args)
			if !landBatchGateScope(args, options) {
				return fmt.Errorf("block %s changed gates are unsupported after rebasing", block.id)
			}
			started := time.Now()
			// B404: every block runs its own selected tests; none waits for a
			// full suite.
			err = landBatchChanged(ctx, home, workspace, run, block)
			block.gatesMs = time.Since(started).Milliseconds()
			if err != nil {
				return blockTimedOut(err)
			}
			step = "merge"
			if _, err := gitx.Run(temporary, "merge", "--no-ff", "--no-edit", "--", strings.TrimSpace(block.head)); err != nil {
				return blockTimedOut(fmt.Errorf("block %s trial merge failed: %s", block.id, landGitError(err, err.Error())))
			}
			head, err := gitx.Run(temporary, "rev-parse", "HEAD")
			if err != nil {
				return err
			}
			prefixes = append(prefixes, strings.TrimSpace(head))
		}
		if ciStop >= 0 {
			// B803: the blocks before ciStop land now; the rest wait for CI
			// on their new tips with no lock held, then land in the next round.
			retry, batch = ids[ciStop:], batch[:ciStop]
			if ciStop == 0 {
				return nil
			}
		}
		step = "merge-gate"
		// B589 (issue #36): the batch merge gate gets gates.merge_gate_links,
		// gates.merge_gate_setup and --copy-links like a single land. They are
		// prepared once, on the whole batch's tree; links are git-ignored, so
		// every prefix checkout below keeps them.
		if _, err := gitx.Run(temporary, "checkout", "--detach", "--force", prefixes[len(batch)]); err != nil {
			return err
		}
		gateWorkspace := filepath.Join(temporary, prefix)
		loaded, err := config.Load(gateWorkspace)
		if err != nil {
			return err
		}
		settings, err := config.MergeGateSettings(loaded)
		if err != nil {
			return err
		}
		if err := landPrepareMergeGate(main, temporary, gateWorkspace, settings, flags["copy-links"] == true); err != nil {
			return err
		}
		suiteMs := int64(0)
		tested := map[int]string{}
		// B398/B407: a batch with no Node product file is go_only; its merge
		// gate still runs test/compat/go.test.mjs (go build, vet and test).
		mergeReason := "go_only"
		for _, block := range batch {
			if block.node {
				mergeReason = "node_product"
			}
		}
		var tipSuite landResult // B963: the combined tip's suite output
		testPrefix := func(n int) string {
			if reason, ok := tested[n]; ok {
				return reason
			}
			if _, err := gitx.Run(temporary, "checkout", "--detach", "--force", prefixes[n]); err != nil {
				return err.Error()
			}
			started := time.Now()
			defer func() { suiteMs += time.Since(started).Milliseconds() }()
			cwd := filepath.Join(temporary, prefix)
			tree := gatesCleanTree(temporary)
			reason := ""
			if proved := landBatchCITree(main, tree, batch[:n]); proved != "" {
				// B980: green CI already ran the full suite on this exact tree.
				landBatchCITreeNote(json, tree, proved)
			} else if !gatesReusableFull(cwd) {
				tests, owned := []string{}, []string{}
				for _, block := range batch[:n] {
					tests = append(tests, gates.Strings(block.entry.Get("test_files"))...)
					owned = append(owned, gates.Strings(block.entry.Get("owned_files"))...)
				}
				scope, err := landMergeScope(cwd, prefixes[0], prefixes[n], tests, owned, mergeReason == "go_only")
				if err != nil {
					return err.Error()
				}
				args := []string{"run", "--cwd", cwd}
				options, _ := gatesParse(args)
				selected := -1
				// B667: a Go project's batch runs ONE full go test ./... here,
				// after each block ran only its changed packages; no block
				// lands or pushes before it is green.
				goFull := gpkProject(cwd)
				if landMergeSelectable(cwd) && !goFull {
					options.scope = &scope
					selected = len(scope.Files)
				}
				if n == len(batch) && goFull {
					if json {
						emit(ledger.Object{{Key: "event", Value: "merge_gate"}, {Key: "reason", Value: "full_suite"}, {Key: "batch", Value: mergeReason}, {Key: "full", Value: true}})
					} else {
						fmt.Fprintf(os.Stdout, "merge gate: full go test suite once for the batch (B667)\n")
					}
				}
				if n == len(batch) && selected >= 0 {
					if json {
						emit(ledger.Object{{Key: "event", Value: "merge_gate"}, {Key: "reason", Value: scope.Reason}, {Key: "batch", Value: mergeReason}, {Key: "test_count", Value: len(scope.Files)}, {Key: "skipped", Value: len(scope.Files) == 0}})
					} else if len(scope.Files) == 0 {
						fmt.Fprintf(safeStdout, "merge gate: no test selected (%s); test gate skipped\n", mergeReason)
					} else {
						fmt.Fprintf(safeStdout, "merge gate: %d selected test files (%s, %s)\n", len(scope.Files), scope.Reason, mergeReason)
					}
				}
				suite := landCapture(func(s *landStep) int {
					code, safe := gatesNativeStep(args, options, s)
					if !safe {
						return landHandover
					}
					return code
				}, ctx)
				reason = landMergeFailure(home, run, batch[n-1].id, suite, selected)
				if n == len(batch) {
					tipSuite = suite
				}
			}
			if ctx.Err() != nil {
				reason = ctx.Err().Error()
			}
			if tree == "" || gatesCleanTree(temporary) != tree {
				reason = "merge-gate tree changed during the merge gate"
			}
			tested[n] = reason
			return reason
		}
		// A suite cut short by the deadline says nothing about any block, so a
		// timeout refuses the whole batch instead of naming a culprit.
		timedOut := func() error {
			if ctx.Err() == nil {
				return nil
			}
			stoppedID = strings.Join(ids, " ")
			return fmt.Errorf("batch timed out after %dms during the merge gate; no block landed", maxMs)
		}
		green, culprit, failure := len(batch), -1, ""
		if reason := testPrefix(len(batch)); reason != "" {
			low, high := 0, len(batch)
			failure = reason
			for high-low > 1 {
				if err := timedOut(); err != nil {
					return err
				}
				mid := (low + high) / 2
				if reason := testPrefix(mid); reason != "" {
					high, failure = mid, reason
				} else {
					low = mid
				}
			}
			green, culprit = low, high-1
			red = landRedTipOf(main, ids, prefixes, tipSuite, tested[len(batch)], ids[culprit])
		}
		if err := timedOut(); err != nil {
			return err
		}
		// Only a prefix with an actual green result may advance main. The
		// original checkout and all rebased branches must still match our trial.
		if err := landBatchCheckout(main, mainHead, baseBranch); err != nil {
			return err
		}
		for _, block := range batch {
			head, err := gitx.Run(main, "rev-parse", "--verify", "refs/heads/"+block.branch)
			if err != nil || head != block.head || gatesCleanTree(block.tree.Path) == "" {
				return fmt.Errorf("block %s changed during the merge gate", block.id)
			}
		}
		if green > 0 {
			if reason, checked := tested[green]; !checked || reason != "" {
				return fmt.Errorf("refusing a prefix whose tree failed")
			}
			landed := []string{}
			for _, block := range batch[:green] {
				landed = append(landed, block.id)
			}
			if err := landBatchCIProof(batch[:green]); err != nil {
				return err
			}
			if len(landLocalCommands(landedCfg)) > 0 {
				step = "local-checks"
				if _, err := gitx.Run(temporary, "checkout", "--detach", "--force", prefixes[green]); err != nil {
					return err
				}
				if err := landLocalChecks(ctx, landedCfg, main, temporary, prefixes[green], safeStdout, json, emit); err != nil {
					return err
				}
				if !landLocalUnchanged(temporary, prefixes[green]) {
					return fmt.Errorf("checked tree changed during local checks")
				}
				if err := landBatchCheckout(main, mainHead, baseBranch); err != nil {
					return err
				}
				for _, block := range batch {
					head, err := gitx.Run(main, "rev-parse", "--verify", "refs/heads/"+block.branch)
					if err != nil || head != block.head || gatesCleanTree(block.tree.Path) == "" {
						return fmt.Errorf("block %s changed during local checks", block.id)
					}
				}
			}
			refguard.Authorize(main)
			if _, err := gitx.WithEnv(main, refguard.LandEnv(landed...), "merge", "--ff-only", "--", prefixes[green]); err != nil {
				return err
			}
			// Single-block land keeps a landed block "closed" (dependents test
			// for that status); the landed marker stops a second landing.
			// B426: the merge gate and the merge ran without the run lock;
			// only this "mark landed" commit takes it.
			for i, block := range batch[:green] {
				block.entry.Set("landed", landBatchLandedMarker(block, prefixes[i+1], prefixes[green]))
			}
			if err := landBatchCommit(home, run, batch[:green]); err != nil {
				return err
			}
			landedNow = append(landedNow, landed...)
		}
		keep = green
		for i, block := range batch {
			row := ledger.Object{{Key: "event", Value: "land.timing"}, {Key: "block", Value: block.id}, {Key: "join_ms", Value: 0}, {Key: "gates_ms", Value: block.gatesMs}, {Key: "merge_gate_ms", Value: 0}, {Key: "parallel", Value: false}}
			if _, err := state.WriteSigned(home, run, row); err != nil {
				return err
			}
			if i < green {
				if json {
					emit(ledger.Object{{Key: "block", Value: block.id}, {Key: "event", Value: "landed"}})
				} else {
					fmt.Fprintf(safeStdout, "block %s landed\n", block.id)
				}
			}
		}
		tree, err := gitx.Run(main, "rev-parse", prefixes[len(batch)]+"^{tree}")
		if err != nil {
			return err
		}
		if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "land.batch"}, {Key: "blocks", Value: requested}, {Key: "tree", Value: strings.TrimSpace(tree)}, {Key: "suite_ms", Value: suiteMs}, {Key: "merge_gate_reason", Value: mergeReason}, {Key: "landed", Value: ids[:green]}, {Key: "parked", Value: append([]string{}, parked...)}}); err != nil {
			return err
		}
		if culprit >= 0 {
			retry = nil
			stoppedID = ids[culprit]
			code = stop(failure)
			for _, id := range ids[culprit+1:] {
				if json {
					emit(ledger.Object{{Key: "block", Value: id}, {Key: "event", Value: "not landed"}, {Key: "after", Value: stoppedID}})
				} else {
					fmt.Fprintf(safeStdout, "block %s not landed (after %s)\n", id, stoppedID)
				}
			}
		}
		return nil
	})
	if err != nil {
		code = stop(err.Error())
		if len(earlier) == 0 {
			return code
		}
		// B803: an earlier CI round landed blocks; they are still pushed.
		ids, retry = nil, nil
	} else {
		// B963: a red combined tip becomes ONE found fix block (outside the locks).
		if red != nil {
			landRedRecord(home, run, red, json, emit, safeStderr)
		}
	}
	// B960: land.after in main and one block.landed row per merged block, before the push.
	if err == nil && len(landedNow) > 0 {
		if err := landAfterRun(home, run, landedCfg, landedMain, landedNow, safeStderr); err != nil {
			stoppedID, step = landedNow[0], "after"
			return stop(err.Error())
		}
	}
	// B796: close the open CI pull requests of each landed block.
	if landedMain != "" {
		if record, err := state.ReadRun(home, run); err == nil {
			blocks := blockObject(record.Get("blocks"))
			for _, id := range requestedIDs {
				if entry := blockObject(blocks.Get(id)); entry != nil && entry.Get("landed") != nil {
					landCICloseLanded(landedCfg, landedMain, id, blockString(entry.Get("base_branch")), safeStderr)
				}
			}
		}
	}
	landedIDs := append(append([]string{}, earlier...), ids...)
	if len(retry) > 0 && code == 0 {
		return landBatchNextRound(flags, home, run, retry, round, landedIDs)
	}
	// B959b: land.regenerate runs once on the combined tip, before the push.
	if first, err := landBatchRegenerate(home, run, landedIDs, json); err != nil {
		if first != "" {
			stoppedID = first
		}
		step = "regenerate"
		return stop(err.Error())
	}
	// B430: push once after the block locks and the run lock are released
	// (B803: once after the last CI round).
	if pushed, err := landBatchPush(flags, home, run, landedIDs); err != nil {
		stoppedID, step = pushed, "push"
		return stop(err.Error())
	}
	return code
}

// landBatchDeadline makes the batch's --max context. B662: tests replace it
// to end the batch at a chosen step instead of racing a wall clock.
var landBatchDeadline = func(maxMs int64) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), time.Duration(maxMs)*time.Millisecond)
}

// landBatchCommit publishes the entries of these batch blocks, and the signed
// rows, in one short run-lock commit (B426). It refuses with block-changed when
// another verb changed one of them since the batch last read or committed it.
func landBatchCommit(home, run string, list []*landBatchBlock, rows ...ledger.Object) error {
	expected, updates := map[string]ledger.Object{}, map[string]ledger.Object{}
	for _, block := range list {
		expected[block.id] = block.saved
		updates[block.id] = state.CloneObject(block.entry)
	}
	if err := state.CommitBlocks(home, run, expected, updates, rows...); err != nil {
		return err
	}
	for _, block := range list {
		block.saved = updates[block.id]
	}
	return nil
}

// landBatchRestore returns unlanded blocks to their original head and base.
// The CI-stopped block at keep retains its rebase onto the landed prefix, so
// the next round can prove that tip. Other rebases, including the first
// unlanded block after a failed gate, are restored. User changes are left alone.
func landBatchRestore(home, run string, batch []*landBatchBlock, keep int) error {
	restored, rows := []*landBatchBlock{}, []ledger.Object{}
	var failed error
	for i, block := range batch {
		if i < keep || i == keep && block.ciPending || !block.rebased {
			continue
		}
		head, err := gitx.Run(block.tree.Path, "rev-parse", "HEAD")
		if err != nil || strings.TrimSpace(head) != strings.TrimSpace(block.head) || gatesCleanTree(block.tree.Path) == "" {
			if failed == nil {
				failed = fmt.Errorf("block %s changed during the batch; its rebased base is not on main", block.id)
			}
			continue
		}
		if _, err := gitx.Run(block.tree.Path, "reset", "--hard", "--quiet", block.original); err != nil {
			if failed == nil {
				failed = err
			}
			continue
		}
		tip := blockString(block.entry.Get("base_sha"))
		block.entry.Set("base_sha", block.entryBase)
		wt := blockObject(block.entry.Get("worktree"))
		wt.Set("base_sha", block.base)
		block.entry.Set("worktree", wt)
		block.head, block.rebased = block.original, false
		restored = append(restored, block)
		rows = append(rows, ledger.Object{{Key: "event", Value: "block.rebase"}, {Key: "block", Value: block.id}, {Key: "old_base", Value: tip}, {Key: "new_base", Value: block.base}, {Key: "worktree", Value: true}})
	}
	if len(restored) > 0 {
		if err := landBatchCommit(home, run, restored, rows...); err != nil && failed == nil {
			failed = err
		}
	}
	return failed
}

// landBatchPrecheck merges each block into the running result with
// `git merge-tree --write-tree`, using the block's recorded base as the merge
// base (what `rebase --onto <tip> <base>` replays). A conflicting block is
// parked (reported through park) and skipped; a clean one becomes part of the
// running result through an unreferenced commit object. It returns the blocks
// that may go on. When every block conflicts it returns an error naming each
// block and its files.
func landBatchPrecheck(main, head string, batch []*landBatchBlock, auto landmerge.Settings, park func(*landBatchBlock, []string, []landmerge.File)) ([]*landBatchBlock, []string, error) {
	running := head
	kept, parked, reasons := []*landBatchBlock{}, []string{}, []string{}
	for _, block := range batch {
		mergeBase, mergeHead, err := landCarriedPair(main, running, block, auto)
		if err != nil {
			return nil, nil, err
		}
		out, err := gitx.Run(main, "merge-tree", "--write-tree", "--name-only", "--no-messages", "--merge-base="+mergeBase, running, mergeHead)
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if err != nil {
			command, ok := err.(*gitx.CommandError)
			if !ok || command.Code != 1 || len(lines) < 2 {
				return nil, nil, fmt.Errorf("block %s merge-tree check failed: %s", block.id, landGitError(err, err.Error()))
			}
			files, seen := []string{}, map[string]bool{}
			for _, file := range lines[1:] {
				if file = strings.TrimSpace(file); file != "" && !seen[file] {
					seen[file] = true
					files = append(files, file)
				}
			}
			// B431/B795: a conflict only in append-only files is merged the
			// way the rebase merges it.
			appended, ok, appendErr := landBatchAppendTree(main, strings.TrimSpace(lines[0]), mergeBase, running, mergeHead, files, auto)
			if appendErr != nil {
				return nil, nil, appendErr
			}
			if !ok {
				kinds := make([]landmerge.File, len(files))
				for i, file := range files {
					kinds[i] = landmerge.File{Path: file, Kind: auto.Kind(file, false)}
				}
				park(block, files, kinds)
				parked = append(parked, block.id)
				reasons = append(reasons, fmt.Sprintf("block %s block_rebase_conflict (%s)", block.id, strings.Join(files, ", ")))
				continue
			}
			lines = []string{appended}
		}
		tree := strings.TrimSpace(lines[0])
		commit, err := gitx.Run(main, "commit-tree", tree, "-p", running, "-p", strings.TrimSpace(block.head), "-m", "code-forge batch precheck "+block.id)
		if err != nil {
			return nil, nil, err
		}
		running = strings.TrimSpace(commit)
		block.merged = running
		kept = append(kept, block)
	}
	if len(kept) == 0 {
		return nil, parked, fmt.Errorf("every block conflicts; no block landed: %s", strings.Join(reasons, "; "))
	}
	return kept, parked, nil
}

func landBatchCheckout(main, head, branch string) error {
	current, e1 := gitx.Run(main, "rev-parse", "--verify", "HEAD")
	ref, e2 := gitx.Run(main, "symbolic-ref", "-q", "HEAD")
	status, e3 := gitx.Run(main, "status", "--porcelain", "--untracked-files=all")
	if e1 != nil || e2 != nil || e3 != nil || current != head || strings.TrimSpace(ref) != "refs/heads/"+branch || status != "" {
		return fmt.Errorf("main checkout changed, is dirty, or is not on recorded base branch %s", branch)
	}
	return nil
}

// A closed batch cannot hand the whole command to Node: a block whose gates
// dialect the native runner does not support refuses the batch. B404: there is
// no full-suite fallback; the native scope planner covers every block.
func landBatchGateScope(args []string, options gatesOptions) bool {
	code, safe := gatesNativeStep(args, options, &landStep{preflight: true})
	return safe && code == 0
}

// landMergeScope is a merge-gate test scope (B404): the B404 selection over
// every file the trial merge changed since main (from..to, relative to cwd),
// with the tests and owned files of the merged blocks.
// landMergeFailure is the merge gate's failure text. An empty selection skips
// the test gate on purpose (B404), so a green run with no test is a pass, not
// a missing gates.test.
func landMergeFailure(home, run, id string, suite landResult, selected int) string {
	if selected < 0 {
		return landSuiteFailure(home, run, id, suite)
	}
	if selected == 0 && suite.code == 0 && suite.data.Get("allOk") == true {
		return ""
	}
	return landSuiteFailure(home, run, id, suite)
}

// landMergeSelectable reports a merge-trial test command (gatesSelectable). A
// command without {test_files} gets the selection appended (gatesWithTestFiles),
// so the merge gate never runs it unscoped. Without a test command the merge
// gate still refuses: it needs a test gate.
func landMergeSelectable(cwd string) bool {
	loaded, err := config.Load(cwd)
	if err != nil {
		return false
	}
	p, _ := gates.Resolve(cwd, blockMap(loaded["gates"]))
	return gatesSelectable(p)
}

func landMergeScope(cwd, from, to string, tests, owned []string, goOnly bool) (gates.Scope, error) {
	listed, err := gates.List(cwd)
	if err != nil {
		return gates.Scope{}, err
	}
	out, err := gitx.Run(cwd, "diff", "--relative", "--name-only", "-z", from, to, "--")
	if err != nil {
		return gates.Scope{}, err
	}
	s := gatesSelection{tests: tests, owned: owned}
	for _, f := range strings.Split(out, "\x00") {
		if f = strings.TrimSpace(f); f != "" {
			s.changed = append(s.changed, f)
		}
	}
	reason := "import_graph"
	if goOnly {
		reason = "go_only"
	}
	return gates.Scope{Kind: "changed", Report: "related", Reason: reason, Files: gatesSelectFiles(cwd, listed, s), Changed: []string{}, Dependents: []string{}}, nil
}

// landBatchNodeProduct reports whether a block owns or changes a file the
// Node suite tests: src/**, bin/**, scripts/**/*.mjs (not the native build
// script), package.json or package-lock.json.
func landBatchNodeProduct(tree, base string, entry ledger.Object) (bool, error) {
	files := gates.Strings(entry.Get("owned_files"))
	changed, err := gitx.Run(tree, "diff", "--name-only", "-z", base, "HEAD", "--")
	if err != nil {
		return false, err
	}
	files = append(files, strings.Split(changed, "\x00")...)
	for _, file := range files {
		file = strings.TrimPrefix(filepath.ToSlash(file), "./")
		switch {
		case file == "package.json" || file == "package-lock.json":
			return true, nil
		case strings.HasPrefix(file, "src/") || strings.HasPrefix(file, "bin/"):
			return true, nil
		case strings.HasPrefix(file, "scripts/") && strings.HasSuffix(file, ".mjs") && file != "scripts/build-native.mjs":
			return true, nil
		}
	}
	return false, nil
}

// Reuse the native changed-scope planner without the open-block proof slot.
// Its dialect is checked for every block before the batch begins mutating Git.
func landBatchChanged(ctx context.Context, home, workspace, run string, block *landBatchBlock) error {
	loaded, err := config.Load(workspace)
	if err != nil {
		return err
	}
	configured := blockMap(loaded["gates"])
	p, safe := gates.Resolve(block.tree.Workspace, configured)
	if !safe || !gates.ResolveCustom(&p, configured) {
		return fmt.Errorf("unsupported changed gates")
	}
	if kinds := blockMap(configured["kinds"]); kinds != nil {
		kind, _ := gatesKind(block.entry)
		if names, ok := kinds[kind].([]any); ok {
			p.Kind, p.Restricted, p.Names = kind, true, gates.Strings(names)
		}
	}
	if block.entry.Get("kind") == "light" {
		p.Light = gates.TestScope(block.entry, nil, int(^uint(0)>>1)).Files
	}
	if n, ok := gatesNumber(configured["rerun_failed"]); ok {
		p.Rerun = n != 0
	}
	p.OwnBase = blockString(block.entry.Get("base_sha")) // B1211: the block's own tests
	if n, ok := gatesNumber(configured["repeat_new_tests"]); ok {
		p.Repeat = &gates.Repeat{N: int(n), Base: blockString(block.entry.Get("base_sha")), Block: block.entry}
	}
	threshold := 10
	if n, ok := gatesNumber(configured["full_suite_threshold_files"]); ok {
		threshold = int(n)
	}
	listed, err := gates.List(block.tree.Workspace)
	if err != nil {
		return err
	}
	base := blockString(block.entry.Get("base_sha"))
	delta, err := gates.BaseDelta(block.tree.Workspace, base, block.entry)
	if err != nil {
		return err
	}
	var scope gates.Scope
	goPackages := gatesSelectable(p) && gpkMode(block.tree.Workspace, p, configured)
	if goPackages {
		// B667: a Go project tests only the block's changed packages; the
		// batch runs one full go test ./... at the end (merge gate).
		// B723b: the importer packages of the changed ones run too; a go
		// list error fails the block gate.
		if scope, err = gpkScope(block.tree.Workspace, gpkGo(p), delta, base != ""); err != nil {
			return err
		}
		if gpkScoped(scope) {
			p = gpkPlan(p, scope)
		}
	} else if gatesSelectable(p) {
		// B404: the same selection as gates run --changed; an empty one skips
		// the test gate instead of running the full suite.
		scope = gatesChangedSelect(block.tree.Workspace, block.entry, listed, delta, gatesGoOnly(block.entry, p))
		scope.Files = gatesRunnerFiles(p.Commands["test"].Argv, scope.Files)
		if len(scope.Files) == 0 {
			commands := map[string]*gates.Command{}
			for name, command := range p.Commands {
				if name != "test" {
					commands[name] = command
				}
			}
			p.Commands = commands
		}
	} else {
		current := gates.Baseline(block.tree.Workspace, block.entry, listed)
		old := gates.BaseHashes(block.tree.Workspace, base, delta)
		scope = gates.ChangedEmptyGraph(old, current, gates.TestScopeCount(block.entry, len(delta), threshold), listed, threshold)
		scope.Report = "full"
		if len(scope.Files) > 0 {
			scope.Report = "related"
		}
	}
	if block.ci != "" {
		p.Commands = landBatchNoTest(p.Commands)
	}
	timeout := 300000.0
	if n, ok := gatesNumber(configured["timeout_s"]); ok {
		timeout = n * 1000
	}
	stamp := gatesFullStamp(gates.TreeStamp(block.tree.Workspace), p, configured, block.entry)
	runPlan := p
	if gatesSelectedReason(scope.Reason) {
		runPlan = gatesWithTestFiles(p)
	}
	ramEnv, ramDone := gatesRamTmpEnv(configured, run, block.id, os.Stderr)
	runPlan.BaseEnv = ramEnv
	results, all, err := gates.Run(ctx, runPlan, block.tree.Workspace, run, timeout, scope)
	ramDone()
	if err != nil {
		return err
	}
	summaries := []any{}
	for _, value := range results {
		result := blockObject(value)
		summary := ledger.Object{}
		for _, name := range []string{"gate", "ok", "skipped", "duration_ms", "flaky"} {
			if value := result.Get(name); value != nil {
				summary.Set(name, value)
			}
		}
		if all && p.Repeat == nil && stamp != "" && result.Get("gate") == "test" && result.Get("scope") == "full" && result.Get("skipped") != true && result.Get("flaky") == nil && stamp == gatesFullStamp(gates.TreeStamp(block.tree.Workspace), p, configured, block.entry) {
			summary.Set("full_stamp", stamp)
		}
		summaries = append(summaries, summary)
	}
	row := ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "block", Value: block.id}, {Key: "worktree", Value: block.tree.Path}, {Key: "all_ok", Value: all && ctx.Err() == nil}, {Key: "results", Value: summaries}, {Key: "test_base", Value: base}}
	gatesAdd(&row, scope.Fields(true))
	if goPackages && gpkScoped(scope) {
		gpkFields(&row, scope)
	} else if gatesSelectedReason(scope.Reason) {
		row.Set("test_files", scope.Files)
	}
	if _, err := state.WriteSigned(home, run, row); err != nil {
		return err
	}
	// B798: a Go test that passed only on its reruns is reported and listed.
	owner := ledger.Object{{Key: "run", Value: run}, {Key: "block", Value: block.id}, {Key: "worktree", Value: block.tree.Path}}
	if err := gatesFlakyGo(home, owner, results, func(r ledger.Object) error { _, e := state.WriteSigned(home, run, r); return e }); err != nil {
		return err
	}
	if !all || ctx.Err() != nil {
		return fmt.Errorf("changed gates failed: %s", landSuiteFailure(home, run, block.id, landResult{code: 1, data: ledger.Object{{Key: "results", Value: results}}}))
	}
	return nil
}

// landBatchAppendTree takes the tree merge-tree wrote for a conflicted merge
// and, when every conflicted file is a CHANGELOG.md that both sides only
// added lines to, writes the append merge (running side first) into it. ok is
// false for any other conflict.
func landBatchAppendTree(main, tree, base, ours, theirs string, files []string, auto landmerge.Settings) (string, bool, error) {
	if len(files) == 0 {
		return "", false, nil
	}
	merged := map[string]string{}
	for _, file := range files {
		kind := auto.Kind(file, false)
		if kind == landmerge.KindCode {
			return "", false, nil
		}
		var text [3]string
		for i, rev := range []string{base, ours, theirs} {
			out, err := gitx.Run(main, "cat-file", "blob", rev+":"+file)
			if err != nil && i == 0 {
				// B938: a file both sides added merges from an empty base,
				// as Resolve does in the rebase.
				out, err = "", nil
			}
			if err != nil {
				return "", false, nil
			}
			text[i] = out
		}
		body, ok, err := landmerge.Merge(kind, text[0], text[1], text[2])
		if err != nil || !ok {
			return "", false, err
		}
		merged[file] = body
	}
	dir, err := os.MkdirTemp("", "forge-land-append-")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(dir)
	env := append(gitx.ChildEnv(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	if _, err := gitx.WithEnv("", env, "-C", main, "read-tree", tree); err != nil {
		return "", false, err
	}
	for i, file := range files {
		entry, err := gitx.Run(main, "ls-tree", ours, "--", file)
		fields := strings.Fields(entry)
		if err != nil || len(fields) < 1 {
			return "", false, nil
		}
		body := filepath.Join(dir, fmt.Sprintf("body-%d", i))
		if err := os.WriteFile(body, []byte(merged[file]), 0600); err != nil {
			return "", false, err
		}
		blob, err := gitx.Run(main, "hash-object", "-w", "--", body)
		if err != nil {
			return "", false, err
		}
		if _, err := gitx.WithEnv("", env, "-C", main, "update-index", "--cacheinfo", fields[0]+","+strings.TrimSpace(blob)+","+file); err != nil {
			return "", false, err
		}
	}
	out, err := gitx.WithEnv("", env, "-C", main, "write-tree")
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(out), true, nil
}
