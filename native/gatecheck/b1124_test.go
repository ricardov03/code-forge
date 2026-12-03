package gatecheck

import (
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/sign"
)

// The companion TestB1124SkippedGate in cmd/code-forge-native tests the
// close execution check. Evaluate checks proof coverage, not gate execution.
func TestB1124UniformProof(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	for _, block := range []string{"B1063", "B1064", "B1065"} {
		for _, state := range []string{"invalid", "guard", "missing", "proven", "mislabeled"} {
			t.Run(block+"/"+state, func(t *testing.T) {
				file := "pkg/value_test.go"
				raw := Row{"run": "r1", "block": block, "event": "proof", "step": "red-green", "test": file, "runner": "go", "mechanism": "revert", "red": "RED_INVALID", "red_kind": "compile", "green": nil, "proven": false, "covers": []any{file}}
				if state == "guard" {
					raw["red"], raw["red_kind"], raw["green"] = "GUARD", "none", "GREEN"
				}
				if state == "proven" || state == "mislabeled" {
					raw["red"], raw["red_kind"], raw["green"], raw["proven"] = "RED", "assertion", "GREEN", true
				}
				if state == "mislabeled" {
					raw["test"] = "pkg/other_test.go"
				}
				row, err := sign.SignRow(raw, key)
				if err != nil {
					t.Fatal(err)
				}
				rows := []Row{row}
				if state == "missing" {
					rows = nil
				}
				if block == "B1063" {
					rows = append(rows, Row{"run": "r1", "block": block, "event": "session", "file": file})
				}
				result := Evaluate(Input{Run: "r1", Block: block, ProofFiles: []File{{File: file, Hash: "tip"}}, Rows: rows, Key: key})
				want := state != "proven"
				if result.Unknown || (len(result.Blockers) > 0) != want || want && (len(result.Blockers) != 1 || result.Blockers[0].Code != "unproven") {
					t.Fatalf("same proof state must have same verdict: %+v", result)
				}
			})
		}
	}
	// Ordinary telemetry must not upgrade a low-tier source to high tier.
	result := Evaluate(Input{Run: "r1", Block: "B1", ProofFiles: []File{{File: "pkg/value.go", Hash: "tip"}}, Rows: []Row{{"run": "r1", "block": "B1", "event": "session", "file": "pkg/value.go"}}, Key: key})
	if len(result.Blockers) != 0 {
		t.Fatalf("session changed source tier: %+v", result)
	}
}
