package main

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"os"
	"strings"
	"testing"
)

func TestB835ProtectedFindingWaivers(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, category := range []string{"auth", "money", "tenant", "migrations"} {
		t.Run(category, func(t *testing.T) {
			f := newB684Fixture(t, b684Setup{config: b684Config(nil), review: b684Approved})
			t.Setenv("HOME", f.home)
			before, _ := os.Getwd()
			if err := os.Chdir(f.repo); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chdir(before) })
			_, err := state.WriteSigned(f.home, f.run, ledger.Object{{Key: "event", Value: "review.result"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "sample.mjs"}, {Key: "open", Value: []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "category", Value: category}, {Key: "severity", Value: "warning"}}}}})
			if err != nil {
				t.Fatal(err)
			}
			rows := strings.Join(f.ledgerLines(), "\n")
			for _, args := range [][]string{
				{"block", "waive", "B1", "F1", "--run", f.run, "--file", "sample.mjs", "--reason", "sample.mjs:1 evidence", "--yes"},
				{"autopilot", "waive", "--run", f.run, "--block", "B1", "--file", "sample.mjs", "--finding", "F1", "--severity", "warning", "--reason", "sample.mjs:1 evidence", "--decision", "d1"},
			} {
				code, out, e := runCaptured(t, args...)
				if code != 1 || !strings.Contains(out+e, "hard gate category "+category) {
					t.Fatalf("%s waived: %d %s %s", category, code, out, e)
				}
				if after := strings.Join(f.ledgerLines(), "\n"); after != rows {
					t.Fatal("protected waiver wrote ledger")
				}
			}
		})
	}
}
