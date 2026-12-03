package design

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ApprovalPlan struct {
	Refs    []string `json:"refs"`
	Cleared []string `json:"cleared"`
	Outcome Outcome  `json:"outcome"`
}

// PlanApproval previews exact bytes to lock. It never writes. Stale approvals
// can be replaced; reviewed HTML, malformed manifests and unsafe links cannot.
func PlanApproval(root string, refs []string, note string) (*ApprovalPlan, error) {
	p, err := Load(root)
	if err != nil {
		return nil, err
	}
	report := Check(root)
	for _, problem := range report.Problems {
		if problem.Code != "approval" && problem.Code != "gallery" {
			return nil, fmt.Errorf("%s: %s", problem.File, problem.Message)
		}
	}
	selected := map[string]Item{}
	screens := map[string]string{}
	for _, ref := range refs {
		id, _, err := ParseScreenRef(ref)
		if err != nil {
			return nil, err
		}
		if previous := screens[id]; previous != "" && previous != ref {
			return nil, fmt.Errorf("choose one version of screen %s", id)
		}
		found := false
		for _, item := range p.Items {
			if item.Ref == ref {
				selected[ref] = item
				screens[id] = ref
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("%s: no such screen version", ref)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no screen approval intents")
	}
	plan := &ApprovalPlan{Refs: []string{}, Cleared: []string{}, Outcome: Outcome{Skill: "design", Version: "1", Request: p.Manifest.Name, Status: "approved", Files: []FileHash{}}}
	for ref := range selected {
		plan.Refs = append(plan.Refs, ref)
	}
	sort.Strings(plan.Refs)
	oldFiles := map[string]string{}
	if _, err := os.Lstat(filepath.Join(root, "outcome.json")); err == nil {
		old, err := ReadOutcome(root)
		if err != nil {
			return nil, err
		}
		plan.Outcome = *old
		if old.Status == "approved" && old.ApprovedBy != nil && *old.ApprovedBy == "owner" {
			for _, f := range old.Files {
				oldFiles[f.Path] = f.SHA256
			}
		}
	}
	keep := map[string]string{}
	// Keep valid existing approvals only. This prevents approving new shared
	// token bytes from reviving an unselected screen whose old lock was stale.
	for _, item := range p.Items {
		if strings.HasPrefix(item.Ref, "direction:") || oldFiles["design/"+item.File] == "" {
			continue
		}
		id, _, _ := ParseScreenRef(item.Ref)
		if screens[id] != "" {
			continue
		}
		files, err := LinkedFiles(root, item.File)
		if err != nil {
			return nil, err
		}
		hashes, _, err := HashFiles(root, files)
		if err != nil {
			return nil, err
		}
		valid := true
		for _, f := range hashes {
			valid = valid && oldFiles["design/"+f.Path] == f.SHA256
		}
		if !valid {
			plan.Cleared = append(plan.Cleared, item.Ref)
			continue
		}
		for _, f := range hashes {
			keep["design/"+f.Path] = f.SHA256
		}
	}
	for _, ref := range plan.Refs {
		files, err := LinkedFiles(root, selected[ref].File)
		if err != nil {
			return nil, err
		}
		hashes, _, err := HashFiles(root, files)
		if err != nil {
			return nil, err
		}
		for _, f := range hashes {
			keep["design/"+f.Path] = f.SHA256
		}
	}
	// Preserve separately approved files (for example approved deltas) only
	// while their original hash still matches. Screen/token/asset entries are
	// rebuilt from the surviving screen dependency closures above.
	for file, hash := range oldFiles {
		rel := strings.TrimPrefix(file, "design/")
		if strings.HasPrefix(rel, "screens/") || strings.HasPrefix(rel, "tokens/") || strings.HasPrefix(rel, "assets/") {
			continue
		}
		entries, _, err := HashFiles(root, []string{rel})
		if err != nil {
			return nil, err
		}
		if entries[0].SHA256 != hash {
			return nil, fmt.Errorf("separately approved file %s changed", file)
		}
		keep[file] = hash
	}
	plan.Outcome.Files = []FileHash{}
	for file, hash := range keep {
		plan.Outcome.Files = append(plan.Outcome.Files, FileHash{Path: file, SHA256: hash})
	}
	sort.Slice(plan.Outcome.Files, func(i, j int) bool { return plan.Outcome.Files[i].Path < plan.Outcome.Files[j].Path })
	sort.Strings(plan.Cleared)
	owner := "owner"
	plan.Outcome.Skill = "design"
	plan.Outcome.Status = "approved"
	plan.Outcome.ApprovedBy = &owner
	plan.Outcome.Decisions = append(plan.Outcome.Decisions, "Approved "+strings.Join(plan.Refs, ", "))
	if len(plan.Cleared) > 0 {
		plan.Outcome.Decisions = append(plan.Outcome.Decisions, "Cleared stale approvals: "+strings.Join(plan.Cleared, ", "))
	}
	if note != "" {
		plan.Outcome.Decisions = append(plan.Outcome.Decisions, note)
	}
	return plan, nil
}
