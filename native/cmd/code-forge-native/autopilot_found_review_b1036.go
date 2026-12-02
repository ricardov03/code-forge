package main

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"io"
	"time"
)

// apfFoundReview uses the same recorder, grant guard and title/evidence
// fingerprint as autopilot found --source review; no child CLI is needed.
func apfFoundReview(w io.Writer, home, run, block string, entries []ledger.Object) {
	inputs := make([]apfInput, 0, len(entries))
	for _, entry := range entries {
		title, _ := entry.Get("title").(string)
		evidence, _ := entry.Get("evidence").(string)
		label, _ := entry.Get("label").(string)
		in := apfInput{source: "review", title: title, evidence: evidence, from: block, labels: []string{}, severity: apfSevNormal}
		if label == apfSevBreaking {
			in.severity = apfSevBreaking
		} else if label != "" {
			in.labels = append(in.labels, label)
		}
		inputs = append(inputs, in)
	}
	record, err := state.ReadRun(home, run)
	if err != nil || !stepGrantActive(record, autopilotNow()) || len(inputs) == 0 {
		return
	}
	now := autopilotNow().Truncate(time.Millisecond)
	results, err := apfRecord(home, run, inputs, now)
	if err != nil {
		fmt.Fprintf(w, "WARN autopilot found (review): %s\n", blockIOMessage(err))
		return
	}
	if warning := apfNextRelease(home, run, results, now); warning != "" {
		fmt.Fprintln(w, warning)
	}
	for _, result := range results {
		fmt.Fprint(w, "autopilot "+apfText(run, result))
	}
}
