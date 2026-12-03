package mvp

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/state"
)

// Status is a read-only view rebuilt from signed approval and the current blocks.
type Status struct {
	Clock
	Run            string  `json:"run"`
	TargetHours    float64 `json:"target_hours"`
	EstimateSource string  `json:"estimate_source"`
}

func ReadStatus(home, run string, now time.Time) (Status, error) {
	var s Status
	record, err := state.ReadRun(home, run)
	if err != nil {
		return s, err
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return s, err
	}
	var approval *Approval
	for _, row := range rows {
		if row["event"] != "mvp.approved" {
			continue
		}
		var a Approval
		data, err := json.Marshal(row)
		if err != nil {
			return s, err
		}
		if err := json.Unmarshal(data, &a); err != nil {
			return s, err
		}
		approval = &a
	}
	if approval == nil || approval.ScopeSHA == "" {
		return s, fmt.Errorf("not an MVP run")
	}
	effective, err := ApplyScopeDrops(*approval, rows)
	if err != nil {
		return s, err
	}
	// Feed the clock a derived approval; never publish another approval row.
	clockRows := make([]map[string]any, 0, len(rows)+1)
	for _, row := range rows {
		if row["event"] != "mvp.approved" && row["event"] != "mvp.scope_drop" {
			clockRows = append(clockRows, row)
		}
	}
	current := approvalObject(effective).Map()
	current["event"] = "mvp.approved"
	clockRows = append(clockRows, current)
	s.Clock, _, err = ClockRows(record, clockRows, now)
	if err != nil {
		return s, err
	}
	start, _ := time.Parse(time.RFC3339Nano, s.StartedAt)
	target, _ := time.Parse(time.RFC3339Nano, s.Target)
	s.Run = run
	s.TargetHours = target.Sub(start).Hours()
	s.EstimateSource = approval.Scope.EstimateSource
	if s.EstimateSource == "" {
		s.EstimateSource = "unknown"
	}
	return s, nil
}

func (s Status) Text() string {
	risk := "no"
	if s.AtRisk {
		risk = "yes"
		if len(s.ProposedDrop) > 0 {
			risk += " · proposed drop: " + strings.Join(s.ProposedDrop, ", ")
		}
	}
	return fmt.Sprintf("At risk: %s\nElapsed: %g / %g h\nBlocks: %d / %d In\nBurn: expected %.2f · actual %d\nETA: %s\nEstimate source: %s\n", risk, s.ElapsedHours, s.TargetHours, s.Done, s.Total, s.ExpectedDone, s.Done, s.ETA, s.EstimateSource)
}
