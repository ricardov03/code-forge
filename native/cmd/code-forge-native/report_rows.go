package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Known telemetry includes rows consumed by sections and current historical
// metadata. Metadata still contributes run timing and measured durations.
var reportRowKinds = func() map[string]bool {
	out := map[string]bool{}
	for _, name := range strings.Fields(`autopilot.found block.acceptance_amended block.awaiting_human_check block.claim block.open block.close block.human_pass block.human_checks_cleared block.rebase block.stop context.pack decision dispatch escalation facts.built gate.cancelled gate.deferred gate.done gate.red gate.review_excluded gate.review_waived_all gate.transcript_missing human_check.reopened land.batch land.timing lane.start lane.pin proof review.answered review.approved review.budget review.cap review.done review.external review.late_finding review.over_budget review.plan review.pre_existing review.reopened review.repeat review.result review.round review.route review.schema_fallback review.schema_invalid review.session_timeout review.stale_finding review.state review.state_restored review.triage review.unavailable review.unsupported review.unwaived review.waived rule_break.accepted run.end run.mode run.mode_auto run.reload run.start run.stop session session.background step.over_budget watch.held watch.skipped worker.add worker.down worker.exit worker.idle_exit worker.reattach worker.replaced worktree.created outcome outcome.recorded outside_review machine.wait device.wait lock.wait`) {
		out[name] = true
	}
	return out
}()

// Read all rotations, preserving the established numeric order, then current.
// A partially appended final line remains ignored. Complete malformed rows and
// unknown JSON shapes are skipped with counts; they never trigger a handover.
func reportReadRows(dir, slug string) ([]ledger.Object, map[string]int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		// ReadDir may fail while opening the directory. Preserve the listing
		// operation so report's Node-compatible error names it scandir.
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = &os.PathError{Op: "scandir", Path: pe.Path, Err: pe.Err}
		}
		return nil, nil, err
	}
	type rotation struct {
		name  string
		index uint64
	}
	rotated := []rotation{}
	prefix := slug + "."
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		number := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".jsonl")
		n, err := strconv.ParseUint(number, 10, 64)
		if err == nil {
			rotated = append(rotated, rotation{name, n})
		}
	}
	sort.SliceStable(rotated, func(i, j int) bool { return rotated[i].index < rotated[j].index })
	names := []string{}
	for _, r := range rotated {
		names = append(names, r.name)
	}
	names = append(names, slug+".jsonl")
	rows := []ledger.Object{}
	skipped := map[string]int{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if !utf8.ValidString(line) {
				skipped["malformed"]++
				continue
			}
			value, err := ledger.ParseOrdered([]byte(line))
			if err != nil {
				if i == len(lines)-1 {
					continue
				}
				skipped["malformed"]++
				continue
			}
			row, ok := value.(ledger.Object)
			if !ok {
				kind := "scalar"
				if value == nil {
					kind = "null"
				}
				if _, ok := value.([]any); ok {
					kind = "array"
				}
				skipped[kind]++
				continue
			}
			event, ok := row.Get("event").(string)
			if !ok || event == "" {
				skipped["missing-event"]++
				continue
			}
			if !reportRowKinds[event] {
				skipped[event]++
				continue
			}
			rows = append(rows, row)
		}
	}
	return rows, skipped, nil
}

func reportRowsWarning(skipped map[string]int) string {
	if len(skipped) == 0 {
		return ""
	}
	keys := []string{}
	total := 0
	for key, n := range skipped {
		keys = append(keys, key)
		total += n
	}
	sort.Strings(keys)
	parts := []string{}
	for _, key := range keys {
		name := key
		if strings.ContainsAny(key, "\r\n\t ,=()") {
			name = strconv.Quote(key)
		}
		parts = append(parts, fmt.Sprintf("%s=%d", name, skipped[key]))
	}
	return fmt.Sprintf("WARN report: skipped %d ledger row(s) (%s)\n", total, strings.Join(parts, ", "))
}
