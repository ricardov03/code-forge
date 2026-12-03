package memory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

var runName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
var ticketName = regexp.MustCompile(`^[a-f0-9]{22}$`)

func text(v any) string { s, _ := v.(string); return s }
func number(v any) int  { f, _ := v.(float64); return int(f) }
func short(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	r := []rune(s)
	if len(r) > 200 {
		s = string(r[:200])
	}
	return s
}
func maps(v any) []map[string]any {
	out := []map[string]any{}
	a, _ := v.([]any)
	for _, v := range a {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
func stringsOf(v any) []string {
	out := []string{}
	a, _ := v.([]any)
	for _, v := range a {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// CaptureRun is the trusted adapter: verifies the run ledger and separately
// signed review payloads, and confirms observations against later events.
// B1037's autopilot.found snapshots are consumed by shape, without depending
// on the papercut producer. Callers must check Enabled before invoking it.
func CaptureRun(root, home, run string, mask func(string) string) (int, error) {
	return CaptureRunInto(root, root, home, run, mask)
}

// CaptureRunInto verifies evidence in the run's source workspace and captures it
// in the destination store. The caller must authorize that destination (combine
// verifies that both workspaces belong to the same repository). Source workspace
// and signed review payload checks remain identical to CaptureRun.
func CaptureRunInto(root, destination, home, run string, mask func(string) string) (int, error) {
	report, err := CaptureRunReportInto(root, destination, home, run, mask)
	return report.Captured, err
}

// CaptureRunReport explains the disposition of every trusted candidate.
func CaptureRunReport(root, home, run string, mask func(string) string) (CaptureReport, error) {
	return CaptureRunReportInto(root, root, home, run, mask)
}

// CaptureRunReportInto is CaptureRunReport with a separate destination store
// (see CaptureRunInto).
func CaptureRunReportInto(root, destination, home, run string, mask func(string) string) (CaptureReport, error) {
	rows, key, err := runRows(root, home, run)
	if err != nil {
		return CaptureReport{}, err
	}
	if mask == nil {
		mask = func(s string) string { return s }
	}
	type observed struct {
		event                       Event
		file, finding, ticket, hash string
		at                          int
		rule                        string
	}
	pending := []observed{}
	counts := map[string]int{}
	ruleScopes := map[string]map[string]bool{}
	seenFinding := map[string]bool{}
	for i, row := range rows {
		kind := text(row["event"])
		file := text(row["file"])
		base := Event{ID: text(row["mac"]), Run: run, Block: text(row["block"]), Created: text(row["ts"]), Seen: 1}
		switch kind {
		case "review.result":
			if row["approved"] == true {
				continue
			}
			result := reviewPayload(root, run, row, key)
			for _, f := range maps(result["findings"]) {
				rule := text(f["rule"])
				if rule == "" {
					rule = text(f["category"])
				}

				e := base
				e.Kind = "review"
				e.ID += ":" + text(f["id"])
				e.Key = rule
				e.Text = short(mask(text(f["fix"])))
				e.Evidence = short(mask(text(f["evidence"])))
				e.Files = []string{file}
				e.Tags = []string{rule}
				findingKey := text(row["ticket"]) + ":" + text(f["id"])
				if seenFinding[findingKey] {
					continue
				}
				seenFinding[findingKey] = true
				pending = append(pending, observed{e, file, text(f["id"]), text(row["ticket"]), text(row["content_hash"]), i, rule})
				if ruleScopes[rule] == nil {
					ruleScopes[rule] = map[string]bool{}
				}
				if e.Evidence != "" && e.Text != "" {
					ruleScopes[rule][base.Block+":"+file] = true
					counts[rule] = len(ruleScopes[rule])
				}
			}
		case "gate.red":
			e := base
			e.Kind = "gate"
			e.Key = text(row["gate"])
			e.Text = short("After a failed " + e.Key + " gate, rerun it and confirm a green result.")
			pending = append(pending, observed{event: e, at: i})
		case "test.flaky":
			e := base
			e.Kind = "flaky"
			e.Key = strings.Join(stringsOf(row["packages"]), ",") + ":" + text(row["test"])
			e.Text = short(mask("Verify the fix for flaky test " + text(row["test"]) + " with repeated passing runs."))
			e.Tags = []string{text(row["test"])}
			pending = append(pending, observed{event: e, at: i})
		case "autopilot.found":
			labels := stringsOf(row["labels"])
			papercut := false
			for _, l := range labels {
				if l == "papercut" {
					papercut = true
				}
			}
			if !papercut {
				continue
			}
			e := base
			e.Kind = "papercut"
			e.Key = text(row["fingerprint"])
			e.ID = "papercut:" + e.Key
			e.Seen = number(row["seen"])
			e.Text = short(mask(text(row["fix"])))
			e.Evidence = short(mask(text(row["evidence"])))
			e.Tags = labels
			pending = append(pending, observed{event: e, at: i})
		}
	}
	events := []Event{}
	for _, p := range pending {
		e := p.event
		waiverAdded := false
		for offset, row := range rows[p.at+1:] {
			if text(row["block"]) != e.Block {
				continue
			}
			kind := text(row["event"])
			switch e.Kind {
			case "review":
				if !waiverAdded && kind == "review.waived" && text(row["file"]) == p.file && text(row["finding"]) == p.finding && strings.TrimSpace(text(row["reason"])) != "" && waiverTicket(rows[:p.at+1+offset], row) == p.ticket {
					waived := e
					waived.ID = "waiver:" + text(row["mac"]) + ":" + e.ID
					waived.Kind = "waiver"
					waived.Key = p.rule + ":" + short(mask(text(row["reason"])))
					waived.Text = short(mask(text(row["reason"])))
					waived.Confirmed = true
					events = append(events, waived)
					waiverAdded = true
				}
				if p.rule != "" && counts[p.rule] >= 2 && kind == "review.result" && row["approved"] == true && text(row["file"]) == p.file && text(row["content_hash"]) != p.hash {
					e.Confirmed = true
				}
				if p.rule != "" && counts[p.rule] >= 2 && kind == "review.answered" && text(row["ticket"]) == p.ticket && text(row["finding"]) == p.finding && text(row["by_file"]) != "" && text(row["by_hash"]) != "" {
					e.Confirmed = true
				}
			case "gate":
				if kind == "gate.done" && row["all_ok"] == true {
					for _, r := range maps(row["results"]) {
						if text(r["gate"]) == e.Key && r["ok"] == true {
							e.Confirmed = true
							e.Evidence = text(row["mac"])
						}
					}
				}
			case "flaky", "papercut":
				if kind == "block.close" {
					e.Confirmed = true
					if e.Kind == "flaky" && e.Evidence == "" {
						e.Evidence = text(row["mac"])
					}
				}
			}
		}
		if e.Kind == "review" {
			e.ScopeCount = counts[p.rule]
			if p.rule == "" || e.ScopeCount < 2 {
				e.SkipReason = "insufficient_scope_count"
			}
		}
		if e.Kind == "papercut" && e.Block == "" {
			e.SkipReason = "missing_fix_block"
		} else if e.Kind == "papercut" && e.Seen < 2 {
			e.SkipReason = "insufficient_occurrences"
		}
		if strings.TrimSpace(e.Evidence) == "" || strings.TrimSpace(e.Text) == "" || e.Key == "" {
			if e.Kind != "gate" && e.Kind != "flaky" {
				e.SkipReason = "missing_evidence_or_identity"
			}
		}
		events = append(events, e)
	}
	return Open(destination).captureReport(events)
}
func runRows(root, home, run string) ([]map[string]any, []byte, error) {
	if !runName.MatchString(run) {
		return nil, nil, fmt.Errorf("memory: invalid run id")
	}
	record, err := state.ReadRun(home, run)
	if err != nil {
		return nil, nil, err
	}
	a, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, err
	}
	b, err := filepath.EvalSymlinks(text(record.Get("workspace")))
	if err != nil || a != b {
		return nil, nil, fmt.Errorf("memory: run belongs to another workspace")
	}
	key, err := os.ReadFile(filepath.Join(home, ".code-forge", "runs", run+".key"))
	if err != nil {
		return nil, nil, err
	}
	if len(key) != 32 {
		return nil, nil, fmt.Errorf("memory: invalid signer key")
	}
	sign.KeyLoaded(key)
	raw, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), text(record.Get("project")))
	if err != nil {
		return nil, nil, err
	}
	out := []map[string]any{}
	for _, value := range raw {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if row["run"] != run {
			continue
		}
		v, err := sign.VerifyRow(row, key)
		if err == nil && v.OK {
			out = append(out, row)
		}
	}
	return out, key, nil
}
func reviewPayload(root, run string, row map[string]any, key []byte) map[string]any {
	ticket := text(row["ticket"])
	if !ticketName.MatchString(ticket) {
		return nil
	}
	file := filepath.Join(root, ".code-forge", "reviews", run, ticket+".json")
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return nil
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	rel, err := filepath.Rel(base, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil
	}
	var result map[string]any
	if json.Unmarshal(raw, &result) != nil {
		return nil
	}
	checked, err := sign.VerifyRow(result, key)
	if err != nil || !checked.OK || result["event"] != "review.result" {
		return nil
	}
	for _, k := range []string{"run", "block", "file", "content_hash"} {
		if result[k] != row[k] {
			return nil
		}
	}
	return result
}

// Human waiver rows in this base omit ticket: bind those to the latest review
// for this block/file before the waiver, never every reused F1 in history.
func waiverTicket(before []map[string]any, row map[string]any) string {
	if ticket := text(row["ticket"]); ticket != "" {
		return ticket
	}
	for i := len(before) - 1; i >= 0; i-- {
		r := before[i]
		if r["event"] == "review.result" && r["block"] == row["block"] && r["file"] == row["file"] {
			return text(r["ticket"])
		}
	}
	return ""
}
