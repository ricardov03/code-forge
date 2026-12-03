package mvp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// ScopeDrop is a signed revision of the cut, never a new approval or clock.
type ScopeDrop struct {
	PreviousScopeSHA string   `json:"previous_scope_sha"`
	ScopeSHA         string   `json:"scope_sha"`
	Scope            Scope    `json:"scope"`
	Dropped          []string `json:"dropped"`
	Reason           string   `json:"reason"`
}

type DropPlan struct {
	Approval Approval
	Revision ScopeDrop
}

func dropScope(scope Scope, requested []string, reason string) (Scope, []string, error) {
	selected := map[string]bool{}
	known := map[string]bool{}
	for _, s := range scope.In {
		known[s.Block] = true
	}
	if len(requested) == 0 {
		return scope, nil, fmt.Errorf("name at least one In block")
	}
	for _, id := range requested {
		if !known[id] {
			return scope, nil, fmt.Errorf("block %s is not In", id)
		}
		selected[id] = true
	}
	for changed := true; changed; {
		changed = false
		for _, s := range scope.In {
			if selected[s.Block] {
				continue
			}
			for _, dep := range s.DependsOn {
				if selected[dep] {
					selected[s.Block] = true
					changed = true
					break
				}
			}
		}
	}
	next := scope
	next.In = []Story{}
	next.Out = append([]Excluded{}, scope.Out...)
	dropped := []string{}
	for _, s := range scope.In {
		if selected[s.Block] {
			dropped = append(dropped, s.Block)
			next.Out = append(next.Out, Excluded{Block: s.Block, Story: s.Story, Why: reason, Phase: 2})
		} else {
			next.In = append(next.In, s)
		}
	}
	// Keep the walking-skeleton warning honest after an owner cuts an activity.
	activities := map[string]bool{}
	for _, s := range next.In {
		activities[s.Activity] = true
	}
	risks := []string{}
	for _, risk := range next.Risks {
		if !strings.HasPrefix(risk, "walking_skeleton_missing:") {
			risks = append(risks, risk)
		}
	}
	next.SkeletonOK = true
	seen := map[string]bool{}
	for _, s := range scope.In {
		if !activities[s.Activity] && !seen[s.Activity] {
			next.SkeletonOK = false
			seen[s.Activity] = true
			risks = append(risks, "walking_skeleton_missing: "+s.Activity)
		}
	}
	// Existing missing activities are still missing; the original cut keeps that evidence.
	for _, risk := range scope.Risks {
		if strings.HasPrefix(risk, "walking_skeleton_missing:") {
			activity := strings.TrimSpace(strings.TrimPrefix(risk, "walking_skeleton_missing:"))
			if !seen[activity] {
				risks = append(risks, risk)
				next.SkeletonOK = false
			}
		}
	}
	next.Risks = risks
	return next, dropped, nil
}

// ApplyScopeDrops verifies the SHA chain and the exact dependency-closed removal.
// Its input rows must already have passed SignedRows.
func ApplyScopeDrops(a Approval, rows []map[string]any) (Approval, error) {
	for _, row := range rows {
		if row["event"] != "mvp.scope_drop" {
			continue
		}
		var d ScopeDrop
		data, err := json.Marshal(row)
		if err != nil {
			return a, err
		}
		if err = json.Unmarshal(data, &d); err != nil {
			return a, err
		}
		expected, dropped, err := dropScope(a.Scope, d.Dropped, d.Reason)
		if err != nil {
			return a, err
		}
		body, _ := d.Scope.JSON()
		if d.PreviousScopeSHA != a.ScopeSHA || d.ScopeSHA != scopeHash(body) || !reflect.DeepEqual(dropped, d.Dropped) || !reflect.DeepEqual(expected, d.Scope) {
			return a, fmt.Errorf("invalid signed MVP scope-drop revision")
		}
		a.Scope, a.ScopeSHA = d.Scope, d.ScopeSHA
	}
	return a, nil
}

func dropApproval(home, run string, record ledger.Object) (Approval, error) {
	var a Approval
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return a, err
	}
	for _, row := range rows {
		if row["event"] == "mvp.approved" {
			body, _ := json.Marshal(row)
			if err = json.Unmarshal(body, &a); err != nil {
				return a, err
			}
		}
	}
	if a.ScopeSHA == "" {
		return a, fmt.Errorf("not an MVP run")
	}
	return ApplyScopeDrops(a, rows)
}

func dropBoundary(record ledger.Object, root string) error {
	if os.Getenv("CODE_FORGE_RUN_ID") != "" {
		return fmt.Errorf("scope:drop is owner-only; a delegate cannot drop scope")
	}
	if record.Get("status") != "active" {
		return fmt.Errorf("run is not active")
	}
	ws, err := filepath.EvalSymlinks(text(record.Get("workspace")))
	actual, e := filepath.EvalSymlinks(root)
	if err != nil || e != nil || ws != actual {
		return fmt.Errorf("run workspace differs from this project")
	}
	return nil
}

// PrepareDrop previews a cut from signed state and checks both output paths.
func PrepareDrop(home, run, root string, ids []string, reason string) (DropPlan, error) {
	var p DropPlan
	record, err := state.ReadRun(home, run)
	if err != nil {
		return p, err
	}
	if err = dropBoundary(record, root); err != nil {
		return p, err
	}
	a, err := dropApproval(home, run, record)
	if err != nil {
		return p, err
	}
	if filepath.Ext(a.ScopePath) != ".json" || filepath.IsAbs(a.ScopePath) {
		return p, fmt.Errorf("approved scope must be a project JSON file")
	}
	path := filepath.Join(root, a.ScopePath)
	canonical, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return p, err
	}
	project, err := filepath.EvalSymlinks(root)
	if err != nil {
		return p, err
	}
	rel, err := filepath.Rel(project, canonical)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return p, fmt.Errorf("scope must be inside the project")
	}
	for _, file := range []string{path, strings.TrimSuffix(path, ".json") + ".md"} {
		info, e := os.Lstat(file)
		if e != nil && !os.IsNotExist(e) {
			return p, e
		}
		if e == nil && !info.Mode().IsRegular() {
			return p, fmt.Errorf("scope output must be a regular file: %s", file)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || scopeHash(data) != a.ScopeSHA {
		return p, fmt.Errorf("MVP scope sha mismatch; owner must review changed scope")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Dropped by owner"
	}
	next, dropped, err := dropScope(a.Scope, ids, reason)
	if err != nil {
		return p, err
	}
	body, err := next.JSON()
	if err != nil {
		return p, err
	}
	p.Approval = a
	p.Revision = ScopeDrop{PreviousScopeSHA: a.ScopeSHA, ScopeSHA: scopeHash(body), Scope: next, Dropped: dropped, Reason: reason}
	return p, nil
}

// Drop serializes confirmation revalidation, artifacts, signed evidence and queue.
func Drop(home, run, root string, ids []string, reason, expectedSHA string, now time.Time, ownerTerminal func() bool) error {
	return state.UpdateRun(home, run, func(record *ledger.Object) error {
		if !ownerTerminal() {
			return fmt.Errorf("owner drop requires a terminal; terminal disconnected")
		}
		p, err := PrepareDrop(home, run, root, ids, reason)
		if err != nil {
			return err
		}
		if p.Approval.ScopeSHA != expectedSHA {
			return fmt.Errorf("scope changed since confirmation; nothing was written")
		}
		path := filepath.Join(root, p.Approval.ScopePath)
		md := strings.TrimSuffix(path, ".json") + ".md"
		oldJSON, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		oldMD, readErr := os.ReadFile(md)
		if readErr != nil && !os.IsNotExist(readErr) {
			return readErr
		}
		rollback := func() error {
			e := restoreDropFile(path, oldJSON)
			if os.IsNotExist(readErr) {
				if removeErr := os.Remove(md); removeErr != nil && !os.IsNotExist(removeErr) {
					return errors.Join(e, removeErr)
				}
				return e
			}
			return errors.Join(e, restoreDropFile(md, oldMD))
		}
		if err = WriteScope(md, p.Revision.Scope); err != nil {
			return errors.Join(err, rollback())
		}
		body, _ := json.Marshal(p.Revision)
		row, _ := ledger.ParseObject(body)
		row.Set("event", "mvp.scope_drop")
		row.Set("scope_path", p.Approval.ScopePath)
		row.Set("ts", now.UTC().Format("2006-01-02T15:04:05.000Z"))
		dropped := map[string]bool{}
		for _, id := range p.Revision.Dropped {
			dropped[id] = true
		}
		grant, ok := record.Get("autopilot").(ledger.Object)
		if ok {
			planned := []any{}
			for _, id := range autopilot.Planned(*record, grant) {
				if !dropped[id] {
					planned = append(planned, id)
				}
			}
			row.Set("grant_id", grant.Get("grant_id"))
			row.Set("planned_blocks", planned)
			if len(planned) > 0 {
				grant.Set("planned_blocks", planned)
				record.Set("autopilot", grant)
			} else {
				record.Delete("autopilot")
			}
		}
		found, _ := record.Get("found").([]any)
		for _, item := range found {
			if f, ok := item.(ledger.Object); ok && dropped[text(f.Get("block"))] && f.Get("state") == "queued" {
				f.Set("state", "out")
			}
		}
		if _, err = state.WriteSigned(home, run, row); err != nil {
			return errors.Join(err, rollback())
		}
		record.Set("mvp_scope", approvalObject(Approval{ScopePath: p.Approval.ScopePath, ScopeSHA: p.Revision.ScopeSHA, StartedAt: p.Approval.StartedAt, Target: p.Approval.Target, Scope: p.Revision.Scope}))
		return nil
	})
}

// Restore by rename so rollback cannot follow a substituted output symlink.
func restoreDropFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mvp-drop-restore-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	err = errors.Join(writeErr, f.Close())
	if err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), 0644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
