package mvp

import (
	"regexp"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// SpeedKind reuses trivialCheck's guarded lane. Automatic selection applies
// only to a rules-picked MVP level; an explicit higher level is never lowered.
// The existing live audit stop, named-test and risk checks still run at open.
func SpeedKind(record ledger.Object, files []string, lines int64, kind, level string, automatic bool, clauses []any) (string, string) {
	cfg, active := Config(record)
	if !active {
		return kind, level
	}
	selected, _ := Select(record, files, lines, "code", "L0")
	if selected != "light" || len(files) > 2 || lines > 40 || lines < 1 {
		return kind, level
	}
	if kind != "" && kind != "trivial" {
		return kind, level
	}
	if !automatic && !(kind == "trivial" && level == "L0") {
		return kind, level
	}
	if obj(cfg.Get("trivial")).Get("enabled") == false {
		return kind, level
	}
	tests := map[string]bool{}
	for _, raw := range clauses {
		c := obj(raw)
		clause, _ := c.Get("clause").(string)
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(clause)), "regression:") {
			continue
		}
		names, _ := c.Get("tests").([]any)
		for _, rawName := range names {
			name, ok := rawName.(string)
			if !ok || !regexp.MustCompile(`^Test[A-Za-z0-9_]+$`).MatchString(name) {
				return kind, level
			}
			tests[name] = true
		}
	}
	if len(tests) != 1 {
		return kind, level
	}
	return "trivial", "L0"
}

// ReviewConfig keeps the speed and security policy frozen while allowing
// unrelated runtime/provider configuration to reload. The fix-loop and worker
// consume their existing switches, including the refuter and frozen-diff path.
func ReviewConfig(record ledger.Object, current map[string]any) map[string]any {
	cfg, active := Config(record)
	if !active {
		return current
	}
	data, _ := ledger.Stringify(cfg, false)
	plain, _ := ledger.ParseRow(data)
	frozen, _ := plain.(map[string]any)
	out := map[string]any{}
	for k, v := range current {
		out[k] = v
	}
	for _, k := range []string{"proof", "review", "light", "trivial", "escalation", "thresholds", "gates"} {
		if v, ok := frozen[k]; ok {
			out[k] = v
		} else {
			delete(out, k)
		}
	}
	r, _ := out["review"].(map[string]any)
	if r == nil {
		r = map[string]any{}
	}
	// Existing max_rounds_low_risk accepts larger values for normal runs; MVP
	// opts into the owner-selected maximum of two, preserving a stricter cap.
	n, ok := r["max_rounds_low_risk"].(float64)
	if !ok || n > 2 || n < 1 {
		r["max_rounds_low_risk"] = float64(2)
	}
	out["review"] = r
	return out
}
