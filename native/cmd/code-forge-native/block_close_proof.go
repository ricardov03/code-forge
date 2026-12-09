package main

import (
	"strings"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

// gatecheck.File and Row are defined in native/gatecheck/gate.go.
// The caller supplies its owned file set, including tests under directory ownership.
func closeOwnsGoTests(entry ledger.Object, files []gatecheck.File) bool {
	for _, key := range []string{"owned_files", "test_files"} {
		list, _ := entry.Get(key).([]any)
		for _, value := range list {
			if strings.HasSuffix(blockString(value), "_test.go") {
				return true
			}
		}
	}
	for _, file := range files {
		if file.Hash != gitx.DeletedHash && strings.HasSuffix(file.File, "_test.go") {
			return true
		}
	}
	return false
}

func closeRanTestGate(row gatecheck.Row) bool {
	results, _ := row["results"].([]any)
	for _, value := range results {
		result, _ := value.(map[string]any)
		// Older summaries may omit skipped for a step that ran. A test
		// summary must be present and passing, and explicitly skipped steps
		// cannot satisfy a block that owns tests.
		if result["gate"] == "test" && result["ok"] == true && result["skipped"] != true {
			return true
		}
	}
	return false
}

// Surface the signed historical input when a test-only block closes.
func closeRedBaseProofs(run, block string, rows []gatecheck.Row, key []byte) []any {
	var proofs []any
	for _, row := range rows {
		if row["run"] == run && row["block"] == block && row["event"] == "proof" && row["step"] == "red-green" && row["mechanism"] == "red-base" && row["proven"] == true && row["red"] == "RED" && (row["red_kind"] == "assertion" || row["red_kind"] == "stub") && row["green"] == "GREEN" && gatecheck.Verified(row, key) {
			proofs = append(proofs, ledger.Object{{Key: "test", Value: row["test"]}, {Key: "mechanism", Value: row["mechanism"]}, {Key: "red_base", Value: row["red_base"]}})
		}
	}
	return proofs
}
