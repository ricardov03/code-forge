package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// repairRed runs the original test against the entire original tree. Reverting
// just production files would leave repaired tests/fixtures on the RED side.
// There are no API stubs or tip module overlays here: a broken base build is
// not an expectation repair. The caller runs GREEN and signs both outcomes.
func (rg *proofRG) repairRed(workDir string, env map[string]string) (*prRed, ledger.Object, error) {
	baseFiles, err := proofReadBaseFiles(rg.dir, rg.base, []string{rg.file})
	if err != nil {
		return nil, nil, err
	}
	original := baseFiles[rg.file]
	if original == nil {
		return nil, nil, nil
	} // A new test can only be a guard.
	tip, err := os.ReadFile(filepath.Join(workDir, rg.file))
	if err != nil {
		return nil, nil, err
	}
	if slices.Equal(original, tip) {
		return nil, nil, nil
	}
	exportRoot := filepath.Join(rg.dir, ".code-forge", "export")
	if err := os.MkdirAll(exportRoot, 0700); err != nil {
		return nil, nil, err
	}
	root, err := os.MkdirTemp(exportRoot, "repair-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(root)
	// B1223: prune keeps a repair folder while the proof that made it runs.
	if err := os.WriteFile(filepath.Join(root, proofRepairOwner), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		return nil, nil, err
	}
	exp, err := proofBuildExport(rg.dir, "base", rg.base, []any{}, nil, nil, nil, root)
	if err != nil {
		return nil, nil, err
	}
	runner, err := prGoRunner(exp.dir, rg.file, rg.hook.testCase, rg.hook.hasCase)
	if err != nil {
		if strings.Contains(err.Error(), "declares no Test functions") || strings.Contains(err.Error(), "is not declared in") {
			return nil, nil, nil // Added/renamed tests still have ordinary GUARD evidence.
		}
		return &prRed{verdict: "RED_INVALID", kind: "compile"}, nil, nil
	}
	if runner == nil || !slices.Equal(runner.goNames, rg.hook.runner.goNames) {
		return nil, nil, nil
	}
	// Use the identical anchored test-name command on both sides. Base module
	// discovery above only verifies that all selected names exist in that file.
	red, err := rg.hook.red(exp.dir, env, rg.timeout)
	if err != nil {
		return nil, nil, err
	}
	if red.verdict != "RED" || red.kind != "assertion" {
		return red, nil, nil
	}
	// A passing sibling must not inherit proof from an unrelated base failure.
	// failedIDs is unbounded; failedTests is only the truncated display list.
	if !slices.Equal(red.failedIDs, rg.hook.runner.goNames) {
		return &prRed{verdict: "RED_INVALID", kind: "error"}, nil, nil
	}
	red.kind = "repair"
	return red, ledger.Object{
		{Key: "repair_base_sha", Value: exp.base},
		{Key: "repair_base_test_hash", Value: fmt.Sprintf("%x", sha256.Sum256(original))},
		{Key: "repair_tip_test_hash", Value: fmt.Sprintf("%x", sha256.Sum256(tip))},
		{Key: "repair_test_names", Value: proofList(rg.hook.runner.goNames)},
	}, nil
}
