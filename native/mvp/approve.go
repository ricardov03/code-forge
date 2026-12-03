package mvp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/archdoc"
	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

// Approval is the immutable scope and clock snapshot, separate from the grant.
type Approval struct {
	ScopePath string `json:"scope_path"`
	ScopeSHA  string `json:"scope_sha"`
	StartedAt string `json:"started_at"`
	Target    string `json:"target"`
	Scope     Scope  `json:"scope"`
}

func scopeHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// SignedRows reads only this project's ledger and verifies this run's evidence.
func SignedRows(home, run string, record ledger.Object) ([]map[string]any, error) {
	keyFile := filepath.Join(home, ".code-forge/runs", run+".key")
	info, err := os.Stat(keyFile)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("run signer key must have mode 600")
	}
	key, err := os.ReadFile(keyFile)
	if err == nil && len(key) != 32 {
		return nil, fmt.Errorf("run signer key must have 32 bytes")
	}
	if err != nil {
		return nil, err
	}
	project, _ := record.Get("project").(string)
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), project)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, v := range rows {
		r, ok := v.(map[string]any)
		if !ok || r["run"] != run {
			continue
		}
		valid, e := sign.VerifyRow(r, key)
		if e == nil && valid.OK {
			out = append(out, r)
		}
	}
	return out, nil
}

func approvalBoundary(record ledger.Object, root string, now time.Time) error {
	if record.Get("status") != "active" {
		return fmt.Errorf("run is not active")
	}
	ws, _ := record.Get("workspace").(string)
	ws, err := filepath.EvalSymlinks(ws)
	canonical, e := filepath.EvalSymlinks(root)
	if err != nil || e != nil || ws != canonical {
		return fmt.Errorf("run workspace differs from this project")
	}
	if value := record.Get("autopilot"); value != nil {
		g, ok := value.(ledger.Object)
		if !ok {
			return fmt.Errorf("cannot verify mvp:approve grant boundary")
		}
		status, e := autopilot.GrantStateNode(g, now)
		if e != nil {
			return fmt.Errorf("cannot verify mvp:approve grant boundary: %w", e)
		}
		if status == "active" {
			return fmt.Errorf("mvp:approve is owner-only and refused while an autopilot grant is active")
		}
	}
	if record.Get("mvp_approval") != nil {
		return fmt.Errorf("MVP scope already approved; clock cannot be reset")
	}
	return nil
}

// PrepareApproval checks the same prerequisites again immediately before signing.
// Plan and harden use existing signed outcome records, keyed by plan SHA in step.
func PrepareApproval(home, run, root, path string, now time.Time) (Approval, error) {
	var a Approval
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return a, err
	}
	record, err := state.ReadRun(home, run)
	if err != nil {
		return a, err
	}
	if err = approvalBoundary(record, root, now); err != nil {
		return a, err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return a, err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return a, fmt.Errorf("scope must be inside the project")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return a, err
	}
	if err = json.Unmarshal(data, &a.Scope); err != nil {
		return a, fmt.Errorf("scope JSON: %w", err)
	}
	s := a.Scope
	if s.Version != 1 || s.Hours <= 0 || s.Hours > 8760 || math.IsNaN(s.Hours) || math.IsInf(s.Hours, 0) || s.Coders < 1 || len(s.In) == 0 || s.Plan == "" || filepath.IsAbs(s.Plan) || s.Plan == ".." || strings.HasPrefix(filepath.Clean(s.Plan), ".."+string(filepath.Separator)) {
		return a, fmt.Errorf("invalid version 1 MVP scope")
	}
	seen := map[string]bool{}
	for _, story := range s.In {
		if story.Block == "" || seen[story.Block] || story.EstimateMin <= 0 {
			return a, fmt.Errorf("invalid scope block %q", story.Block)
		}
		seen[story.Block] = true
	}
	plan, err := os.ReadFile(filepath.Join(root, s.Plan))
	if err != nil || scopeHash(plan) != s.PlanSHA {
		return a, fmt.Errorf("plan sha mismatch or missing plan")
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return a, err
	}
	for _, r := range rows {
		if r["event"] == "mvp.approved" {
			return a, fmt.Errorf("MVP scope already approved; clock cannot be reset")
		}
	}
	for _, skill := range []string{"plan", "harden"} {
		approved := false
		for _, r := range rows {
			if r["event"] == "outcome.recorded" && r["skill"] == skill && r["step"] == s.PlanSHA {
				approved = r["status"] == "approved"
			}
		}
		if !approved {
			return a, fmt.Errorf("%s approval missing: record its approved outcome with --step %s", skill, s.PlanSHA)
		}
	}
	file := archdoc.DefaultFile
	cfg, _ := record.Get("config").(ledger.Object)
	snaps, _ := cfg.Get("snapshots").(ledger.Object)
	hash, _ := cfg.Get("hash").(string)
	snap, _ := snaps.Get(hash).(ledger.Object)
	arch, _ := snap.Get("architecture").(ledger.Object)
	if custom, ok := arch.Get("file").(string); ok && custom != "" {
		file = custom
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	if _, err = archdoc.Read(file); err != nil {
		return a, fmt.Errorf("architecture: %w", err)
	}
	report := design.Check(filepath.Join(root, "design"))
	outcome, err := os.ReadFile(filepath.Join(root, "design/outcome.json"))
	approved := false
	for _, r := range rows {
		if r["event"] == "outcome.recorded" && r["skill"] == "design" && r["sha256"] == scopeHash(outcome) {
			approved = r["status"] == "approved"
		}
	}
	if err != nil || !report.AllApproved || report.InputHash != s.DesignSHA || !approved {
		return a, fmt.Errorf("design approval missing or stale; owner must run design approve")
	}
	a.ScopePath = filepath.ToSlash(rel)
	a.ScopeSHA = scopeHash(data)
	a.StartedAt = now.UTC().Format("2006-01-02T15:04:05.000Z")
	a.Target = now.Add(time.Duration(s.Hours * float64(time.Hour))).UTC().Format("2006-01-02T15:04:05.000Z")
	return a, nil
}
func approvalObject(a Approval) ledger.Object {
	data, _ := json.Marshal(a)
	o, _ := ledger.ParseObject(data)
	return o
}

// Approve holds the run lock across revalidation, signed publication and snapshot.
func Approve(home, run, root, path, expectedSHA string, now time.Time) error {
	return state.UpdateRun(home, run, func(record *ledger.Object) error {
		a, err := PrepareApproval(home, run, root, path, now)
		if err != nil {
			return err
		}
		if a.ScopeSHA != expectedSHA {
			return fmt.Errorf("scope sha mismatch since confirmation")
		}
		row := approvalObject(a)
		row.Set("event", "mvp.approved")
		row.Set("ts", a.StartedAt)
		if _, err = state.WriteSigned(home, run, row); err != nil {
			return err
		}
		record.Set("mvp_approval", approvalObject(a))
		return nil
	})
}

// Approved validates both the signed snapshot and the current bytes before MVP dispatch.
func Approved(home, run string, record ledger.Object) (Approval, error) {
	var a Approval
	obj, ok := record.Get("mvp_approval").(ledger.Object)
	if !ok {
		return a, fmt.Errorf("MVP scope approval missing; owner must run mvp approve")
	}
	data, _ := ledger.Stringify(obj, false)
	if err := json.Unmarshal(data, &a); err != nil {
		return a, err
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return a, err
	}
	signed := false
	{
		for _, r := range rows {
			if r["event"] != "mvp.approved" || r["scope_sha"] != a.ScopeSHA || r["started_at"] != a.StartedAt || r["target"] != a.Target {
				continue
			}
			raw, _ := json.Marshal(r["scope"])
			var s Scope
			if json.Unmarshal(raw, &s) == nil {
				b, _ := json.Marshal(s)
				c, _ := json.Marshal(a.Scope)
				signed = string(b) == string(c)
				if signed {
					break
				}
			}
		}
	}
	if !signed {
		return a, fmt.Errorf("MVP approval has no matching signed evidence")
	}
	a, err = ApplyScopeDrops(a, rows)
	if err != nil {
		return a, err
	}
	root, _ := record.Get("workspace").(string)
	if filepath.IsAbs(a.ScopePath) || a.ScopePath == ".." || strings.HasPrefix(filepath.Clean(a.ScopePath), ".."+string(filepath.Separator)) {
		return a, fmt.Errorf("invalid approved scope path")
	}
	current, err := os.ReadFile(filepath.Join(root, a.ScopePath))
	if err != nil || scopeHash(current) != a.ScopeSHA {
		return a, fmt.Errorf("MVP scope sha mismatch; owner must review changed scope")
	}
	return a, nil
}
