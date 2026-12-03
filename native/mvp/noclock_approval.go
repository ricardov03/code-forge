package mvp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/archdoc"
	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// PrepareNoClock applies the same owner-only prerequisites as scope approval.
// The CLI supplies parsed full-plan blocks; the confirmation binds their exact hash.
func PrepareNoClock(home, run, root, planPath string, blocks []Block, now time.Time) (Approval, NoClockPlan, error) {
	var a Approval
	var p NoClockPlan
	record, err := state.ReadRun(home, run)
	if err != nil {
		return a, p, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return a, p, err
	}
	if err = approvalBoundary(record, root, now); err != nil {
		return a, p, err
	}
	if !filepath.IsAbs(planPath) {
		planPath = filepath.Join(root, planPath)
	}
	planPath, err = filepath.EvalSymlinks(planPath)
	if err != nil {
		return a, p, err
	}
	rel, err := filepath.Rel(root, planPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return a, p, fmt.Errorf("plan must be inside the project")
	}
	data, err := os.ReadFile(planPath)
	if err != nil {
		return a, p, err
	}
	sha := scopeHash(data)
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return a, p, err
	}
	var previous map[string]any
	for _, r := range rows {
		if r["event"] == "mvp.approved" {
			if r["no_clock"] != true {
				return a, p, fmt.Errorf("MVP scope already approved")
			}
			previous = r
		}
	}
	for _, skill := range []string{"plan", "harden"} {
		approved := false
		for _, r := range rows {
			if r["event"] == "outcome.recorded" && r["skill"] == skill && r["step"] == sha {
				approved = r["status"] == "approved"
			}
		}
		if !approved {
			return a, p, fmt.Errorf("%s approval missing for plan sha %s", skill, sha)
		}
	}
	cfg, ok := Config(record)
	if !ok {
		c := obj(record.Get("config"))
		cfg = obj(obj(c.Get("snapshots")).Get(text(c.Get("hash"))))
	}
	arch := text(obj(cfg.Get("architecture")).Get("file"))
	if arch == "" {
		arch = archdoc.DefaultFile
	}
	if !filepath.IsAbs(arch) {
		arch = filepath.Join(root, arch)
	}
	if _, err = archdoc.Read(arch); err != nil {
		return a, p, fmt.Errorf("architecture: %w", err)
	}
	report := design.Check(filepath.Join(root, "design"))
	outcome, err := os.ReadFile(filepath.Join(root, "design/outcome.json"))
	approved := false
	for _, r := range rows {
		if r["event"] == "outcome.recorded" && r["skill"] == "design" && r["sha256"] == scopeHash(outcome) {
			approved = r["status"] == "approved"
		}
	}
	if err != nil || !report.AllApproved || !approved {
		return a, p, fmt.Errorf("design approval missing or stale")
	}
	coders := 1
	if n, ok := obj(cfg.Get("caps")).Get("coders").(float64); ok && n >= 1 {
		coders = int(n)
	}
	scope, modules, err := WholePlan(blocks, CutOptions{Plan: filepath.ToSlash(rel), PlanSHA: sha, DesignSHA: report.InputHash, Coders: coders})
	if err != nil {
		return a, p, err
	}
	a = Approval{ScopePath: ".code-forge/mvp/no-clock-scope.json", StartedAt: now.UTC().Format("2006-01-02T15:04:05.000Z"), Scope: scope}
	raw, _ := scope.JSON()
	a.ScopeSHA = scopeHash(raw)
	p = NoClockPlan{ScopeSHA: a.ScopeSHA, Modules: modules}
	if previous != nil {
		if previous["scope_sha"] != a.ScopeSHA {
			return a, p, fmt.Errorf("MVP scope already approved with different content")
		}
		started, ok := previous["started_at"].(string)
		if !ok {
			return a, p, fmt.Errorf("invalid signed no-clock start")
		}
		a.StartedAt = started
	}
	return a, p, nil
}

// StartNoClock revalidates the preview under the run lock. There is no target.
func StartNoClock(home, run, root, planPath string, blocks []Block, expected string, now time.Time) error {
	return state.UpdateRun(home, run, func(record *ledger.Object) error {
		a, p, err := PrepareNoClock(home, run, root, planPath, blocks, now)
		if err != nil {
			return err
		}
		if a.ScopeSHA != expected {
			return fmt.Errorf("plan or design changed since confirmation")
		}
		path := filepath.Join(root, a.ScopePath)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		canonical, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return err
		}
		canonicalRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(canonicalRoot, canonical)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("scope directory must be inside the project")
		}
		raw, _ := a.Scope.JSON()
		info, statErr := os.Lstat(path)
		if statErr == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("scope must be a regular file")
			}
			current, e := os.ReadFile(path)
			if e != nil || scopeHash(current) != a.ScopeSHA {
				return fmt.Errorf("existing no-clock scope differs from approval")
			}
		} else if os.IsNotExist(statErr) {
			f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if e != nil {
				return e
			}
			_, e = f.Write(raw)
			closeErr := f.Close()
			if e != nil || closeErr != nil {
				_ = os.Remove(path)
				if e != nil {
					return e
				}
				return closeErr
			}
		} else {
			return statErr
		}
		rows, err := SignedRows(home, run, *record)
		if err != nil {
			return err
		}
		signed := false
		for _, r := range rows {
			if r["event"] == "mvp.approved" && r["scope_sha"] == a.ScopeSHA && r["no_clock"] == true {
				signed = true
			}
		}
		if !signed {
			row := approvalObject(a)
			row.Set("event", "mvp.approved")
			row.Set("no_clock", true)
			row.Set("modules", noClockObject(p).Get("modules"))
			row.Set("ts", a.StartedAt)
			if _, err = state.WriteSigned(home, run, row); err != nil {
				return err
			}
		}
		record.Set("mvp_approval", approvalObject(a))
		record.Set("mvp_no_clock", noClockObject(p))
		return nil
	})
}
