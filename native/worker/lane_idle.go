package worker

import "github.com/ricardov03/code-forge/native/ledger"

// LaneCompleted is positive evidence that the last block has closed or stopped.
// Empty runs and unreadable/unknown block states are not evidence that a coder
// has left: a coder can still be preparing the first block outside this process.
func LaneCompleted(record ledger.Object) bool {
	blocks, ok := record.Get("blocks").(ledger.Object)
	if !ok || len(blocks) == 0 {
		return false
	}
	for _, field := range blocks {
		block, ok := field.Value.(ledger.Object)
		if !ok {
			return false
		}
		switch block.Get("status") {
		case "closed", "stopped":
		default:
			return false
		}
	}
	return true
}

// NewLaneIdle uses the existing activity clock, signed exit row and Worker.Stop
// lifecycle (which stops the worker's internal serve). A closed lane is the
// authoritative completion signal; no external coder PID guesses are needed.
func NewLaneIdle(runner *TicketRunner) *Idle {
	return &Idle{
		RepoRoot: runner.RepoRoot,
		Activity: ActivityDeps{Trees: map[string]string{}, ReadRows: runner.LedgerRows},
		Hours: func() (float64, error) {
			cfg, bad, err := runner.ConfigInForce()
			if err != nil || bad {
				return 0, nil
			}
			if cfg == nil {
				cfg = runner.Cfg
			}
			record, err := runner.RunRecord()
			if err != nil {
				return 0, err
			}
			if !LaneCompleted(record) {
				return 0, nil
			}
			return IdleExitMinutes(cfg) / 60, nil
		},
		Record: runner.RunRecord, Row: runner.Ledger, Identity: runner.Worker,
	}
}
