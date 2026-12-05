package main

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/ricardov03/code-forge/native/gatecheck"
)

// B1210: a review finding whose cited lines are all unchanged against the
// block base is a signed review.pre_existing row: it opened no fix round and
// needs no waiver. Block close copies each one to the backlog (the run's
// found list as source "review", state backlog, and the workspace's
// .code-forge/next-release.md), with or without an autopilot grant. Each
// one is listed in the close summary; a pre-existing CRITICAL is a loud
// stderr line even under --json, never dropped silently.

type closePreRow struct {
	file, finding, severity, claim, evidence, fix string
	start, end                                    int
}

// closePreExistingRows: the block's verified review.pre_existing rows, one
// per cited file and claim (a later round repeats the same finding).
func closePreExistingRows(run, block string, rows []gatecheck.Row, key []byte) []closePreRow {
	out := []closePreRow{}
	seen := map[string]bool{}
	for _, r := range rows {
		if r["event"] != "review.pre_existing" || r["run"] != run || r["block"] != block || !gatecheck.Verified(r, key) {
			continue
		}
		text := func(k string) string { s, _ := r[k].(string); return s }
		p := closePreRow{file: text("finding_file"), finding: text("finding"), severity: text("severity"),
			claim: text("claim"), evidence: text("evidence"), fix: text("fix")}
		if p.file == "" {
			p.file = text("file")
		}
		if n, ok := r["line_start"].(float64); ok {
			p.start = int(n)
		}
		if n, ok := r["line_end"].(float64); ok {
			p.end = int(n)
		}
		id := p.file + "\n" + p.claim
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, p)
	}
	return out
}

func (p closePreRow) place() string {
	place := p.file
	if p.start > 0 {
		place += ":" + strconv.Itoa(p.start)
		if p.end > p.start {
			place += "-" + strconv.Itoa(p.end)
		}
	}
	return place
}

// closePreExisting records the block's pre-existing findings in the backlog
// and returns the close summary lines (one per finding). Criticals are also
// written to stderr at once.
func closePreExisting(stderr io.Writer, home, run, block string, rows []gatecheck.Row, key []byte) []string {
	pre := closePreExistingRows(run, block, rows, key)
	if len(pre) == 0 {
		return nil
	}
	inputs := make([]apfInput, 0, len(pre))
	for _, p := range pre {
		evidence := "pre-existing " + p.severity + " review finding at " + p.place() + " (lines the block did not change; found while reviewing block " + block + ")"
		if p.evidence != "" {
			evidence += ": " + p.evidence
		}
		inputs = append(inputs, apfInput{source: "review", title: p.claim, evidence: evidence, from: block, fix: p.fix,
			fingerprint: "review-pre-existing:" + p.file + ":" + p.claim, severity: apfSevNormal, labels: []string{"pre-existing"}})
	}
	now := autopilotNow().Truncate(time.Millisecond)
	where := make([]string, len(pre))
	results, err := apfRecord(home, run, inputs, now)
	if err != nil {
		fmt.Fprintf(stderr, "WARN block close pre-existing findings not recorded in the backlog: %s\n", blockIOMessage(err))
	} else {
		if warn := apfNextRelease(home, run, results, now); warn != "" {
			fmt.Fprintln(stderr, "WARN block close pre-existing findings:", warn)
		}
		for i, r := range results {
			if i < len(where) {
				where[i] = "backlog " + autopilotText(r.entry.Get("finding"))
				if r.plan != "" {
					where[i] += " (" + r.plan + ")"
				}
			}
		}
	}
	lines := []string{}
	for i, p := range pre {
		target := where[i]
		if target == "" {
			target = "not in the backlog (see the WARN above)"
		}
		line := fmt.Sprintf("pre-existing %s %s %s (%s): %s; not this block's change, %s\n", p.place(), p.finding, p.severity, "no fix round, no waiver", p.claim, target)
		if p.severity == "critical" {
			loud := fmt.Sprintf("PRE-EXISTING CRITICAL in block %s at %s %s: %s; it does not block this close, %s\n", block, p.place(), p.finding, p.claim, target)
			fmt.Fprint(stderr, loud)
		}
		lines = append(lines, line)
	}
	return lines
}
