package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestB1035BudgetWarningsInBinnacle(t *testing.T) {
	f := newBinnacleFixture(t)
	rows := []string{}
	for _, threshold := range []int{50, 80, 100} {
		rows = append(rows, fmt.Sprintf(`{"ts":"2026-11-01T10:00:00.000Z","event":"budget.warn","run":"r-a","scope":"review","threshold":%d,"spent_usd":%d,"budget_usd":100}`, threshold, threshold))
	}
	writeLedger(t, f, rows...)
	for _, verb := range []string{"log", "binnacle"} {
		code, out, errText := autopilotCall(t, verb, "--run", "r-a")
		if code != 0 || errText != "" {
			t.Fatalf("%s exit=%d stderr=%s", verb, code, errText)
		}
		for _, threshold := range []int{50, 80, 100} {
			needle := fmt.Sprintf("Budget warning: review %d%%", threshold)
			if n := strings.Count(out, needle); n != 1 {
				t.Fatalf("%s: %s appears %d times:\n%s", verb, needle, n, out)
			}
		}
	}
}
