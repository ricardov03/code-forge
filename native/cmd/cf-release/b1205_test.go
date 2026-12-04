package main

// B1205: the marketing site shows no money (owner 2026-12-04), so site-data's proof carries no
// spend total and no per-run or per-block usd, even when the ledger holds costs. Counts and times stay.

import (
	"regexp"
	"strings"
	"testing"
)

func b1205Keys(v any, path string, found *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if k == "spend" || k == "usd" || strings.Contains(strings.ToLower(k), "usd") || strings.Contains(strings.ToLower(k), "cost") {
				*found = append(*found, path+"."+k)
			}
			b1205Keys(val, path+"."+k, found)
		}
	case []any:
		for _, val := range x {
			b1205Keys(val, path+"[]", found)
		}
	}
}

func TestB1205SiteDataProofHasNoMoney(t *testing.T) {
	var rows []string
	rows = append(rows, b784Run("r-night", "2026-10-20T05:00:00Z", "2026-10-20T06:00:00Z", []string{"B1", "B2", "B3"}, "11.92054")...)
	rows = append(rows, b784Run("r-one", "2026-11-04T10:00:00Z", "2026-11-04T10:13:19.900Z", []string{"B4"}, "1.72")...)
	rows = append(rows,
		`{"event":"dispatch","run":"r-stop","block":"B9","ts":"2026-11-05T00:00:00Z"}`,
		`{"event":"session","run":"r-stop","block":"B9","usd":3.29284,"tokens_in":1000,"tokens_out":500,"ts":"2026-11-05T00:01:00Z"}`,
		`{"event":"block.stop","run":"r-stop","block":"B9","ts":"2026-11-05T00:39:11Z"}`,
		`{"event":"session","run":"r-stop","cost_usd":2.5,"ts":"2026-11-05T00:40:00Z"}`,
	)
	proof, text := b784Proof(t, rows...)

	var found []string
	b1205Keys(proof, "proof", &found)
	if len(found) > 0 {
		t.Errorf("proof holds money keys %v", found)
	}
	proofText := text[strings.Index(text, "\"proof\""):]
	if m := regexp.MustCompile(`\$\s*\d|"(spend|usd)"`).FindString(proofText); m != "" {
		t.Errorf("proof JSON holds money %q:\n%s", m, proofText)
	}

	// Counts and times stay.
	if proof["runs"] != 3.0 || proof["blocks"] != 4.0 {
		t.Errorf("runs %v blocks %v, want 3 and 4", proof["runs"], proof["blocks"])
	}
	night, _ := proof["overnight"].(map[string]any)
	if night == nil || night["run"] != "r-night" || night["wall_ms"] != 3600000.0 || night["wall"] != "1h 0m 0s" ||
		night["closed"] != 3.0 || night["stopped"] != 0.0 {
		t.Errorf("overnight %v", proof["overnight"])
	}
	single, _ := proof["single"].(map[string]any)
	if single == nil || single["run"] != "r-one" || single["wall"] != "13m 19s" || single["closed"] != 1.0 {
		t.Errorf("single %v", proof["single"])
	}
	stopped, _ := proof["stopped"].(map[string]any)
	if stopped == nil || stopped["run"] != "r-stop" || stopped["block"] != "B9" || stopped["wall"] != "39m 11s" {
		t.Errorf("stopped %v", proof["stopped"])
	}
}
