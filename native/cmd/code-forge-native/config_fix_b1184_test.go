package main

import (
	"strings"
	"testing"
)

// Backfilling a review default must preserve unrelated bytes, as other fixer
// rules do. Explicit limits and an omitted review section are already current.
func TestB1184ReviewSlotFixPreservesLayout(t *testing.T) {
	const clock = "mvp:\n  report_hours: 4\n  at_risk_factor: 1.2\nruntime:\n  max_procs: 0\n"
	for _, tc := range []struct {
		name, before, after string
		rules               int
	}{
		{"missing", "review:\n  close_wait_s: 3 # keep\n", "review:\n  close_wait_s: 3 # keep\n  machine_parallel: 4\n", 1},
		{"explicit", "review:\n  machine_parallel: 1 # retain policy\n", "review:\n  machine_parallel: 1 # retain policy\n", 0},
		{"omitted", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := strings.Split(b791Old, "gates:\n")[0] + "harnesses: [claude] # retain spacing\n"
			before := prefix + tc.before + clock
			want := prefix + tc.after + clock
			got := cfxRun("fixture.yml", before)
			if got.unsafe != "" || got.loadErr != "" || got.after != want || len(got.applied) != tc.rules || len(got.left) != 0 {
				t.Fatalf("fix = %+v; want exact text %q, %d rules", got, want, tc.rules)
			}
			again := cfxRun("fixture.yml", got.after)
			if again.after != want || len(again.applied) != 0 || again.unsafe != "" || again.loadErr != "" || len(again.left) != 0 {
				t.Fatalf("second fix = %+v; want unchanged text %q", again, want)
			}
		})
	}
}
