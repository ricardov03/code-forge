package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
)

// mvpDeliveryTarget keeps a soft target out of the grant's hard until/deadline.
func mvpDeliveryTarget(home, run string, record ledger.Object, flags autopilotFlags, now time.Time) error {
	target := flags.values["target"]
	if flags.bools["mvp"] {
		a, err := mvp.Approved(home, run, record)
		if err != nil {
			return &runFail{err.Error(), false}
		}
		if target != "" && target != a.Target {
			parsed, e := time.Parse(time.RFC3339Nano, target)
			approved, _ := time.Parse(time.RFC3339Nano, a.Target)
			if e != nil || !parsed.Equal(approved) {
				return &runFail{"--target differs from approved MVP target", false}
			}
		}
		target = a.Target
	}
	if target == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, target)
	if err != nil {
		return autopilotUsageFail("--target needs an ISO-8601 timestamp with offset")
	}
	if !flags.bools["mvp"] && !at.After(now) {
		return autopilotUsageFail("--target must be after the grant start")
	}
	if flags.values["until"] != "" || flags.values["deadline"] != "" {
		return autopilotUsageFail("--target uses --until-done without --until or --deadline; it is a soft delivery clock")
	}
	flags.bools["until-done"] = true
	flags.values["target"] = autopilotStamp(at)
	return nil
}
func mvpClockRefresh(home, run string, now time.Time) (mvp.Clock, error) {
	return mvp.RefreshClock(home, run, now)
}

func mvpClockStatus(data ledger.Object, clock mvp.Clock) ledger.Object {
	if clock.Target == "" {
		return data
	}
	raw, _ := json.Marshal(clock)
	value, _ := ledger.ParseObject(raw)
	data = append(data, ledger.Field{Key: "mvp_clock", Value: value})
	if clock.AtRisk {
		data = append(ledger.Object{{Key: "at_risk", Value: clock.ProposedDrop}}, data...)
	}
	return data
}
func mvpClockBinnacle(record ledger.Object) (ledger.Object, []any) {
	c, _ := record.Get("mvp_clock").(ledger.Object)
	if c == nil {
		return nil, nil
	}
	status := []any{}
	if c.Get("at_risk") == true {
		drops := autopilotStrings(c.Get("proposed_drop"))
		status = append(status, ledger.Object{{Key: "item", Value: "Scope at risk"}, {Key: "value", Value: "Owner proposal: drop " + strings.Join(drops, ", ") + "; scope remains approved"}})
	}
	status = append(status, ledger.Object{{Key: "item", Value: "MVP clock"}, {Key: "value", Value: fmt.Sprintf("%v h elapsed · %v/%v done · expected %v · target %v", c.Get("elapsed_hours"), c.Get("done"), c.Get("total"), c.Get("expected_done"), c.Get("target"))}})
	return c, status
}
func mvpClockMarkdown(c ledger.Object) []string {
	if c == nil {
		return nil
	}
	lines := []string{"## MVP clock", "", fmt.Sprintf("Elapsed: %v h · target: %v · remaining estimate: %v h · ETA: %v", c.Get("elapsed_hours"), c.Get("target"), c.Get("remaining_estimate_hours"), c.Get("eta")), ""}
	if c.Get("overrun") == true {
		lines = append(lines, "Overrun: work continues until the approved scope is complete.", "")
	}
	reports, _ := c.Get("reports").([]any)
	lines = append(lines, "| Report | Scheduled | Blocks done |", "|---|---|---|")
	for _, raw := range reports {
		r, _ := raw.(ledger.Object)
		lines = append(lines, fmt.Sprintf("| %v | %v | %v/%v |", r.Get("interval"), r.Get("scheduled_at"), r.Get("done"), r.Get("total")))
	}
	return append(lines, "")
}
