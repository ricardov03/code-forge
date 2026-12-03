package mvp

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

const DefaultReportHours = 4.0
const DefaultAtRiskFactor = 1.2

// Clock is advisory delivery state. It never changes a grant or approved scope.
type Clock struct {
	AtRisk                 bool            `json:"at_risk"`
	ProposedDrop           []string        `json:"proposed_drop"`
	Target                 string          `json:"target"`
	StartedAt              string          `json:"started_at"`
	ElapsedHours           float64         `json:"elapsed_hours"`
	RemainingHours         float64         `json:"remaining_hours"`
	RemainingEstimateHours float64         `json:"remaining_estimate_hours"`
	Done                   int             `json:"done"`
	Total                  int             `json:"total"`
	ExpectedDone           float64         `json:"expected_done"`
	BlocksLeft             []string        `json:"blocks_left"`
	Overrun                bool            `json:"overrun"`
	ETA                    string          `json:"eta"`
	Reports                []ledger.Object `json:"reports"`
}

func clockObject(c Clock) ledger.Object {
	data, _ := json.Marshal(c)
	o, _ := ledger.ParseObject(data)
	return o
}
func clockNumber(v any, fallback float64) float64 {
	n, ok := v.(float64)
	if !ok || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return fallback
	}
	return n
}
func clockPolicy(record ledger.Object) (float64, float64) {
	cfg, ok := Config(record)
	if !ok {
		c := obj(record.Get("config"))
		cfg = obj(obj(c.Get("snapshots")).Get(text(c.Get("hash"))))
	}
	m := obj(cfg.Get("mvp"))
	return clockNumber(m.Get("report_hours"), DefaultReportHours), clockNumber(m.Get("at_risk_factor"), DefaultAtRiskFactor)
}

// ClockRows is pure: the caller supplies a fake or real clock and signed history.
// Reports use interval ids, so restarts recover publication even if saving failed.
func ClockRows(record ledger.Object, rows []map[string]any, now time.Time) (Clock, []ledger.Object, error) {
	var c Clock
	var a Approval
	for _, r := range rows {
		if r["event"] == "mvp.approved" {
			var next Approval
			data, _ := json.Marshal(r)
			if err := json.Unmarshal(data, &next); err != nil {
				return c, nil, err
			}
			a = next
		}
	}
	if a.ScopeSHA != "" {
		var err error
		a, err = ApplyScopeDrops(a, rows)
		if err != nil {
			return c, nil, err
		}
	}
	if a.ScopeSHA == "" {
		// A plain --target uses the signed grant's planned list, never its expiry.
		grant := obj(record.Get("autopilot"))
		for _, r := range rows {
			if r["event"] == "autopilot.grant" && r["grant_id"] == grant.Get("grant_id") && r["target"] != nil {
				a.StartedAt, _ = r["ts"].(string)
				a.Target, _ = r["target"].(string)
				a.Scope.Coders = 1
				for _, id := range autopilot.Planned(record, grant) {
					b := obj(obj(record.Get("blocks")).Get(id))
					estimate := clockNumber(b.Get("estimate_min"), 45)
					a.Scope.In = append(a.Scope.In, Story{Block: id, Moscow: "Should", EstimateMin: int(estimate)})
				}
				break
			}
		}
	}
	if a.Target == "" {
		return c, nil, nil
	}
	start, err := time.Parse(time.RFC3339Nano, a.StartedAt)
	if err != nil {
		return c, nil, fmt.Errorf("MVP clock start: %w", err)
	}
	target, err := time.Parse(time.RFC3339Nano, a.Target)
	if err != nil {
		return c, nil, fmt.Errorf("MVP clock target: %w", err)
	}
	if !target.After(start) {
		return c, nil, fmt.Errorf("MVP target must be after clock start")
	}
	interval, factor := clockPolicy(record)
	c.Target = a.Target
	c.StartedAt = a.StartedAt
	c.ElapsedHours = math.Max(0, now.Sub(start).Hours())
	c.RemainingHours = math.Max(0, target.Sub(now).Hours())
	c.Total = len(a.Scope.In)
	c.BlocksLeft = []string{}
	c.ProposedDrop = []string{}
	c.Reports = []ledger.Object{}
	left := []Story{}
	for _, s := range a.Scope.In {
		if autopilot.BlockDone(record, s.Block) {
			c.Done++
		} else {
			left = append(left, s)
			c.BlocksLeft = append(c.BlocksLeft, s.Block)
			c.RemainingEstimateHours += float64(s.EstimateMin) / 60
		}
	}
	c.ExpectedDone = math.Min(float64(c.Total), float64(c.Total)*c.ElapsedHours/target.Sub(start).Hours())
	c.AtRisk = len(left) > 0 && c.RemainingEstimateHours > c.RemainingHours*factor
	c.Overrun = len(left) > 0 && !now.Before(target)
	coders := a.Scope.Coders
	if coders < 1 {
		coders = 1
	}
	c.ETA = now.Add(time.Duration(c.RemainingEstimateHours / float64(coders) * float64(time.Hour))).UTC().Format(time.RFC3339)
	if c.AtRisk {
		rank := func(m string) int {
			switch m {
			case "Could":
				return 0
			case "Should":
				return 1
			default:
				return 2
			}
		}
		sort.SliceStable(left, func(i, j int) bool { return rank(left[i].Moscow) < rank(left[j].Moscow) })
		for _, s := range left {
			if s.Moscow != "Must" {
				c.ProposedDrop = append(c.ProposedDrop, s.Block)
			}
		}
	}
	reports := map[int]bool{}
	overrun := false
	lastRisk := false
	for _, r := range rows {
		if r["target"] != a.Target {
			continue
		}
		switch r["event"] {
		case "mvp.report":
			if n, ok := r["interval"].(float64); ok {
				reports[int(n)] = true
			}
			c.Reports = append(c.Reports, ledger.ObjectFromMap(r))
		case "mvp.at_risk":
			lastRisk = true
		case "mvp.on_track":
			lastRisk = false
		case "mvp.overrun":
			overrun = true
		}
	}
	pending := []ledger.Object{}
	row := func(event string) ledger.Object {
		o := clockObject(c)
		o.Delete("reports")
		o.Set("event", event)
		o.Set("ts", now.UTC().Format("2006-01-02T15:04:05.000Z"))
		return o
	}
	if c.AtRisk && !lastRisk {
		pending = append(pending, row("mvp.at_risk"))
	} else if !c.AtRisk && lastRisk {
		pending = append(pending, row("mvp.on_track"))
	}
	// F010 owner decision: report throughout an overrun, until delivery.
	// A completed scope must not accumulate more reports on later reads.
	for i := 1; len(left) > 0 && i <= int(math.Floor(c.ElapsedHours/interval)); i++ {
		if reports[i] {
			continue
		}
		r := row("mvp.report")
		r.Set("interval", i)
		r.Set("scheduled_at", start.Add(time.Duration(float64(i)*interval*float64(time.Hour))).UTC().Format(time.RFC3339))
		pending = append(pending, r)
		c.Reports = append(c.Reports, r)
	}
	if c.Overrun && !overrun {
		pending = append(pending, row("mvp.overrun"))
	}
	return c, pending, nil
}

// RefreshClock serializes ticks and signs rows before saving the latest burn line.
// Callers may refresh on status/binnacle reads; no background timer is created.
func RefreshClock(home, run string, now time.Time) (Clock, error) {
	var clock Clock
	record, err := state.ReadRun(home, run)
	if err != nil {
		return clock, err
	}
	if record.Get("mvp_no_clock") != nil {
		return clock, NoClockRefresh(home, run, now)
	}
	if record.Get("mvp_approval") == nil && record.Get("autopilot_target") == nil {
		return clock, nil
	}
	err = state.UpdateRun(home, run, func(record *ledger.Object) error {
		rows, err := SignedRows(home, run, *record)
		if err != nil {
			return err
		}
		var pending []ledger.Object
		clock, pending, err = ClockRows(*record, rows, now)
		if err != nil {
			return err
		}
		if clock.Target == "" {
			return state.ErrUnchanged
		}
		for _, r := range pending {
			if _, err = state.WriteSigned(home, run, r); err != nil {
				return err
			}
		}
		record.Set("mvp_clock", clockObject(clock))
		return nil
	})
	return clock, err
}
