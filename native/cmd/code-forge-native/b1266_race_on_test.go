//go:build race

package main

import "time"

// B1266 staged-ledger clause: CI's race detector measured about 2s; allow 5s.
const b1266StagedLedgerWallBound = 5 * time.Second
