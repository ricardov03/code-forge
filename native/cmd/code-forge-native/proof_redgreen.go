package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/ricardov03/code-forge/native/childreg"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/redgreen"
	"github.com/ricardov03/code-forge/native/state"
)

// B481: `proof red-green` runs in Go, as src/cli/proof.mjs with
// src/proof/red-green.mjs, red-parse.mjs and util/exec.mjs: the block file
// set, the export and its signed row, the journal, the revert from a
// temporary index or the assertion deletion, the filtered node:test command
// (RED, then GREEN), the restore, the signed red-green row and the JSON.
// B827: a test a proof.runners entry matches, and a .php test in a
// Pest/Laravel project (the default JUnit runner), run their runner with
// src/proof/runners.mjs, junit.mjs and xcresult.mjs (proof_runners.go).

var (
	proofTestPath     = regexp.MustCompile(`(?:^|/)(?:test|tests|testdata|__tests__|spec)/|\.(?:test|spec)\.[cm]?[jt]sx?$|Test\.php$`)
	proofNodeTestFile = regexp.MustCompile(`\.(?:mjs|cjs|js)$`)
	proofRegexMeta    = regexp.MustCompile(`[.*+?^${}()|[\]\\]`)
)

// proofTestTimeout is DEFAULT_TEST_TIMEOUT_MS (a seam for tests).
var proofTestTimeout = 600 * time.Second

const proofKillGrace = 2 * time.Second
const proofMaxBuffer = 10 * 1024 * 1024

// proofRG is one red-green call, checked up to its first side effect.
type proofRG struct {
	flake                                                   *proofFlake
	home, runID, blockID, file, label, mechanism, isolation string
	record, block                                           ledger.Object
	dir, base, tree                                         string
	redBase                                                 string
	baseValue                                               any
	argv, sources                                           []string
	packSources                                             []string
	fixtureSources                                          []string
	fixture                                                 bool
	setup                                                   [][]string
	linkDirs, copyUntracked                                 []string
	exp                                                     *proofExported
	runners                                                 []prRunner
	hook                                                    *prHook
	timeout                                                 time.Duration
	strengthen                                              *proofStrengthen // B1386
}

// proofRGFail is the refusal of an error Node words the same way; anything
// else hands over (nothing has been changed yet).
func proofRGFail(err error) (*proofRG, *proofOutcome, handoverReason) {
	var ge *gitx.Error
	if errors.As(err, &ge) {
		return nil, proofRefuse("red-green", ge.Message, 1), 0
	}
	out, reason := proofFail("red-green", err)
	if out == nil {
		reason = hProofRedGreen
	}
	return nil, out, reason
}

// proofRedGreenPlan does every check Node does before the export is built.
func proofRedGreenPlan(runID, blockID, file, testCase string, hasCase bool, mechanism string, redBaseRef ...string) (*proofRG, *proofOutcome, handoverReason) {
	const sub = "red-green"
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, hProofRedGreen
	}
	record, err := state.ReadRun(home, runID)
	if err != nil {
		return proofRGFail(err)
	}
	block := proofBlock(record, blockID)
	if block == nil || block.Get("status") != "open" {
		return nil, proofRefuse(sub, "block "+blockID+" is not open in run "+runID, 1), 0
	}
	workspace, ok := record.Get("workspace").(string)
	if !ok {
		return nil, nil, hProofRedGreen
	}
	rg := &proofRG{home: home, runID: runID, blockID: blockID, file: file, mechanism: mechanism, record: record, block: block, dir: workspace}
	rg.baseValue = block.Get("base_sha")
	wt, err := proof.BlockTree(workspace, block)
	if err != nil {
		var gitErr *gitx.CommandError
		if errors.As(err, &gitErr) {
			return nil, nil, hProofRedGreen
		}
		return nil, proofRefuse(sub, fmt.Sprintf("block %s of run %s: %s; no proof was run", blockID, runID, err.Error()), 1), 0
	}
	if wt != nil {
		rg.dir, rg.tree = wt.Workspace, wt.Path
		rg.baseValue = nil
		if object, ok := block.Get("worktree").(ledger.Object); ok {
			rg.baseValue = object.Get("base_sha")
		}
	}
	rg.base, _ = rg.baseValue.(string)
	if len(redBaseRef) > 0 && redBaseRef[0] != "" {
		ref := redBaseRef[0]
		if mechanism == "strengthen" {
			return nil, proofRefuse(sub, "--red-base cannot be combined with --mechanism strengthen", 2), 0
		}
		if mechanism == "assertion-deletion" {
			return nil, proofRefuse(sub, "--red-base cannot be combined with --mechanism assertion-deletion", 2), 0
		}
		sha, err := gitx.Run(rg.dir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		if err != nil {
			return nil, proofRefuse(sub, "--red-base "+ref+" is not a commit in this repository", 2), 0
		}
		rg.redBase = strings.TrimSpace(sha)
		if _, err := gitx.Run(rg.dir, "merge-base", "--is-ancestor", rg.redBase, rg.base); err != nil {
			return nil, proofRefuse(sub, "--red-base "+ref+" must be an ancestor of block base "+rg.base, 2), 0
		}
		rg.mechanism = "red-base"
	}

	// proofRunners: the run snapshot's proof.runners.
	snapshot, ok := blockSnapshot(record)
	if !ok {
		return nil, nil, hProofSnapshot
	}
	if runners, present := jsObject(snapshot["proof"])["runners"]; present && runners != nil {
		list, isList := runners.([]any)
		if !isList {
			return nil, proofRefuse(sub, fmt.Sprintf("run %s: proof.runners in the run snapshot is not a list", proofJSText(record.Get("run_id"))), 1), 0
		}
		if len(list) == 0 {
			return nil, proofRefuse(sub, fmt.Sprintf("run %s: proof.runners in the run snapshot is an empty list", proofJSText(record.Get("run_id"))), 1), 0
		}
		checked, err := prCheckedRunners(list)
		if err != nil {
			return nil, proofRefuse(sub, err.Error(), 1), 0
		}
		rg.runners = checked
	}
	// Explicit commands come from the snapshot; unmatched PHP tests get the Pest default.
	entry := prSelectRunner(rg.runners, file)
	if entry == nil {
		entry = prPestRunner(rg.dir, file, hasCase)
	}
	if entry == nil {
		var err error
		entry, err = prGoRunner(rg.dir, file, testCase, hasCase)
		if err != nil {
			return nil, proofRefuse(sub, err.Error(), 2), 0
		}
	}
	if entry != nil {
		hook, err := prNewHook(entry, file, testCase, hasCase, runID)
		if err != nil {
			code := 1
			if pe, ok := err.(*proofError); ok && pe.code == "usage" {
				code = 2
			}
			return nil, proofRefuse(sub, err.Error(), code), 0
		}
		rg.hook, rg.timeout = hook, entry.timeout
	} else {
		if !proofNodeTestFile.MatchString(file) {
			return nil, proofRefuse(sub, "only node:test files (.mjs, .cjs, .js) have a filtered test command in this version — add a proof.runners entry for it (see proof.md §2)", 1), 0
		}
		node, err := proofNode()
		if err != nil {
			return nil, nil, hProofRedGreen
		}
		rg.argv = []string{node, "--test"}
		if hasCase {
			rg.argv = append(rg.argv, "--test-name-pattern", "^"+proofRegexMeta.ReplaceAllString(testCase, `\$0`)+"$")
		}
		rg.argv = append(rg.argv, file)
		rg.timeout = proofTestTimeout
	}
	rg.label = file
	if hasCase {
		rg.label = file + "::" + testCase
	}
	if refusal := proofAssertTestFile(rg.dir, file); refusal != nil {
		return nil, refusal, 0
	}
	if mechanism == "strengthen" {
		if refusal := rg.planStrengthen(testCase, hasCase); refusal != nil {
			return nil, refusal, 0
		}
	}
	cfg, refusal, handover := proofConfigAt(workspace)
	if handover != 0 {
		return nil, nil, handover
	}
	if refusal != "" {
		return nil, proofRefuse(sub, refusal, 1), 0
	}
	rg.isolation = "export"
	if rg.tree == "" && jsObject(cfg["proof"])["isolation"] == "lock" {
		rg.isolation = "lock"
	}
	if rg.isolation == "lock" {
		holder, _ := record.Get("proof_lock").(ledger.Object)
		if holder.Get("block") != blockID {
			return nil, proofRefuse(sub, "proof.isolation is lock — run code-forge proof lock "+blockID+" --run "+runID+" first", 1), 0
		}
	}

	// blockFileSet: the owned changed files, minus ones deleted after base
	// that base never had.
	ownedList, ok := block.Get("owned_files").([]any)
	kinds, okKinds := block.Get("owned_kinds").(ledger.Object)
	if !ok || (!okKinds && block.Get("owned_kinds") != nil) {
		return nil, nil, hProofRedGreen
	}
	changed, err := gitx.ChangedFiles(rg.dir, rg.base)
	if err != nil {
		return proofRGFail(err)
	}
	rg.sources = []string{}
	for _, f := range changed {
		if !owned.OwnsFile(ownedList, kinds, f) {
			continue
		}
		// Go module files stay at tip on both sides; they are build inputs.
		if rg.hook != nil && rg.hook.runner.adapter == "go" {
			module := rg.hook.runner.goModule
			if filepath.Clean(f) == filepath.Join(module, "go.mod") || filepath.Clean(f) == filepath.Join(module, "go.sum") {
				continue
			}
		}

		hash, err := gitx.ContentHash(rg.dir, f)
		if err != nil {
			return nil, nil, hProofRedGreen
		}
		if hash == gitx.DeletedHash {
			if listed, err := gitx.Run(rg.dir, "ls-tree", "--name-only", "-z", rg.base, "--", f); err == nil && listed == "" {
				if history, err := gitx.Run(rg.dir, "log", "--format=%H", rg.base+"..HEAD", "--", f); err == nil && strings.TrimSpace(history) != "" {
					continue
				}
			}
		}
		// Fixture RED restores EVERY modified test file, including a selected
		// file that existed at base. Only ADDED test files stay at tip (B1174).
		// A newly added test function in a modified file may therefore be
		// missing at base; the Go classifier must reject that as invalid RED.
		if mechanism != "assertion-deletion" && rg.hook != nil && rg.hook.runner.adapter == "go" && strings.HasSuffix(f, "_test.go") && hash != gitx.DeletedHash {
			original, err := proofReadBaseFiles(rg.dir, rg.base, []string{f})
			if err != nil {
				return proofRGFail(err)
			}
			if original[f] != nil {
				rg.fixtureSources = append(rg.fixtureSources, f)
			}
		}
		packAsset := rg.hook != nil && rg.hook.runner.adapter == "go" && proofPackAsset(rg.dir, f)
		if mechanism != "assertion-deletion" && f != file && (packAsset || !proofTestPath.MatchString(f) && !strings.HasSuffix(f, "_test.go") && !prRunnerCovers(rg.runners, f)) {
			if packAsset {
				rg.packSources = append(rg.packSources, f)
			}
			rg.sources = append(rg.sources, f)
		}
	}
	if rg.redBase != "" {
		// Compare complete commit trees, without rename pairing: added and
		// deleted product files both need their historical state at RED.
		listing, err := gitx.Run(rg.dir, "diff", "--no-renames", "--name-only", "-z", rg.redBase, "HEAD", "--")
		if err != nil {
			return proofRGFail(err)
		}
		rg.sources, rg.packSources, rg.fixtureSources = nil, nil, nil
		for _, f := range strings.Split(listing, "\x00") {
			if f != "" && f != file && !strings.HasSuffix(f, "_test.go") && !proofTestPath.MatchString(f) && !strings.Contains("/"+f, "/fixtures/") && !prRunnerCovers(rg.runners, f) {
				rg.sources = append(rg.sources, f)
			}
		}
	}
	if rg.redBase == "" && mechanism == "revert" && len(rg.sources) == 0 && (rg.hook == nil || rg.hook.runner.adapter != "go") {
		return nil, proofRefuse(sub, "block "+blockID+" changed no non-test source file to revert — use --mechanism assertion-deletion", 2), 0
	}
	// the adapter's precheck runs before the export is built and before any file is reverted
	if rg.hook != nil {
		if err := prPrecheck(rg.hook.runner, runID); err != nil {
			return nil, proofRefuse(sub, err.Error(), 1), 0
		}
	}
	if rg.isolation == "export" {
		exportCfg := jsObject(jsObject(cfg["proof"])["export"])
		var okLink, okCopy bool
		rg.linkDirs, okLink = proofStrings(exportCfg["link_dirs"], proofDefaultLinkDirs)
		rg.copyUntracked, okCopy = proofStrings(exportCfg["copy_untracked"], proofDefaultCopyUntracked)
		if !okLink || !okCopy {
			return nil, nil, hProofRedGreen
		}
		if value := jsObject(jsObject(cfg["proof"])["worktree"])["setup"]; value != nil {
			list, ok := value.([]any)
			if !ok {
				return nil, nil, hProofRedGreen
			}
			for _, item := range list {
				argv, ok := proofStrings(item, nil)
				if !ok || len(argv) == 0 {
					return nil, nil, hProofRedGreen
				}
				rg.setup = append(rg.setup, argv)
			}
		}
	}
	return rg, nil, 0
}

func proofAssertTestFile(dir, file string) *proofOutcome {
	if info, err := os.Lstat(filepath.Join(dir, file)); err != nil || !info.Mode().IsRegular() {
		return proofRefuse("red-green", "--test "+file+" is not a file in "+dir, 2)
	}
	return nil
}

// export builds the measurement export and signs its row (exportAndRecord).
// An error before the row hands over: Node rebuilds the export from scratch.
func (rg *proofRG) export() (*proofOutcome, handoverReason) {
	exportRoot := ""
	if rg.tree != "" {
		exportDir, err := proofExportDir(rg.dir, rg.blockID)
		if workspace, ok := rg.record.Get("workspace").(string); ok {
			exportDir, err = proofExportDir(workspace, rg.blockID)
		}
		if err != nil {
			_, out, reason := proofRGFail(err)
			return out, reason
		}
		exportRoot = filepath.Dir(exportDir)
	}
	var siblings []proofSibling
	if rg.tree == "" {
		siblings = proofOpenSiblings(rg.record, rg.blockID) // B1242
	}
	exp, err := proofBuildExportWith(rg.dir, rg.blockID, rg.baseValue, rg.block.Get("owned_files"), rg.block.Get("owned_kinds"), rg.linkDirs, rg.copyUntracked, exportRoot, siblings)
	if err != nil {
		_, out, reason := proofRGFail(err)
		return out, reason
	}
	fields := ledger.Object{{Key: "step", Value: "export"}, {Key: "base_sha", Value: exp.base}, {Key: "restored", Value: proofList(exp.restored)}, {Key: "untracked", Value: proofList(exp.untracked)}}
	fields = proofExportFields(fields, exp, true)
	if rg.tree != "" {
		fields = append(fields, ledger.Field{Key: "worktree", Value: rg.tree})
	}
	if err := proofRecord(rg.home, rg.runID, rg.blockID, "export", fields); err != nil {
		var se *state.Error
		if errors.As(err, &se) {
			return proofRefuse("red-green", se.Message, 1), 0
		}
		return proofRefuse("red-green", err.Error(), 1), 0
	}
	rg.exp = exp
	return nil, 0
}

// proofRGResult is what runRedGreen returns.
type proofRGResult struct {
	mechanism  string
	red        *proofRedParse
	green      any
	proven     bool
	guard      bool
	setup      bool
	outputTail string
	runnerRed  *prRed
	repair     ledger.Object
}

// run is the rest of the verb after the export: the red→green proof, its
// signed row and the JSON. Errors here are refusals (exit 2 for usage).
func (rg *proofRG) run(stdout, stderr io.Writer) int {
	fail := func(err error) int {
		code := 1
		var pe *proofError
		if errors.As(err, &pe) && pe.code == "usage" {
			code = 2
		}
		message := err.Error()
		var se *state.Error
		if errors.As(err, &se) {
			message = se.Message
		}
		fmt.Fprint(stderr, "proof red-green: "+message+"\n")
		return code
	}
	workDir := rg.dir
	if rg.exp != nil {
		workDir = rg.exp.dir
		if refusal := proofAssertTestFile(workDir, rg.file); refusal != nil {
			fmt.Fprint(stderr, refusal.stderr)
			return refusal.code
		}
	}
	// Bind caller evidence to the selected file's measured bytes, including
	// when the label selects one test case or measurement uses an export.
	testHash := ""
	if rg.hook != nil && rg.hook.runner.adapter == "go" {
		var err error
		testHash, err = gitx.ContentHash(workDir, rg.file)
		if err != nil {
			return fail(err)
		}
		if testHash == gitx.DeletedHash {
			return fail(fmt.Errorf("selected test file %s is missing", rg.file))
		}
	}
	if rg.strengthen != nil {
		return rg.runStrengthen(workDir, testHash, stdout, stderr, fail)
	}
	result, err := func() (*proofRGResult, error) {
		if rg.flake != nil {
			stop, err := rg.flake.startLoad()
			if err != nil {
				return nil, err
			}
			defer stop()
			if child := rg.flake.child; child != nil {
				base := filepath.Join(workDir, ".code-forge")
				if err := os.MkdirAll(base, 0o700); err != nil {
					return nil, err
				}
				if child.dir, err = os.MkdirTemp(base, "child-fault-"); err != nil {
					return nil, err
				}
				defer os.RemoveAll(child.dir)
			}
		}
		result, err := rg.redGreen(workDir, stderr)
		if err == nil && rg.flake != nil && rg.flake.child != nil {
			child := rg.flake.child
			if result.red != nil && result.red.kind == "fault-control" {
				fmt.Fprintln(stderr, "the old tests also fail without the child fault, so the fault proves nothing")
			}
			fmt.Fprintf(stderr, "child fault %s=%s: fewest starts in a counted run: old %d, new %d\n", child.command, child.fault, child.redStarts, child.greenStarts)
		}
		return result, err
	}()
	if err != nil {
		return fail(err)
	}
	// B1386: a Go test that changed alone (no source to revert) and existed at
	// base can still be proven stricter by the strengthen mechanism.
	if result.guard && len(rg.sources) == 0 && slices.Contains(rg.fixtureSources, rg.file) {
		fmt.Fprint(stderr, "next: code-forge proof red-green "+rg.blockID+" --run "+rg.runID+" --test "+rg.file+" --mechanism strengthen\n")
	}
	packCoverage := map[string]bool{}
	if rg.flake == nil && result.proven && result.mechanism == "revert" && result.red.kind != "repair" && result.red.kind != "fixture" {
		packCoverage, err = rg.provenPackAssets(workDir)
		if err != nil {
			return fail(err)
		}
	}
	coverList := []string{rg.file}
	if result.mechanism == "revert" && (result.red == nil || result.red.kind != "repair" && result.red.kind != "fixture") {
		coverList = []string{}
		seen := map[string]bool{}
		if rg.hook != nil && rg.hook.runner.adapter == "go" && result.proven {
			coverList = append(coverList, rg.file)
			seen[rg.file] = true
		}
		for _, s := range rg.sources {
			if slices.Contains(rg.packSources, s) && !packCoverage[s] {
				continue
			}
			p := posixNormalize(s)
			if !seen[p] {
				seen[p] = true
				coverList = append(coverList, p)
			}
		}
		gitx.SortStrings(coverList)
	}
	if result.proven && result.red.kind == "fixture" {
		coverList, err = gatecheck.FixtureCoverage(workDir, rg.file, rg.fixtureSources)
		if err != nil {
			return fail(err)
		}
		coverList = append(coverList, rg.file)
		gitx.SortStrings(coverList)
	}
	if rg.flake != nil {
		coverList = []string{}
		if result.proven {
			coverList = append(coverList, rg.file)
		}
	}
	var redVerdict, redKind, failed any
	if result.red != nil {
		redVerdict, redKind, failed = result.red.verdict, result.red.kind, result.red.failed
	}
	proven := result.proven && result.red != nil
	fields := ledger.Object{
		{Key: "step", Value: "red-green"}, {Key: "test", Value: rg.label}, {Key: "mechanism", Value: result.mechanism},
		{Key: "red_kind", Value: redKind}, {Key: "red", Value: redVerdict}, {Key: "green", Value: result.green},
		{Key: "proven", Value: proven}, {Key: "failed", Value: failed}, {Key: "covers", Value: proofList(coverList)},
	}
	if rg.flake != nil {
		fields = append(fields, rg.flake.fields()...)
	}
	if rg.redBase != "" {
		fields.Set("red_base", rg.redBase)
	}
	if len(rg.packSources) > 0 {
		fields = append(fields, ledger.Field{Key: "sources", Value: proofList(rg.sources)})
	}
	// only when a runner really ran: its adapter, the bounded failed test
	// names and the env variable names (row and JSON alike)
	var runnerFields ledger.Object
	if proven && testHash != "" && (redKind == "assertion" || redKind == "stub" || redKind == "fixture") {
		runnerFields = append(runnerFields, ledger.Field{Key: "test_hash", Value: testHash})
	}
	if rg.hook != nil {
		failedTests := []string{}
		if result.runnerRed != nil {
			failedTests = result.runnerRed.failedTests
		}
		runnerFields = append(runnerFields, ledger.Object{
			{Key: "runner", Value: rg.hook.runner.adapter}, {Key: "failed_tests", Value: proofList(failedTests)},
			{Key: "env_keys", Value: proofList(rg.hook.runner.envKeys())},
		}...)
		if result.runnerRed != nil {
			r := result.runnerRed
			if r.output != "" {
				runnerFields = append(runnerFields, ledger.Field{Key: "red_output", Value: r.output})
			}
			if len(r.stubbedSymbols) > 0 {
				runnerFields = append(runnerFields, ledger.Field{Key: "classification", Value: r.stubClassification}, ledger.Field{Key: "stubbed_symbols", Value: proofList(r.stubbedSymbols)})
			}
			if r.stubError != "" {
				runnerFields = append(runnerFields, ledger.Field{Key: "stub_error", Value: r.stubError})
			}
		}
	}
	if result.guard {
		fields.Set("guard", true)
	}
	fields = append(fields, runnerFields...)
	if proven && redKind == "fixture" {
		hashes := ledger.Object{}
		for _, file := range rg.fixtureSources {
			hash, err := gitx.ContentHash(workDir, file)
			if err != nil {
				return fail(err)
			}
			hashes.Set(file, hash)
		}
		sha, err := proofGit(rg.dir, nil, "", "rev-parse", rg.base+"^{commit}")
		if err != nil {
			return fail(err)
		}
		result.repair = ledger.Object{{Key: "fixture_base_sha", Value: strings.TrimSpace(sha)}, {Key: "fixture_hashes", Value: hashes}}
	}
	fields = append(fields, result.repair...)
	if result.setup {
		fields = append(fields, ledger.Field{Key: "reason", Value: "setup"}, ledger.Field{Key: "output_tail", Value: result.outputTail})
	}
	if err := proofRecord(rg.home, rg.runID, rg.blockID, rg.isolation, fields); err != nil {
		return fail(err)
	}
	out := ledger.Object{
		{Key: "block", Value: rg.blockID}, {Key: "test", Value: rg.label}, {Key: "mechanism", Value: result.mechanism},
		{Key: "isolation", Value: rg.isolation}, {Key: "red", Value: redVerdict}, {Key: "red_kind", Value: redKind},
		{Key: "green", Value: result.green}, {Key: "proven", Value: proven},
	}
	if rg.flake != nil {
		out = append(out, rg.flake.fields()...)
	}
	if rg.redBase != "" {
		out.Set("red_base", rg.redBase)
	}
	if result.guard {
		out.Set("guard", true)
	}
	out = append(out, runnerFields...)
	out = append(out, result.repair...)
	if result.setup {
		out = append(out, ledger.Field{Key: "reason", Value: "setup"}, ledger.Field{Key: "output_tail", Value: result.outputTail})
	}
	if rg.exp != nil {
		out = append(out, ledger.Field{Key: "export", Value: proofExportFields(ledger.Object{
			{Key: "dir", Value: rg.exp.dir}, {Key: "restored", Value: proofList(rg.exp.restored)}, {Key: "untracked", Value: proofList(rg.exp.untracked)},
		}, rg.exp, false)})
	}
	fmt.Fprint(stdout, proofJSON(out))
	if proven || result.guard && result.green == "GREEN" {
		return 0
	}
	return 1
}

// redGreen is runRedGreen without a record (the CLI writes the row).
func (rg *proofRG) redGreen(workDir string, stderr io.Writer) (*proofRGResult, error) {
	if err := proofRelPath(rg.file, "test.file"); err != nil {
		return nil, err
	}
	for _, s := range rg.sources {
		if err := proofRelPath(s, "sources"); err != nil {
			return nil, err
		}
	}
	if rg.base == "" || strings.HasPrefix(rg.base, "-") {
		return nil, &proofError{"bad-ref", "red-green: base must be a commit"}
	}
	if rg.flake != nil && len(rg.sources) == 0 {
		return nil, &proofError{"usage", "--flake requires sources to revert (source or fixture changes, or --red-base with differing product code); RED and GREEN must use different trees"}
	}
	label := rg.label
	mechanism := "revert"
	if rg.redBase != "" {
		mechanism = "red-base"
	} else if rg.mechanism == "assertion-deletion" || len(rg.sources) == 0 && (rg.hook == nil || rg.hook.runner.adapter != "go") {
		mechanism = "assertion-deletion"
	}
	journal, err := proofReadJournal(workDir)
	if err != nil {
		return nil, err
	}
	if journal != nil {
		return nil, &proofError{"journal-present", "a red→green journal exists in " + workDir + " — an earlier run was interrupted; run code-forge proof restore first"}
	}
	env := proofTestEnv()
	if rg.hook != nil && rg.hook.runner.adapter == "go" {
		for _, entry := range redgreen.GoEnv(nil) {
			key, value, _ := strings.Cut(entry, "=")
			env[key] = value
		}
	}
	for _, argv := range rg.setup {
		res := proofExec(argv, workDir, env, rg.runID, rg.timeout)
		if res.ok() {
			continue
		}
		tail := rgJSTrim(res.stdout + "\n" + res.stderr + "\n" + res.err)
		if units := utf16.Encode([]rune(tail)); len(units) > 4000 {
			tail = string(utf16.Decode(units[len(units)-4000:]))
		}
		fmt.Fprint(stderr, "SETUP_FAILED "+label+"\n"+tail+"\n")
		return &proofRGResult{mechanism: mechanism, setup: true, outputTail: tail}, nil
	}

	type redFile struct {
		rel   string
		bytes []byte
	}
	redState := []redFile{}
	if mechanism == "revert" || mechanism == "red-base" {
		files := []string{}
		seen := map[string]bool{}
		for _, s := range rg.sources {
			if !seen[s] {
				seen[s] = true
				files = append(files, s)
			}
		}
		gitx.SortStrings(files)
		ref := rg.base
		if rg.redBase != "" {
			ref = rg.redBase
		}
		base, err := proofReadBaseFiles(rg.dir, ref, files)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			redState = append(redState, redFile{f, base[f]})
		}
	} else {
		abs := filepath.Join(workDir, rg.file)
		if info := proofLstat(abs); info == nil || !info.Mode().IsRegular() {
			return nil, &proofError{"bad-path", "red-green: " + rg.file + " is not a regular file"}
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		deleted, err := proofDeleteAssertions(rg.file, data)
		if err != nil {
			return nil, err
		}
		redState = append(redState, redFile{rg.file, deleted})
	}
	paths := make([]string, len(redState))
	for i, f := range redState {
		paths[i] = f.rel
	}
	if err := proofWriteJournal(workDir, paths, mechanism, label); err != nil {
		return nil, err
	}
	var runnerRed *prRed
	red, err := func() (red *proofRedParse, err error) {
		defer func() {
			if _, restoreErr := proofRestoreJournal(workDir); restoreErr != nil {
				red, err = nil, restoreErr
			}
		}()
		for _, f := range redState {
			abs := filepath.Join(workDir, f.rel)
			if err := os.Remove(abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			if f.bytes != nil {
				if err := os.MkdirAll(filepath.Dir(abs), 0o777); err != nil {
					return nil, err
				}
				if err := os.WriteFile(abs, f.bytes, 0o666); err != nil {
					return nil, err
				}
			}
		}
		if rg.hook != nil {
			if rg.flake != nil {
				r, err := rg.flake.red(rg.hook, workDir, env, rg.timeout)
				if err != nil {
					return nil, err
				}
				runnerRed = r
				return &proofRedParse{verdict: r.verdict, kind: r.kind, failed: r.failed}, nil
			}
			r, err := rg.hook.red(workDir, env, rg.timeout)
			if err != nil {
				return nil, err
			}
			if (mechanism == "revert" || mechanism == "red-base") && rg.hook.runner.adapter == "go" && r.kind == "compile" && !rg.fixture {
				module := rg.hook.runner.goModule
				pkg, relErr := filepath.Rel(filepath.Join(workDir, module), filepath.Dir(filepath.Join(workDir, rg.file)))
				if relErr != nil {
					return nil, relErr
				}
				stubs, stubErr := redgreen.Prepare(filepath.Join(workDir, module), filepath.Join(rg.dir, module), "./"+filepath.ToSlash(pkg))
				if stubErr != nil {
					r.stubError = stubErr.Error()
				} else {
					defer stubs.Cleanup()
					step, stepErr := rg.hook.goStep(workDir, env, rg.timeout)
					if stepErr != nil {
						return nil, stepErr
					}
					stubRed := prGoRedWithStubs(step, len(stubs.Symbols) > 0)
					r = &stubRed
					r.stubClassification, r.stubbedSymbols = stubs.Classification, stubs.Symbols
				}
			}
			runnerRed = r
			return &proofRedParse{verdict: r.verdict, kind: r.kind, failed: r.failed}, nil
		}
		parsed := proofParseRed(proofExec(rg.argv, workDir, env, rg.runID, rg.timeout))
		return &parsed, nil
	}()
	if err != nil {
		return nil, err
	}
	var repair ledger.Object
	if rg.flake == nil && mechanism == "revert" && rg.hook != nil && rg.hook.runner.adapter == "go" && red.verdict == "NOT_RED" && !rg.fixture {
		baseline, evidence, err := rg.repairRed(workDir, env)
		if err != nil {
			return nil, err
		}
		if baseline != nil {
			runnerRed = baseline
			red = &proofRedParse{verdict: baseline.verdict, kind: baseline.kind, failed: baseline.failed}
			repair = evidence
		}
	}
	if rg.flake == nil && !rg.fixture && mechanism == "revert" && rg.hook != nil && rg.hook.runner.adapter == "go" && red.verdict == "NOT_RED" && slices.ContainsFunc(rg.fixtureSources, func(file string) bool { return file != rg.file }) {
		fixture := *rg
		fixture.fixture, fixture.sources, fixture.setup = true, rg.fixtureSources, nil
		return fixture.redGreen(workDir, stderr)
	}
	if rg.flake != nil && red.verdict == "RED" && (red.kind != "assertion" || rg.flake.redFailures < 1) {
		red.verdict = "RED_INVALID"
	}
	if rg.fixture && red.verdict == "RED" && red.kind == "assertion" {
		red.kind, runnerRed.kind = "fixture", "fixture"
	}
	guard := rg.flake == nil && mechanism != "red-base" && rg.hook != nil && rg.hook.runner.adapter == "go" && red.verdict == "NOT_RED"
	if guard {
		red.verdict = "GUARD"
	}
	if red.verdict == "RED_INVALID" {
		fmt.Fprint(stderr, "RED_INVALID "+label+" ("+red.kind+")\n")
	} else if mechanism == "red-base" {
		fmt.Fprint(stderr, red.verdict+" "+label+" ("+red.kind+")\n")
	} else {
		fmt.Fprint(stderr, red.verdict+" "+label+"\n")
	}
	var green any
	if red.verdict == "RED" || guard || rg.flake != nil && red.verdict == "NOT_RED" {
		green = "NOT_GREEN"
		if rg.flake != nil {
			green = rg.flake.green(rg.hook, workDir, env, rg.timeout)
		} else if guard {
			tip, err := rg.hook.red(workDir, env, rg.timeout)
			if err == nil && tip.verdict == "NOT_RED" {
				green = "GREEN"
			}
		} else if rg.hook != nil {
			// GREEN needs exit 0 AND a report in which every test that
			// failed at RED passed; only the exact word GREEN proves
			if rg.hook.green(workDir, env, rg.timeout, runnerRed) == "GREEN" {
				green = "GREEN"
			}
		} else if proofExec(rg.argv, workDir, env, rg.runID, rg.timeout).ok() {
			green = "GREEN"
		}
		fmt.Fprint(stderr, green.(string)+" "+label+"\n")
	}
	proven := red.verdict == "RED" && green == "GREEN"
	if rg.flake != nil {
		proven = proven && red.kind == "assertion" && rg.flake.redFailures >= 1
	}
	return &proofRGResult{guard: guard, mechanism: mechanism, red: red, green: green, proven: proven, runnerRed: runnerRed, repair: repair}, nil
}

// proofReadBaseFiles is readBaseFiles: each file's bytes at base, or nil
// when base does not have it, through a temporary index.
func proofReadBaseFiles(repoDir, base string, files []string) (map[string][]byte, error) {
	resolved, err := proofGit(repoDir, nil, "", "rev-parse", base+"^{commit}")
	if err != nil {
		var pe *proofError
		if errors.As(err, &pe) {
			return nil, &proofError{"bad-ref", "red-green: the base is not a commit in this repository"}
		}
		return nil, err
	}
	sha := strings.TrimSpace(resolved)
	listing, err := proofGit(repoDir, nil, "", "ls-tree", "-r", "-z", "--full-tree", "--name-only", sha)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, name := range strings.Split(listing, "\x00") {
		if name != "" {
			listed[name] = true
		}
	}
	out := map[string][]byte{}
	present := []string{}
	for _, f := range files {
		if listed[f] {
			present = append(present, f)
		}
	}
	if len(present) == 0 {
		return out, nil
	}
	scratchBase := os.TempDir()
	if root := os.Getenv("CODE_FORGE_TMP_ROOT"); filepath.IsAbs(root) {
		scratchBase = root
	}
	if err := os.MkdirAll(scratchBase, 0o700); err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp(scratchBase, "red-green-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}
	into := filepath.Join(scratch, "tree")
	if _, err := proofGit(repoDir, env, "", "read-tree", sha); err != nil {
		return nil, err
	}
	if _, err := proofGit(repoDir, env, strings.Join(present, "\x00")+"\x00", "checkout-index", "-f", "-z", "--stdin", "--prefix="+into+string(filepath.Separator)); err != nil {
		return nil, err
	}
	for _, rel := range present {
		data, err := os.ReadFile(filepath.Join(into, rel))
		if err != nil {
			return nil, err
		}
		out[rel] = data
	}
	return out, nil
}

// proofWriteJournal is writeJournal: every file's bytes, hash and mode (or
// absent), written atomically before any change.
func proofWriteJournal(workDir string, files []string, mechanism, test string) error {
	entries := []any{}
	for _, rel := range files {
		abs := filepath.Join(workDir, rel)
		info := proofLstat(abs)
		if info == nil {
			entries = append(entries, ledger.Object{{Key: "path", Value: rel}, {Key: "existed", Value: false}})
			continue
		}
		if !info.Mode().IsRegular() {
			return &proofError{"bad-path", "red-green: " + rel + " is not a regular file"}
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		entries = append(entries, ledger.Object{
			{Key: "path", Value: rel}, {Key: "existed", Value: true}, {Key: "sha256", Value: proofSha(data)},
			{Key: "mode", Value: float64(info.Mode().Perm())}, {Key: "content", Value: base64.StdEncoding.EncodeToString(data)},
		})
	}
	journal := ledger.Object{
		{Key: "version", Value: float64(1)}, {Key: "pid", Value: float64(os.Getpid())},
		{Key: "created_at", Value: proofNow().UTC().Format("2006-01-02T15:04:05.000Z")},
		{Key: "mechanism", Value: mechanism}, {Key: "test", Value: test}, {Key: "files", Value: entries},
	}
	file := filepath.Join(workDir, proofJournalRel)
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", []byte(proofJSON(journal)), 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

// proofTestEnv is testEnv(): the environment minus NODE_TEST_CONTEXT.
func proofTestEnv() map[string]string {
	env := map[string]string{}
	for _, s := range os.Environ() {
		k, v, _ := strings.Cut(s, "=")
		if k != "NODE_TEST_CONTEXT" {
			env[k] = v
		}
	}
	return env
}

// proofExecResult is util/exec.mjs's result.
type proofExecResult struct {
	code                *int
	signal              string
	stdout, stderr, err string
	timedOut, overflow  bool
}

func (r *proofExecResult) ok() bool {
	return r.err == "" && !r.timedOut && !r.overflow && r.code != nil && *r.code == 0
}

type proofCapped struct {
	mu       sync.Mutex
	data     []byte
	over     *bool
	overKill func()
}

func (c *proofCapped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if *c.over {
		return len(p), nil
	}
	if room := proofMaxBuffer - len(c.data); len(p) > room {
		c.data = append(c.data, p[:room]...)
		*c.over = true
		c.overKill()
		return len(p), nil
	}
	c.data = append(c.data, p...)
	return len(p), nil
}

var proofErrnoNames = map[syscall.Errno]string{
	syscall.ENOENT: "ENOENT", syscall.EACCES: "EACCES", syscall.ENOTDIR: "ENOTDIR", syscall.ENOEXEC: "ENOEXEC",
	syscall.EPERM: "EPERM", syscall.E2BIG: "E2BIG", syscall.ELOOP: "ELOOP", syscall.ENAMETOOLONG: "ENAMETOOLONG",
}

// proofExec is exec(): its own process group, the timeout (TERM, KILL after
// the grace), 10 MB per stream, SIGINT/SIGTERM/SIGHUP forwarded to the group
// and then re-raised, and the group's leftovers stopped after the leader.
func proofExec(argv []string, cwd string, env map[string]string, runID string, timeout time.Duration) *proofExecResult {
	res := &proofExecResult{}
	vars := map[string]string{}
	for k, v := range env {
		vars[k] = v
	}
	vars["CODE_FORGE_OWNER_PID"] = strconv.Itoa(os.Getpid())
	if start := filelock.ProcessStartTime(os.Getpid()); start != nil {
		vars["CODE_FORGE_OWNER_START_TIME"] = *start
	} else {
		delete(vars, "CODE_FORGE_OWNER_START_TIME")
	}
	if _, present := vars["CODE_FORGE_RUN_ID"]; !present {
		vars["CODE_FORGE_RUN_ID"] = runID
	}
	// Go test children can invoke a CLI against their own fixture run.
	if len(argv) > 1 && argv[0] == "go" && argv[1] == "test" {
		delete(vars, "CODE_FORGE_RUN_ID")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var mu sync.Mutex
	exited := false
	group := func(sig syscall.Signal) {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, sig)
		}
	}
	stdout := &proofCapped{over: &res.overflow, overKill: func() { group(syscall.SIGKILL) }}
	stderr := &proofCapped{over: &res.overflow, overKill: func() { group(syscall.SIGKILL) }}
	outRead, outWrite, err1 := os.Pipe()
	errRead, errWrite, err2 := os.Pipe()
	if err1 != nil || err2 != nil {
		res.err = "spawn " + argv[0] + " EMFILE"
		return res
	}
	defer outRead.Close()
	defer errRead.Close()
	cmd.Stdout, cmd.Stderr = outWrite, errWrite
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		outWrite.Close()
		errWrite.Close()
		name := "ENOENT"
		var errno syscall.Errno
		if errors.As(err, &errno) {
			if known, ok := proofErrnoNames[errno]; ok {
				name = known
			} else {
				name = errno.Error()
			}
		}
		res.err = "spawn " + argv[0] + " " + name
		return res
	}
	settled := childreg.Begin(nil, cmd.Process.Pid, argv[0]) // exec.mjs registerPid (B573)
	outWrite.Close()
	errWrite.Close()
	var drains sync.WaitGroup
	drains.Add(2)
	go func() { defer drains.Done(); _, _ = io.Copy(stdout, outRead) }()
	go func() { defer drains.Done(); _, _ = io.Copy(stderr, errRead) }()
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-signals:
			s := sig.(syscall.Signal)
			group(s)
			signal.Reset(s)
			_ = syscall.Kill(os.Getpid(), s)
		case <-done:
		}
	}()
	var killTimer *time.Timer
	termTimer := time.AfterFunc(timeout, func() {
		mu.Lock()
		defer mu.Unlock()
		if exited {
			return
		}
		res.timedOut = true
		group(syscall.SIGTERM)
		killTimer = time.AfterFunc(proofKillGrace, func() { group(syscall.SIGKILL) })
	})
	waitErr := cmd.Wait()
	mu.Lock()
	exited = true
	termTimer.Stop()
	if killTimer != nil {
		killTimer.Stop()
	}
	mu.Unlock()
	close(done)
	gates.StopRemaining(cmd.Process.Pid)
	settled()
	drains.Wait()
	if cmd.ProcessState == nil {
		res.err = waitErr.Error()
	} else if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		res.signal = proofSignalName(status.Signal())
	} else {
		code := cmd.ProcessState.ExitCode()
		res.code = &code
	}
	if res.overflow {
		res.err = "exec: maxBufferBytes exceeded"
	}
	res.stdout, res.stderr = jsDecode(stdout.data), jsDecode(stderr.data)
	return res
}

// proofSignalName is Node's signal name (SIGKILL), not Go's text ("killed").
func proofSignalName(sig syscall.Signal) string {
	for name, value := range map[string]syscall.Signal{"SIGKILL": syscall.SIGKILL, "SIGTERM": syscall.SIGTERM, "SIGINT": syscall.SIGINT,
		"SIGHUP": syscall.SIGHUP, "SIGSEGV": syscall.SIGSEGV, "SIGABRT": syscall.SIGABRT, "SIGBUS": syscall.SIGBUS, "SIGPIPE": syscall.SIGPIPE} {
		if sig == value {
			return name
		}
	}
	return "SIG" + strconv.Itoa(int(sig))
}

// proofNode resolves the node that runs a user project's `node --test`
// red/green proof: CODE_FORGE_NODE when it resolves, else node on PATH.
func proofNode() (string, error) {
	if override := os.Getenv("CODE_FORGE_NODE"); override != "" {
		if p, err := exec.LookPath(override); err == nil {
			if p, err = filepath.EvalSymlinks(p); err == nil {
				return p, nil
			}
		}
	}
	p, err := exec.LookPath("node")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}
