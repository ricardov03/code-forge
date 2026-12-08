//go:build !race

package main

import "time"

// B1266 staged-ledger clause: retain the 1s bound without race instrumentation.
const b1266StagedLedgerWallBound = time.Second
