package main

import "testing"

func TestB1127LedgerExclusions(t *testing.T) {
	ledgerPythonTest(t, "test_lane_ledger_b1127.py", "TestB1127LaneLedger.test_directory_shared_and_lockfile")
}
