package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB835CloseRequiresCurrentHardMoneyCheck(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newB684Fixture(t, b684Setup{config: b684Config(map[string]any{"gates": map[string]any{"custom": []any{map[string]any{"name": "money-check", "argv": []any{"sh", "-c", "test -f .code-forge/hard-pass"}, "hard": true, "category": "money"}}}}), review: b684Approved})
	t.Setenv("HOME", f.home)
	here, _ := os.Getwd()
	if err := os.Chdir(f.repo); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(here)
	var out, errs bytes.Buffer
	var reason handoverReason
	args := []string{"B1", "--run", f.run, "--transcript", f.transcript}
	code := blockCloseStepWithReason(args, &landStep{stdout: &out, stderr: &errs}, &reason)
	if code != 1 || !strings.Contains(errs.String()+out.String(), "hard gate failed: money-check") {
		t.Fatalf("failing money close %d %s %s", code, out.String(), errs.String())
	}
	r, err := state.ReadRun(f.home, f.run)
	if err != nil {
		t.Fatal(err)
	}
	if r.Get("blocks").(ledger.Object).Get("B1").(ledger.Object).Get("status") != "open" {
		t.Fatal("failed hard gate closed block")
	}
	writeHomeFile(t, filepath.Join(f.repo, ".code-forge/worktrees/B1"), ".code-forge/hard-pass", "ok")
	out.Reset()
	errs.Reset()
	code = blockCloseStepWithReason(args, &landStep{stdout: &out, stderr: &errs}, &reason)
	if code != 0 {
		t.Fatalf("passing money close %d %s %s", code, out.String(), errs.String())
	}
}

func TestB835HardGateCannotBeWaived(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newB684Fixture(t, b684Setup{config: b684Config(map[string]any{"gates": map[string]any{"custom": []any{map[string]any{"name": "money-check", "argv": []any{"true"}, "hard": true, "category": "money"}}}}), review: b684Approved})
	t.Setenv("HOME", f.home)
	here, _ := os.Getwd()
	os.Chdir(f.repo)
	defer os.Chdir(here)
	before := strings.Join(f.ledgerLines(), "\n")
	commands := [][]string{
		{"block", "waive", "B1", "money-check", "--run", f.run, "--file", "sample.mjs", "--reason", "sample.mjs:1", "--yes"},
		{"autopilot", "waive", "--run", f.run, "--block", "B1", "--file", "sample.mjs", "--finding", "money-check", "--severity", "warning", "--reason", "sample.mjs:1", "--decision", "d1"},
	}
	for _, args := range commands {
		code, out, e := runCaptured(t, args...)
		if code != 1 || !strings.Contains(out+e, "hard gate") {
			t.Fatalf("%v: %d %s %s", args, code, out, e)
		}
		if after := strings.Join(f.ledgerLines(), "\n"); after != before {
			t.Fatal("waive wrote ledger")
		}
	}
}
