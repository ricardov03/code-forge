package worker

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"os"
	"regexp"
)

// recallObservation is captured before public session summaries discard findings.
// A judge's accepted findings are the reference set; a single reviewer alone
// supplies no evidence of recall.
var recallHeaders = regexp.MustCompile(`(?m)^(@@ -[0-9,]+ \+[0-9,]+ @@)`)

type recallObservation struct {
	role, model, provider string
	extra                 ledger.Object
	findings              []any
}

func (rw *routeWatch) observeRecall(o review.SpawnOpts, res ledger.Object) {
	if res.Get("status") != "ok" || (o.Role != "reviewer" && o.Role != "judge") {
		return
	}
	answer, ok := res.Get("review").(ledger.Object)
	if !ok {
		// Spawn returns raw answer; engine.runOne validates it only after this
		// wrapper returns. Apply the same guard before retaining recall evidence.
		text, err := os.ReadFile(o.PromptPath)
		if err != nil {
			return
		}
		heads := []string{}
		for _, m := range recallHeaders.FindAllStringSubmatch(string(text), -1) {
			heads = append(heads, m[1])
		}
		verdict := review.ValidateReview(res, heads, review.MinTokensOut(o.Cfg))
		if !verdict.OK {
			return
		}
		answer = verdict.Review
	}
	findings, ok := answer.Get("findings").([]any)
	if !ok {
		return
	}
	model, _ := res.Get("model").(string)
	provider, _ := res.Get("provider").(string)
	if model == "" {
		levels, _ := obj(o.Cfg["levels"])
		l, _ := obj(levels[o.Level])
		model, _ = l["model"].(string)
		provider, _ = l["provider"].(string)
		if provider == "" {
			provider, _ = o.Cfg["provider"].(string)
		}
	}
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.recall = append(rw.recall, recallObservation{o.Role, model, provider, o.RowExtra.Clone(), findings})
}

func recallFinding(v any) map[string]any {
	if o, ok := v.(ledger.Object); ok {
		return o.Map()
	}
	m, _ := obj(v)
	return m
}
func sameRecallFinding(a, b any) bool {
	x, y := recallFinding(a), recallFinding(b)
	return x != nil && y != nil && x["file"] == y["file"] && x["line_start"] == y["line_start"] && x["category"] == y["category"]
}

func (rw *routeWatch) recallRows(ticket string) []ledger.Object {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	var out []ledger.Object
	for _, r := range rw.recall {
		if r.role != "reviewer" || r.model == "" {
			continue
		}
		found, missed := 0, 0
		seen := map[string]bool{}
		for _, j := range rw.recall {
			if j.role != "judge" || j.extra.Get("file") != r.extra.Get("file") || j.extra.Get("section") != r.extra.Get("section") {
				continue
			}
			for _, f := range j.findings {
				m := recallFinding(f)
				if m == nil || m["severity"] == "nit" {
					continue
				}
				key := jsonKey(m["file"], m["line_start"], m["category"])
				if seen[key] {
					continue
				}
				seen[key] = true
				match := false
				for _, reported := range r.findings {
					if sameRecallFinding(f, reported) {
						match = true
						break
					}
				}
				if match {
					found++
				} else {
					missed++
				}
			}
		}
		// B1072 measures judge-confirmed findings, not empty review rounds.
		// Without a reference set there is no recall evidence to append.
		if found+missed == 0 {
			continue
		}
		row := ledger.Object{{Key: "event", Value: "review.recall"}, {Key: "ticket", Value: ticket}, {Key: "model", Value: r.model}, {Key: "provider", Value: r.provider}, {Key: "found", Value: float64(found)}, {Key: "missed", Value: float64(missed)}}
		for _, k := range []string{"block", "file", "content_hash", "section"} {
			if v := r.extra.Get(k); v != nil {
				row.Set(k, v)
			}
		}
		out = append(out, row)
	}
	return out
}

// applyRecallStats consumes observations once per ticket/section/route. A git
// revert is associated with the latest preceding review of that file/block,
// rather than charging every historical review of the same path.
func applyRecallStats(rows []any, stats map[string]*modelStat) {
	type counts struct{ found, missed, reverted int }
	totals := map[string]*counts{}
	get := func(model string) *counts {
		if totals[model] == nil {
			totals[model] = &counts{}
		}
		return totals[model]
	}
	seen := map[string]bool{}
	var observations []map[string]any
	for _, raw := range rows {
		r, ok := obj(raw)
		if !ok {
			continue
		}
		model, _ := r["model"].(string)
		if model == "" {
			continue
		}
		if r["event"] == "review.recall" {
			key := jsonKey(r["run"], r["ticket"], r["file"], r["section"], r["provider"], model)
			if seen[key] {
				continue
			}
			seen[key] = true
			c := get(model)
			if n, ok := r["found"].(float64); ok && n >= 0 && isInteger(n) {
				c.found += int(n)
			}
			if n, ok := r["missed"].(float64); ok && n >= 0 && isInteger(n) {
				c.missed += int(n)
			}
			observations = append(observations, r)
		} else if r["event"] == "session" && r["role"] == "reviewer" && r["file"] != nil && r["status"] == "ok" {
			// Older ledgers have no recall rows. Preserve their review identity for
			// revert attribution without inventing judge-confirmed findings.
			copy := map[string]any{}
			for k, v := range r {
				copy[k] = v
			}
			if copy["ticket"] == nil {
				copy["ticket"] = jsonKey(r["run"], r["block"], r["file"], r["content_hash"])
			}
			observations = append(observations, copy)
		}
	}
	for _, raw := range rows {
		r, ok := obj(raw)
		if !ok || (r["event"] != "outcome" && r["event"] != "review.reverted") || r["outcome"] != "reverted" {
			continue
		}
		key := jsonKey("revert", r["commit"], r["file"], r["block"])
		if seen[key] {
			continue
		}
		seen[key] = true
		cutoff, valid, _ := dateParse(r["ts"])
		if r["committed_at"] != nil {
			cutoff, valid, _ = dateParse(r["committed_at"])
		}
		if !valid {
			continue
		}
		var latest map[string]any
		latestAt := -1.0
		for _, o := range observations {
			at, valid, _ := dateParse(o["ts"])
			if !valid || at > cutoff || o["file"] != r["file"] || r["block"] != nil && o["block"] != r["block"] || r["run"] != nil && o["run"] != r["run"] {
				continue
			}
			if at >= latestAt {
				latest, latestAt = o, at
			}
		}
		if latest == nil {
			continue
		}
		charged := map[string]bool{}
		for _, o := range observations {
			at, valid, _ := dateParse(o["ts"])
			if !valid || at > cutoff || o["ticket"] != latest["ticket"] || o["run"] != latest["run"] || o["block"] != latest["block"] || o["file"] != latest["file"] {
				continue
			}
			model, _ := o["model"].(string)
			if !charged[model] {
				get(model).reverted++
				charged[model] = true
			}
		}
	}
	for model, c := range totals {
		s := stats[model]
		if s == nil {
			s = &modelStat{}
			stats[model] = s
		}
		s.missed, s.reverted = c.missed, c.reverted
		if n := c.found + c.missed + c.reverted; n > 0 {
			v := float64(c.found) / float64(n)
			s.recall = &v
		}
	}
}

// recallMetrics exposes only measured recall; an empty map means no evidence.
func recallMetrics(s *modelStat) map[string]float64 {
	if s == nil || s.recall == nil {
		return nil
	}
	return map[string]float64{"recall": *s.recall, "missed": float64(s.missed), "reverted": float64(s.reverted)}
}
