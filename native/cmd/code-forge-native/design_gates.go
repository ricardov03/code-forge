package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/proof"
)

// designGateResult records an in-process gate so it runs with this binary's
// design rules even when a project's configured gates have no test command.
func designGateResult(workspace string, block ledger.Object) (ledger.Object, bool) {
	if !gatecheck.DesignRequired(workspace, block) {
		return nil, true
	}
	problems := gatecheck.Design(workspace, block)
	data, _ := json.Marshal(problems)
	return ledger.Object{{Key: "gate", Value: "design.check"}, {Key: "ok", Value: len(problems) == 0}, {Key: "duration_ms", Value: 0}, {Key: "argv", Value: []any{"code-forge", "design", "check", "--json"}}, {Key: "stdout", Value: string(data)}, {Key: "stderr", Value: ""}}, len(problems) == 0
}

func designBlockWorkspace(record, entry ledger.Object) (string, error) {
	workspace := blockString(record.Get("workspace"))
	if workspace == "" {
		return "", fmt.Errorf("block workspace is missing")
	}
	tree, err := proof.BlockTree(workspace, entry)
	if err != nil {
		return "", err
	}
	if tree != nil {
		return tree.Workspace, nil
	}
	return workspace, nil
}

// designHumanProof requires the actual lock in this block's workspace. Review
// intents and another project's outcome cannot stand in for owner approvals.
func designHumanProof(record, entry ledger.Object, proof string) error {
	workspace, err := designBlockWorkspace(record, entry)
	if err != nil {
		if gatecheck.DesignRequired(blockString(record.Get("workspace")), entry) {
			return fmt.Errorf("design-proof: %w", err)
		}
		return nil
	}
	if !gatecheck.DesignRequired(workspace, entry) {
		return nil
	}
	root := filepath.Join(workspace, "design")
	expected, err := design.Resolve(root, "outcome.json")
	if err != nil || proof == "" {
		return fmt.Errorf("design-proof: supply --proof design/outcome.json with owner-approved screens")
	}
	actual, err := filepath.EvalSymlinks(proof)
	if err != nil {
		return fmt.Errorf("design-proof: %w", err)
	}
	expected, err = filepath.EvalSymlinks(expected)
	if err != nil {
		return fmt.Errorf("design-proof: %w", err)
	}
	actual, err = filepath.Abs(actual)
	if err != nil {
		return fmt.Errorf("design-proof: %w", err)
	}
	expected, err = filepath.Abs(expected)
	if err != nil || actual != expected {
		return fmt.Errorf("design-proof: proof must be this block's design/outcome.json")
	}
	if info, err := os.Stat(actual); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("design-proof: outcome must be a regular file")
	}
	report := design.Check(root)
	if !report.OK {
		if len(report.Problems) > 0 {
			return fmt.Errorf("design-proof: design check failed: %s", report.Problems[0].Message)
		}
		return fmt.Errorf("design-proof: design check failed")
	}
	project, err := design.Load(root)
	if err != nil {
		return fmt.Errorf("design-proof: %w", err)
	}
	entries, _ := entry.Get("owned_files").([]any)
	kinds, _ := entry.Get("owned_kinds").(ledger.Object)
	selected := map[string]bool{}
	for _, id := range project.Manifest.Scope {
		if owned.OwnsFile(entries, kinds, "design/screens/"+id+"/screen.json") {
			selected[id] = true
		}
	}
	for _, screen := range report.Screens {
		if owned.OwnsFile(entries, kinds, "design/"+screen.File) {
			id, _, _ := design.ParseScreenRef(screen.Ref)
			selected[id] = true
		}
	}
	if len(selected) == 0 {
		if !report.AllApproved {
			return fmt.Errorf("design-proof: every scope screen needs a current owner approval")
		}
		return nil
	}
	for id := range selected {
		approved := false
		for _, screen := range report.Screens {
			screenID, _, _ := design.ParseScreenRef(screen.Ref)
			approved = approved || (id == screenID && screen.Approved)
		}
		if !approved {
			return fmt.Errorf("design-proof: screen %s needs a current owner approval", id)
		}
	}
	// A broad design owner must also cover missing scope screens.
	for _, value := range entries {
		file, _ := value.(string)
		if file == "design" || strings.TrimRight(file, "/") == "design" || file == "design/**" {
			if !report.AllApproved {
				return fmt.Errorf("design-proof: every scope screen needs a current owner approval")
			}
		}
	}
	return nil
}
