package review

import (
	"math"
	"strings"
)

// SpeedProtectedPath keeps sensitive code on the ordinary review path even
// when the project has not configured proof.tiers.high.paths.
func SpeedProtectedPath(file string) bool {
	lower := strings.ToLower(strings.ReplaceAll(file, "\\", "/"))
	for _, word := range []string{"auth", "security", "secret", "credential", "crypto", "payment", "billing", "money", "invoice", "wallet", "transaction", "migration", "policy", "policies", "middleware"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// LowRiskInput remeasures every owned path and changed diff. An absent S1
// answer uses the existing conservative rules floor; S1 cannot lower it.
func LowRiskInput(in Input) bool {
	if in.Kind != "light" && in.Kind != "trivial" {
		return false
	}
	if in.Risk != nil && (math.IsNaN(*in.Risk) || math.IsInf(*in.Risk, 0) || *in.Risk < 0 || *in.Risk >= 1) {
		return false
	}
	files := append(append([]string{}, in.OwnedFiles...), in.ChangedFiles...)
	files = append(files, in.File)
	seen := map[string]bool{}
	for _, file := range files {
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true
		if SpeedProtectedPath(file) || RulesRisk(file, 0, 0, in.Cfg) >= 1 {
			return false
		}
		diff, err := ReadFileDiff(in.RepoRoot, file, in.Base)
		if err != nil || RulesRisk(file, diff.PlusCount, diff.MinusCount, in.Cfg) >= 1 {
			return false
		}
	}
	return len(seen) > 0
}

func loopSettingsFor(deps LoopDeps) loopSettings {
	s := settingsFor(deps.Cfg, deps.ExtraRounds)
	if LowRiskInput(deps.Input) {
		s.lowRisk = true
		s.maxRounds = max(1, intOr(section(deps.Cfg, "review")["max_rounds_low_risk"], 2)) + max(0, deps.ExtraRounds)
	}
	return s
}
