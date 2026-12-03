package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/landmerge"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/memory"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/state"
)

// Combine is the local integration stage. Existing land helpers perform the
// merge, package gates, regeneration and red-tip reporting. Lane refs never move.
// The explicit --finish stage binds review/CI/promotion to this signed tip.
func laneCombine(home, run string, ids []string) error {
	// Serialize combines of this run, without holding any lane's lock or
	// changing lane records. Every lane is reverified before its merge.
	return state.WithBlockLock(home, run, "lane-combine", func() error {
		record, err := state.ReadRun(home, run)
		if err != nil {
			return err
		}
		if record.Get("status") != "active" || record.Get("lane") != nil {
			return fmt.Errorf("combine needs an active integration run, separate from a lane")
		}
		cwd := blockString(record.Get("workspace"))
		top, err := gitx.RepoTop(cwd)
		if err != nil {
			return err
		}
		if proof.Real(cwd) != proof.Real(top) {
			return fmt.Errorf("combine workspace must be the repository root")
		}
		branch, err := gitx.Run(top, "symbolic-ref", "--quiet", "--short", "HEAD")
		branch = strings.TrimSpace(branch)
		if err != nil || branch == "main" || branch == "master" {
			return fmt.Errorf("combine on a separate integration branch")
		}
		if status, err := gitx.Run(top, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
			return fmt.Errorf("combine checkout is dirty or unreadable")
		}
		original, err := gitx.Run(top, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		original = strings.TrimSpace(original)
		lanes := []*laneVerified{}
		captures := []*laneVerified{}
		seen := map[string]bool{}
		common, err := gitx.Run(top, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		for _, id := range ids {
			if seen[id] || id == run {
				return fmt.Errorf("duplicate or self lane run %s", id)
			}
			seen[id] = true
			lane, err := laneVerify(home, id)
			if err != nil {
				return fmt.Errorf("%s: %w", id, err)
			}
			other, err := gitx.Run(lane.workspace, "rev-parse", "--path-format=absolute", "--git-common-dir")
			if err != nil || proof.Real(strings.TrimSpace(other)) != proof.Real(strings.TrimSpace(common)) {
				return fmt.Errorf("lane %s belongs to another repository", id)
			}
			if _, err := gitx.Run(top, "merge-base", "--is-ancestor", lane.base, original); err != nil {
				return fmt.Errorf("lane %s base is not in the combine history", id)
			}
			captures = append(captures, lane)
			if _, err := gitx.Run(top, "merge-base", "--is-ancestor", lane.head, original); err == nil {
				continue // A retry only replays idempotent capture for this lane.
			}
			lanes = append(lanes, lane)
		}
		cfg, err := config.Load(top)
		if err != nil {
			return err
		}
		if len(lanes) == 0 {
			if err := laneCaptureMergedMemory(cfg, top, home, captures); err != nil {
				return err
			}
			fmt.Fprintln(safeStdout, "lanes already combined; memory capture complete")
			return nil
		}
		commands := landRegenerateCommands(cfg)
		auto := landmerge.FromConfig(cfg)
		// Use the same sanitized git environment as commit-tree and the
		// generator commit, before creating any trial checkout or merge objects.
		for _, identity := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
			if _, err := gitx.Run(top, "var", identity); err != nil {
				return fmt.Errorf("configure repository-local git identity before combining: git config user.name 'Your Name' and git config user.email 'you@example.com'")
			}
		}
		temporary, err := os.MkdirTemp("", "code-forge-lane-combine-")
		if err != nil {
			return err
		}
		if _, err := gitx.Run(top, "worktree", "add", "--detach", temporary, original); err != nil {
			os.Remove(temporary)
			return err
		}
		// Never force-remove a dirty failed generator: preserve its output and print
		// the path so it is reviewable. Clean trials are removed normally.
		defer func() {
			if _, err := gitx.Run(top, "worktree", "remove", temporary); err != nil {
				fmt.Fprintf(safeStderr, "lane combine: kept trial checkout %s: %v\n", temporary, err)
			}
		}()
		ensureUnionDriver(top)
		tip := original
		merged := []*laneVerified{}
		for _, expected := range lanes {
			lane, err := laneVerify(home, expected.run)
			if err != nil {
				return err
			}
			if lane.head != expected.head {
				return fmt.Errorf("lane %s moved during combine", lane.run)
			}
			b := &landBatchBlock{id: lane.run, head: lane.head, base: lane.base}
			kept, parked, err := landBatchPrecheck(top, tip, []*landBatchBlock{b}, auto, func(_ *landBatchBlock, files []string, _ []landmerge.File) {
				fmt.Fprintf(safeStderr, "lane %s conflicts: %s\n", lane.run, strings.Join(files, ", "))
			})
			if err != nil {
				return err
			}
			if len(parked) > 0 || len(kept) != 1 {
				return fmt.Errorf("lane %s conflicts", lane.run)
			}
			if _, err := gitx.Run(temporary, "checkout", "--detach", b.merged); err != nil {
				return err
			}
			merged = append(merged, lane)
			for _, prior := range merged {
				for _, block := range prior.blocks {
					result, err := laneCombinedTests(temporary, run, block)
					if err != nil {
						// This prefix adds lane.run. An earlier block's failing
						// test identifies the regression, not the new diff's owner.
						if red := landRedTipOf(top, []string{lane.run}, []string{tip, b.merged}, result, err.Error(), lane.run); red != nil {
							landRedRecord(home, run, red, false, nil, safeStderr)
						}
						return err
					}
				}
			}
			tip = b.merged
			fmt.Fprintf(safeStdout, "lane %s merged and named tests passed at %s\n", lane.run, tip)
		}
		if len(commands) > 0 {
			if err := landRegenerateAt(temporary, commands, ids, false); err != nil {
				return err
			}
		}
		// A generator may add objects; apply the same fixed fast-lane size guard.
		final, err := gitx.Run(temporary, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		final = strings.TrimSpace(final)
		big, err := landBigFiles(top, landBigFileDefaultMB*1000000, final, original)
		if err != nil {
			return err
		}
		if len(big) > 0 {
			return fmt.Errorf("combined size exceeds %d MB: %s", landBigFileDefaultMB, big[0].path)
		}
		// Refuse a concurrent checkout/head/dirty change before the only branch write.
		now, err := gitx.Run(top, "rev-parse", "HEAD")
		if err != nil || strings.TrimSpace(now) != original {
			return fmt.Errorf("combine HEAD moved; no trial promoted")
		}
		current, _ := gitx.Run(top, "symbolic-ref", "--quiet", "--short", "HEAD")
		status, err := gitx.Run(top, "status", "--porcelain")
		if err != nil || strings.TrimSpace(status) != "" || strings.TrimSpace(current) != branch {
			return fmt.Errorf("combine checkout changed; no trial promoted")
		}
		if _, err := gitx.Run(top, "merge", "--ff-only", "--", final); err != nil {
			return err
		}
		if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "lane.combine"}, {Key: "lanes", Value: ids}, {Key: "base", Value: original}, {Key: "head", Value: final}}); err != nil {
			return err
		}
		if err := laneCaptureMergedMemory(cfg, top, home, captures); err != nil {
			return err
		}
		fmt.Fprintf(safeStdout, "combined %d lane(s) at %s; next: code-forge lane combine --finish --run %s\n", len(lanes), final, run)
		return nil
	})
}

// Capture only after the integration fast-forward succeeds. Already merged
// lane retries use the same path, so a capture error can be repaired and retried.
func laneCaptureMergedMemory(cfg map[string]any, root, home string, lanes []*laneVerified) error {
	if !memory.Enabled(cfg) {
		return nil
	}
	for _, lane := range lanes {
		if _, err := memory.CaptureRunInto(lane.workspace, root, home, lane.run, autopilotRedact); err != nil {
			return fmt.Errorf("lane %s is merged but memory capture failed: %w; rerun lane combine with the same lane ids after fixing capture", lane.run, err)
		}
	}
	return nil
}

func laneCombinedTests(cwd, run string, b *laneVerifiedBlock) (landResult, error) {
	result := landResult{}
	cfg, err := config.Load(cwd)
	if err != nil {
		return result, err
	}
	p, err := gates.ResolveErr(cwd, blockMap(cfg["gates"]))
	if err != nil {
		return result, err
	}
	if !laneNamedRunner(p) {
		return result, fmt.Errorf("combine gates require a Go named-test runner")
	}
	module := gatesNamesModule(cwd, p)
	if module == "" && p.Commands["test"] != nil {
		return result, fmt.Errorf("combine gates require a Go module")
	}
	listed, err := gates.List(cwd)
	if err != nil {
		return result, err
	}
	// Full package runs let Go discover all runnable tests, examples and fuzz
	// seeds, including names absent from the block's acceptance or AST selector.
	changed := []string{}
	cliChanged := false
	for _, file := range b.files {
		rel, err := filepath.Rel(module, filepath.Join(cwd, file))
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			changed = append(changed, filepath.ToSlash(rel))
		}
		if strings.HasPrefix(filepath.ToSlash(file), "native/cmd/code-forge-native/") || strings.HasPrefix(filepath.ToSlash(file), "cmd/code-forge-native/") {
			cliChanged = true
		}
	}
	packages, all := gpkPackages(module, changed)
	touched := map[string]bool{}
	for _, pkg := range packages {
		touched[pkg] = true
	}
	// Preserve packages named by explicit acceptance tests, plus CLI vocabulary
	// coverage for command changes, without restricting their test names.
	entry := append(ledger.Object{}, b.entry...)
	if cliChanged {
		existing := gates.Strings(entry.Get("test_files"))
		entry.Set("test_files", append(existing, "TestHandoverCommandVocabulary"))
	}
	selected, err := gatesNamesSelect(cwd, module, b.id, entry, listed, b.files)
	if err != nil {
		return result, err
	}
	if selected != nil {
		for _, pkg := range selected.Packages {
			touched[pkg.Package] = true
		}
	}
	if cliChanged && gpkTested(module, "cmd/code-forge-native") {
		touched["./cmd/code-forge-native"] = true
	}
	packages = nil
	for pkg := range touched {
		packages = append(packages, pkg)
	}
	sort.Strings(packages)
	if all {
		packages = []string{"./..."}
	}
	selection := &gatesNamedSelection{Module: module}
	for _, pkg := range packages {
		selection.Packages = append(selection.Packages, gatesNamedPackage{Package: pkg})
	}
	plan := gatesNamesPlan(p, selection, nil)
	if c := p.Commands["test"]; c != nil && len(packages) > 0 {
		copy := *c
		argv := c.Argv
		i, verb := gatesNamesGoVerb(argv)
		if verb == "run" {
			// cf-gotest infers name filters from file operands. Invoke its Go
			// command directly so package coverage cannot become a named selection.
			argv = append(append([]string{}, argv[:i]...), "test", "-p", "2")
		}
		copy.Argv = gatesNamesGoArgv(argv, packages, ".")
		copy.Env = map[string]string{}
		for k, v := range c.Env {
			copy.Env[k] = v
		}
		copy.Env["CODE_FORGE_TEST_RUN"] = ""
		plan.Commands["test"] = &copy
	}
	timeout := 300000.0
	if n, ok := blockMap(cfg["gates"])["timeout_s"].(float64); ok {
		timeout = n * 1000
	}
	results, ok, err := gates.Run(context.Background(), plan, cwd, run, timeout, gates.Scope{Kind: "related", Files: b.files, Reason: gpkReasonPackages})
	result.data = ledger.Object{{Key: "results", Value: results}}
	for _, value := range results {
		row := blockObject(value)
		result.output += blockString(row.Get("stdout")) + blockString(row.Get("stderr"))
	}
	if err != nil {
		return result, err
	}
	if !ok {
		return result, fmt.Errorf("block %s full package tests failed:\n%s", b.id, result.output)
	}
	fmt.Fprintf(safeStdout, "block %s: %s\n", b.id, "full Go packages: "+strings.Join(packages, ", "))
	if dirty, err := gitx.Run(filepath.Clean(cwd), "status", "--porcelain"); err != nil || strings.TrimSpace(dirty) != "" {
		return result, fmt.Errorf("package gates changed the trial checkout")
	}
	return result, nil
}
