package gatecheck

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
)

// DesignRequired recognizes explicit design ownership even before initialization.
// Broad repository globs opt in only when a design tree exists, so projects
// without design/ keep their existing block workflow.
func DesignRequired(workspace string, block ledger.Object) bool {
	entries, _ := block.Get("owned_files").([]any)
	kinds, _ := block.Get("owned_kinds").(ledger.Object)
	for _, value := range entries {
		file, _ := value.(string)
		if file == "design" || strings.HasPrefix(file, "design/") {
			return true
		}
	}
	root := filepath.Join(workspace, "design")
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return false
	}
	if owned.OwnsFile(entries, kinds, "design/design.json") {
		return true
	}
	found := false
	_ = filepath.WalkDir(root, func(file string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		relative, err := filepath.Rel(workspace, file)
		if err == nil && owned.OwnsFile(entries, kinds, filepath.ToSlash(relative)) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// Design runs the portability, scope, reviewed-version and hash-lock gate. It
// is called by both gates run and close; disabling configured gates cannot skip it.
func Design(workspace string, block ledger.Object) []Blocker {
	if !DesignRequired(workspace, block) {
		return nil
	}
	report := design.Check(filepath.Join(workspace, "design"))
	blockers := []Blocker{}
	for _, problem := range report.Problems {
		blockers = append(blockers, Blocker{Code: "design-check", File: "design/" + problem.File, Detail: problem.Message})
	}
	return blockers
}
