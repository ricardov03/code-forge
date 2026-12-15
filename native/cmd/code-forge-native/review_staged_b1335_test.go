package main

import (
	"testing"

	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1335LegacyStaleApprovalDoesNotSkipHook(t *testing.T) {
	for _, mode := range []string{"legacy", "no-block", "cache-legacy", "cache-normal", "open", "resolved", "none", "other-run", "other-block", "other-file", "other-round", "fresh-approval"} {
		t.Run(mode, func(t *testing.T) {
			f := b1235Setup(t)
			key := f.key(t, b1235Run)
			const file, content = "src/a.txt", "hello\nAPPROVED-IN-BLOCK\nthree\n"
			f.stage(t, file, content)
			approval := f.row(t, key, "review.approved", file, content, map[string]any{"round": float64(1)})
			// Stale rows need no content hash: their identity is the review round.
			stale := map[string]any{"event": "review.stale_finding", "run": b1235Run, "block": "B1", "file": file, "round": float64(1)}
			switch mode {
			case "no-block":
				delete(stale, "block")
			case "open", "resolved":
				stale["outcome"] = mode
			case "other-run":
				stale["run"] = "r-other"
			case "other-block":
				stale["block"] = "B2"
			case "other-file":
				stale["file"] = "src/b.txt"
			case "other-round":
				stale["round"] = float64(2)
			}
			rows := []map[string]any{approval}
			if mode != "none" && mode != "cache-normal" {
				rows = append(rows, stale)
			}
			if mode == "cache-legacy" || mode == "cache-normal" {
				// Only the cache row has the context needed by this hook invocation.
				source := b1235Row(t, key, "review.approved", file, content, map[string]any{"round": float64(1)})
				rows = rows[1:]
				rows = append(rows, f.row(t, key, "review.approved", file, content, map[string]any{"block": "B2", "source": "cache", "from": source}))
			}
			if mode == "fresh-approval" {
				rows = append(rows, f.row(t, key, "review.approved", file, content, map[string]any{"round": float64(2)}))
			}
			// Persist signed stale evidence as a real project ledger row.
			for i, row := range rows {
				if row["event"] == "review.stale_finding" {
					signed, err := sign.SignRow(row, key)
					if err != nil {
						t.Fatal(err)
					}
					rows[i] = signed
				}
			}
			f.writeLedger(t, "rvb553", rows...)
			skips := f.stagedJSON(t)
			want := 1
			if mode == "legacy" || mode == "no-block" || mode == "cache-legacy" {
				want = 0
			}
			if len(skips) != want {
				t.Fatalf("proven_skipped=%v, want %d entries", skips, want)
			}
			if want == 1 && (skips[0].File != file || skips[0].SHA256 != b1235Sha(content)) {
				t.Fatalf("wrong skip: %+v", skips[0])
			}
			calls := f.callPackets(t)
			if len(calls) != 1-want {
				t.Fatalf("reviewer calls=%d, want %d", len(calls), 1-want)
			}
		})
	}
}
