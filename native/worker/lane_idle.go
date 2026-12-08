package worker

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testslot"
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

// MaxIdleHours caps ticket inactivity even when a coder block remains open.
func MaxIdleHours(cfg map[string]any) float64 {
	w, _ := cfg["worker"].(map[string]any)
	if h, ok := w["max_idle_hours"].(float64); ok && h >= 0 && !math.IsNaN(h) && !math.IsInf(h, 0) {
		return h
	}
	return 24
}

// ReviewOnly requires positive review-flow markers on every unfinished block.
// Unknown states and malformed blocks are conservatively treated as coder work.
func ReviewOnly(record ledger.Object) bool {
	if laneNeverStarted(record) {
		return true
	}
	blocks, ok := record.Get("blocks").(ledger.Object)
	if !ok {
		return false
	}
	for _, f := range blocks {
		b, ok := f.Value.(ledger.Object)
		if !ok {
			return false
		}
		switch b.Get("status") {
		case "closed", "stopped":
			continue
		case "open":
			if b.Get("review_only") == true {
				continue
			}
		}
		return false
	}
	return true
}

// OwnerDead compares a precise kernel start token when supplied; older launchers
// use the existing ps start string. An unreadable identity is never proof of death.
func OwnerDead(env map[string]string) bool {
	pid, err := strconv.Atoi(env["CODE_FORGE_OWNER_PID"])
	if err != nil || pid <= 1 {
		return false
	}
	start, gone := testslot.ProcessStart(pid)
	if gone {
		return true
	}
	if token := env["CODE_FORGE_OWNER_TOKEN"]; token != "" {
		return start != "" && start != token
	}
	if recorded := env["CODE_FORGE_OWNER_START_TIME"]; recorded != "" && recorded != "unknown" {
		actual := filelock.ProcessStartTime(pid)
		return actual != nil && *actual != recorded
	}
	return false
}

// LaneLifetime is checked by the pool's existing tick, separately from the
// completed-lane minute clock. It never consumes that clock's activity flag.
type LaneLifetime struct {
	Owner                                   map[string]string
	Grace                                   time.Duration
	lastCheck, deadSince, started, capCheck time.Time
}

func NewLaneLifetime() *LaneLifetime {
	grace := 2 * time.Minute
	if d, err := time.ParseDuration(os.Getenv("CODE_FORGE_OWNER_GRACE")); err == nil && d > 0 {
		grace = d
	}
	return &LaneLifetime{Owner: map[string]string{
		"CODE_FORGE_OWNER_PID":        os.Getenv("CODE_FORGE_OWNER_PID"),
		"CODE_FORGE_OWNER_START_TIME": os.Getenv("CODE_FORGE_OWNER_START_TIME"),
		"CODE_FORGE_OWNER_TOKEN":      os.Getenv("CODE_FORGE_OWNER_TOKEN"),
	}, Grace: grace}
}

func (c *LaneLifetime) Check(l *Loop) {
	now := l.now()
	if !c.lastCheck.IsZero() && now.Sub(c.lastCheck) < 250*time.Millisecond {
		return
	}
	c.lastCheck = now
	if c.started.IsZero() {
		c.started = now
	}
	if l.Worker.Stopping() {
		return
	}
	// Pending includes running tickets until their done marker is published.
	pending := len(l.Pool.Active()) != 0
	for _, id := range Pending(l.Runner.RepoRoot) {
		if !l.Pool.Poisoned(id) {
			pending = true
		}
	}
	if pending {
		c.deadSince = time.Time{}
		return
	}
	record, err := l.Runner.RunRecord()
	if err != nil {
		return
	}
	if OwnerDead(c.Owner) && ReviewOnly(record) {
		if c.deadSince.IsZero() {
			c.deadSince = now
		}
		if now.Sub(c.deadSince) >= c.Grace {
			l.StopWith("owner-dead", "review owner died; no pending or running ticket after grace")
			return
		}
	} else {
		c.deadSince = time.Time{}
	}
	if !c.capCheck.IsZero() && now.Sub(c.capCheck) < time.Minute {
		return
	}
	c.capCheck = now
	cfg, bad, err := l.Runner.ConfigInForce()
	if err != nil || bad {
		return
	}
	if cfg == nil {
		cfg = l.Runner.Cfg
	}
	hours := MaxIdleHours(cfg)
	if hours == 0 {
		return
	}
	latest, ok := parseTime(record.Get("started_at"))
	if !ok {
		return
	}
	latest = math.Max(latest, msOf(c.started))
	rows, err := l.Runner.LedgerRows()
	if err != nil {
		return
	}
	for _, raw := range rows {
		r, ok := raw.(map[string]any)
		if !ok || r["run"] != l.Runner.RunID || r["ticket"] == nil {
			continue
		}
		at, valid := parseTime(r["ts"])
		if !valid {
			return
		}
		latest = math.Max(latest, at)
	}
	if at := l.Pool.LastActivityAt(); !at.IsZero() {
		latest = math.Max(latest, msOf(at))
	}
	if msOf(now)-latest >= hours*3600000 {
		l.StopWith("max-idle", "ticket inactivity exceeded worker.max_idle_hours")
	}
}
