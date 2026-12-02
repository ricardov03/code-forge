package blockopen

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/sign"
)

var trivialTestName = regexp.MustCompile(`^Test[A-Za-z0-9_]+$`)

// TrivialCheck never lowers a signal: rules are the floor and any signed S1
// risk above zero or prior attempt requires the ordinary code lane.
func trivialCheck(o Options, record ledger.Object, clauses []any) error {
	refuse := func(why string) error {
		return refusal("trivial-limits", why+"; use --kind code at the next attempt after a trivial dispatch")
	}
	if o.Level != "L0" || o.Attempt != 1 || object(object(record.Get("blocks")).Get(o.ID)) != nil {
		return refuse("trivial requires a fresh L0 attempt")
	}
	if len(unique(o.Owned)) > 2 {
		return refuse("trivial owns at most two exact files")
	}
	cfgState := object(record.Get("config"))
	snapshot := object(object(cfgState.Get("snapshots")).Get(text(cfgState.Get("hash"))))
	cfg := deepPlain(snapshot)
	if err := trivialLiveSwitch(text(record.Get("workspace")), o.Owned); err != nil {
		return err
	}
	// Unit callers without a snapshot get the safe
	// rules baseline, never an implicit S1 override.
	for _, file := range o.Owned {
		if file == "" || regexp.MustCompile(`[*?\[\]]`).MatchString(file) || strings.HasSuffix(file, "/") {
			return refuse("trivial requires exact files")
		}
		if info, err := os.Stat(filepath.Join(text(record.Get("workspace")), file)); err == nil && info.IsDir() {
			return refuse("trivial requires exact files")
		}
		if trivialRiskPath(file, cfg) {
			return refuse("trivial requires risk zero and no path floor")
		}
	}
	high, _ := object(object(object(snapshot.Get("proof")).Get("tiers")).Get("high")).Get("paths").([]any)
	paths := []any{}
	for _, f := range o.Owned {
		paths = append(paths, f)
	}
	for _, h := range high {
		if s, ok := h.(string); ok && owned.OwnsFile(paths, nil, s) {
			return refuse("trivial overlaps a high-tier path")
		}
	}
	n := int64(0)
	switch v := o.Lines.(type) {
	case int64:
		n = v
	case int:
		n = int64(v)
	case float64:
		n = int64(v)
	}
	if n < 1 || n > 40 {
		return refuse("trivial requires a forecast of 1..40 changed lines")
	}
	tests := map[string]bool{}
	for _, c := range clauses {
		ts, _ := object(c).Get("tests").([]any)
		for _, v := range ts {
			s, ok := v.(string)
			if !ok || !trivialTestName.MatchString(s) {
				return refuse("trivial requires a named test")
			}
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(text(object(c).Get("clause")))), "regression:") {
				// Regression names run alongside the single behavior test.
			} else {
				tests[s] = true
			}
		}
	}
	if len(tests) != 1 {
		return refuse("trivial requires one named test")
	}
	rows, err := ledger.ReadAllRows(o.Home+"/.code-forge/ledger", text(record.Get("project")))
	if err != nil {
		return err
	}
	key, err := loadKey(o.Home, o.Run)
	if err != nil {
		return err
	}
	for _, v := range rows {
		r, ok := v.(map[string]any)
		if !ok || r["run"] != o.Run || r["block"] != o.ID {
			continue
		}
		checked, err := sign.VerifyRow(r, key)
		if err != nil || !checked.OK {
			continue
		}
		if r["event"] == "decision" && r["question"] == "risk" {
			if score, ok := r["answer"].(float64); !ok || score != 0 {
				return refuse("S1 risk is not zero")
			}
		}
	}
	return nil
}

func deepPlain(o ledger.Object) map[string]any {
	out := map[string]any{}
	for _, f := range o {
		if child, ok := f.Value.(ledger.Object); ok {
			out[f.Key] = deepPlain(child)
		} else {
			out[f.Key] = f.Value
		}
	}
	return out
}

func int64Number(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

func trivialRiskPath(file string, cfg map[string]any) bool {
	proof, _ := cfg["proof"].(map[string]any)
	tiers, _ := proof["tiers"].(map[string]any)
	high, _ := tiers["high"].(map[string]any)
	paths, _ := high["paths"].([]any)
	lower := strings.ToLower(file)
	return strings.Contains(lower, "migration") || regexp.MustCompile(`polic(y|ies)|middleware`).MatchString(lower) || owned.OwnsFile(paths, nil, file)
}

// Read both this checkout and the main checkout at every open. The project
// switch is deliberately live, so an existing run cannot bypass an audit stop.
func trivialLiveSwitch(workspace string, files []string) error {
	roots := []string{workspace}
	if listed, err := gitx.Run(workspace, "worktree", "list", "--porcelain", "-z"); err == nil {
		first, current, main := "", "", ""
		for _, field := range strings.Split(listed, "\x00") {
			if strings.HasPrefix(field, "worktree ") {
				current = strings.TrimPrefix(field, "worktree ")
				if first == "" {
					first = current
				}
			}
			if field == "branch refs/heads/main" {
				main = current
			}
		}
		if main == "" {
			main = first
		}
		if main != "" && main != workspace {
			roots = append(roots, main)
		}
	}
	for _, root := range roots {
		if _, err := os.Stat(filepath.Join(config.ProjectRootFor(root), config.Filename)); os.IsNotExist(err) {
			continue
		}
		live, err := config.Load(root)
		if err != nil {
			return refusal("trivial-disabled", "cannot read live trivial project switch")
		}
		trivial, mapped := live["trivial"].(map[string]any)
		if _, present := live["trivial"]; present && !mapped {
			return refusal("trivial-disabled", "trivial must be a mapping")
		}
		if value, present := trivial["enabled"]; present {
			if _, ok := value.(bool); !ok {
				return refusal("trivial-disabled", "trivial.enabled must be boolean")
			}
		}
		if trivial["enabled"] == false {
			return refusal("trivial-disabled", "project trivial.enabled is false; a human must re-enable it after audit findings are repaired")
		}
		for _, file := range files {
			if trivialRiskPath(file, live) {
				return refusal("trivial-limits", "a live risk/path floor requires --kind code")
			}
		}
	}
	return nil
}
