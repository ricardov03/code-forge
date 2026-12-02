package main

import (
	"github.com/ricardov03/code-forge/native/config"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1045ConfigFixKeepsLowRiskRounds(t *testing.T) {
	old := strings.Replace(b791Old, "review:\n", "review:\n  max_rounds_low_risk: 1 # current\n", 1)
	_, repo := smallProject(t, old)
	file := filepath.Join(repo, ".code-forge.yml")
	checkSmallCases(t, []smallCase{{[]string{"config", "fix"}, 0, b791Fix + file + ": fixed (1 rule); run code-forge validate to check it\n", ""}, {[]string{"config", "fix"}, 0, file + ": config ok\n", ""}})
	b791Unchanged(t, file, strings.Replace(old, "    invariants: scripts/inv.sh # old\n", "", 1))
	for _, v := range []float64{0, 1.5} {
		issues := config.SchemaIssues(map[string]any{"version": 1.0, "review": map[string]any{"max_rounds_low_risk": v}}, "")
		if len(issues) == 0 {
			t.Fatalf("accepted invalid cap %v", v)
		}
	}
}

func TestB1045InitLowRiskRounds(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, v := range []string{"", "version: 1\nreview:\n  max_rounds_low_risk: 1\n"} {
		var setup func(string)
		if v != "" {
			setup = b527Files(map[string]string{".code-forge.yml": v})
		}
		side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, setup)
		want := "max_rounds_low_risk: 2"
		if v != "" {
			want = "max_rounds_low_risk: 1"
		}
		if side.code != 0 || !strings.Contains(b939Config(t, side), want) {
			t.Fatalf("init exit=%d config=%s err=%s", side.code, b939Config(t, side), side.stderr)
		}
	}
}
