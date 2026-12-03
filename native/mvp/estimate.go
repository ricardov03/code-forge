// Package mvp provides deterministic planning for an MVP time box.
package mvp

import (
	"math"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Sample is one closed block's forecast lines and measured open-to-close time.
type Sample struct {
	Lines   int
	Minutes float64
}
type Estimate struct {
	Minutes int    `json:"estimate_min"`
	Source  string `json:"source"`
}

// EstimateBlock uses ceil(lines/10), clamped to 8..45 minutes, until five
// usable closed blocks exist. Pace is aggregate lines / aggregate wall minutes.
func EstimateBlock(lines int, samples []Sample) Estimate {
	totalLines, totalMinutes, count := 0, 0.0, 0
	for _, s := range samples {
		if s.Lines > 0 && s.Minutes > 0 && !math.IsNaN(s.Minutes) && !math.IsInf(s.Minutes, 0) {
			totalLines += s.Lines
			totalMinutes += s.Minutes
			count++
		}
	}
	if count >= 5 {
		return Estimate{Minutes: max(1, int(math.Ceil(float64(lines)*totalMinutes/float64(totalLines)))), Source: "pace"}
	}
	return Estimate{Minutes: min(45, max(8, int(math.Ceil(float64(lines)/10)))), Source: "default"}
}

// SamplesFromLedger mirrors report pace's first-open to last-close interval,
// keyed by run and block. Reopened but not reclosed blocks are not samples.
// Rows must belong to the current project's ledger (the caller selects its slug).
func SamplesFromLedger(rows []ledger.Object) []Sample {
	type timing struct {
		start, end time.Time
		lines      int
	}
	blocks := map[string]*timing{}
	order := []string{}
	for _, row := range rows {
		id, _ := row.Get("block").(string)
		if id == "" {
			continue
		}
		run, _ := row.Get("run").(string)
		key := run + "\x00" + id
		b := blocks[key]
		if b == nil {
			b = &timing{}
			blocks[key] = b
			order = append(order, key)
		}
		ts, _ := row.Get("ts").(string)
		at, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			continue
		}
		switch row.Get("event") {
		case "dispatch", "block.open":
			if b.start.IsZero() {
				b.start = at
			}
			b.end = time.Time{}
			if n, ok := row.Get("lines_forecast").(float64); ok && n > 0 {
				b.lines = int(n)
			}
		case "block.close":
			b.end = at
		}
	}
	out := []Sample{}
	for _, key := range order {
		b := blocks[key]
		if !b.start.IsZero() && b.end.After(b.start) && b.lines > 0 {
			out = append(out, Sample{b.lines, b.end.Sub(b.start).Minutes()})
		}
	}
	return out
}
