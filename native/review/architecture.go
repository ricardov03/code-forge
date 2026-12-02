package review

import (
	"context"
	"strings"

	"github.com/ricardov03/code-forge/native/gates"
)

func architectureBeforeReview(in Input) (string, error) {
	configured, _ := in.Cfg["gates"].(map[string]any)
	names := gates.HardNames(configured)
	if len(names) == 0 || in.skipHardChecks {
		return in.RulesDigest, nil
	}
	if _, err := gates.RunHard(context.Background(), in.RepoRoot, configured); err != nil {
		return "", &PacketError{Code: "hard-gate", Message: err.Error()}
	}
	return "## architecture machine checks\nhard checks passed: " + strings.Join(names, ", ") + "\n" + in.RulesDigest, nil
}
