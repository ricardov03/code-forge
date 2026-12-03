package gatecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1163RepairCoverage(t *testing.T) {
	const file = "lib/value_test.go"
	key := []byte(strings.Repeat("k", 32))
	for _, name := range []string{"repair", "case", "unsigned", "wrong-run", "not-go", "not-revert", "guard", "invalid-red", "not-green", "unproven", "missing-base", "missing-base-hash", "stale-tip", "missing-names", "other-selection", "source-in-covers"} {
		t.Run(name, func(t *testing.T) {
			raw := Row{"run": "r1", "block": "B1", "event": "proof", "step": "red-green", "test": file, "runner": "go", "mechanism": "revert", "red": "RED", "red_kind": "repair", "green": "GREEN", "proven": true, "covers": []any{file}, "repair_base_sha": "base", "repair_base_test_hash": strings.Repeat("a", 64), "repair_tip_test_hash": "tip", "repair_test_names": []any{"TestValue"}}
			switch name {
			case "case":
				raw["test"] = file + "::TestValue"
			case "wrong-run":
				raw["run"] = "other"
			case "not-go":
				raw["runner"] = "junit"
			case "not-revert":
				raw["mechanism"] = "assertion-deletion"
			case "guard":
				raw["red"] = "GUARD"
			case "invalid-red":
				raw["red"] = "RED_INVALID"
			case "not-green":
				raw["green"] = "NOT_GREEN"
			case "unproven":
				raw["proven"] = false
			case "missing-base":
				delete(raw, "repair_base_sha")
			case "missing-base-hash":
				delete(raw, "repair_base_test_hash")
			case "stale-tip":
				raw["repair_tip_test_hash"] = "old"
			case "missing-names":
				delete(raw, "repair_test_names")
			case "other-selection":
				raw["test"] = "lib/other_test.go"
			case "source-in-covers":
				raw["covers"] = []any{file, "lib/value.go"}
			}
			row, err := sign.SignRow(raw, key)
			if err != nil {
				t.Fatal(err)
			}
			if name == "unsigned" {
				row["mac"] = "invalid"
			}
			result := Evaluate(Input{Run: "r1", Block: "B1", ProofFiles: []File{{File: file, Hash: "tip"}, {File: "lib/value.go", Hash: "source"}}, HighPaths: []any{"lib/value.go"}, Rows: []Row{row}, Key: key})
			accepted := name == "repair" || name == "case"
			if result.Unknown || slices.ContainsFunc(result.Blockers, func(b Blocker) bool { return b.Code == "unproven" && b.File == file }) == accepted {
				t.Fatalf("accepted=%v result=%+v", accepted, result)
			}
			if !slices.ContainsFunc(result.Blockers, func(b Blocker) bool { return b.Code == "unproven" && b.File == "lib/value.go" }) {
				t.Fatalf("repair covered source: %+v", result)
			}
		})
	}
}
