package worker

import (
	"os"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/ledger"
)

// LaneCompleted is positive evidence that the last block has closed or stopped.
// Unknown block states are not evidence that a coder has left. A run with no
// blocks uses the separate coder heartbeat contract below.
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
// lifecycle (which stops the worker's internal serve). Completed lanes and
// never-started runs can exit; open or unknown block states stay alive.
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
			if !LaneCompleted(record) && !laneNeverStarted(record) {
				return 0, nil
			}
			return IdleExitMinutes(cfg) / 60, nil
		},
		ActivityAt: func(record ledger.Object) (float64, error) {
			if !laneNeverStarted(record) || runner.RunRootDir == "" {
				return 0, nil
			}
			info, err := os.Stat(filepath.Join(runner.RunRootDir, "coder.heartbeat"))
			if os.IsNotExist(err) {
				return 0, nil
			}
			if err != nil {
				return 0, err
			}
			return msOf(info.ModTime()), nil
		},
		Record: runner.RunRecord, Row: runner.Ledger, Identity: runner.Worker,
	}
}

// An absent or empty block map means no block has opened; malformed maps do not.
func laneNeverStarted(record ledger.Object) bool {
	if record.Get("blocks") == nil {
		return true
	}
	blocks, ok := record.Get("blocks").(ledger.Object)
	return ok && len(blocks) == 0
}
