package main

import (
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// Run the maintainer script's behavioral fixtures through the repository's
// named Go test gate and signed red/green proof runner.
func TestB1139LedgerVerdicts(t *testing.T) {
	ledgerPythonTest(t, "test_lane_ledger_b1139.py", "TestB1139LaneLedger")
}

func ledgerPythonTest(t *testing.T, file, class string) {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := testexec.Command(t, "python3", filepath.Join(root, "plans/tools/forge/p4", file), class)
	cmd.Env = append(laneChildEnv(), "PYTHONDONTWRITEBYTECODE=1")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ledger fixtures: %v\n%s", err, out)
	}
}
