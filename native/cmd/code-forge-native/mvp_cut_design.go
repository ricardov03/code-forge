package main

import (
	"fmt"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/design"
)

func planDesignPages(blocks []planBlock) ([]string, error) {
	pages := []string{}
	seen := map[string]bool{}
	for _, b := range blocks {
		if b.page == "" {
			continue
		}
		if !design.IDPattern.MatchString(b.page) {
			return nil, fmt.Errorf("design_scope_page: %s has invalid page %q", b.id, b.page)
		}
		if !seen[b.page] {
			seen[b.page] = true
			pages = append(pages, b.page)
		}
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("design_scope_missing: add page screen ids to the full-scope plan table")
	}
	return pages, nil
}

// This uses the same read-only report as design status --json, after syncing
// every full-plan page, including pages that the time-box cut will defer.
func mvpApprovedDesign(root string, blocks []planBlock) (string, error) {
	pages, err := planDesignPages(blocks)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "design")
	if err = design.SyncScope(dir, pages); err != nil {
		return "", fmt.Errorf("mvp_design_not_approved: %w; run code-forge design init --plan <plan>", err)
	}
	report := design.Check(dir)
	if !report.AllApproved {
		return "", fmt.Errorf("mvp_design_not_approved: design status allApproved=false for the full plan; owner approval: code-forge design approve --from <review>")
	}
	return report.InputHash, nil
}
