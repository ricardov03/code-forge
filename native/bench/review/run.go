package reviewbench

import (
	"fmt"
	"sort"
	"strings"
)

type Route struct {
	Level    string `json:"level"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort,omitempty"`
}

func (r Route) Key() string { return r.Provider + "/" + r.Model + "/" + r.Effort + "/" + r.Level }

// Routes enumerates configured reviewer entries, including ladder fallbacks,
// explicit route rules, second reviewers and unavailable-chain entries. No
// fallback is followed while measuring a route: failures belong to that route.
func Routes(cfg map[string]any) []Route {
	var out []Route
	seen := map[string]bool{}
	object := func(v any) map[string]any { m, _ := v.(map[string]any); return m }
	text := func(v any) string { s, _ := v.(string); return s }
	var add func(map[string]any, string, string)
	add = func(m map[string]any, level, provider string) {
		if m == nil {
			return
		}
		if p := text(m["provider"]); p != "" {
			provider = p
		}
		if l := text(m["level"]); l != "" {
			level = l
		}
		r := Route{Level: level, Provider: provider, Model: text(m["model"]), Effort: text(m["effort"])}
		if r.Model != "" && r.Provider != "" && !seen[r.Key()] {
			seen[r.Key()] = true
			out = append(out, r)
		}
		list, _ := m["fallback"].([]any)
		for _, v := range list {
			add(object(v), level, provider)
		}
	}
	provider := text(cfg["provider"])
	levels := object(cfg["levels"])
	rev := object(cfg["review"])
	add(object(levels["L2"]), "L2", provider)
	rules, _ := rev["routes"].([]any)
	for _, v := range rules {
		m := object(v)
		level := text(m["level"])
		if level == "" {
			level = "L2"
		}
		p := text(object(levels[level])["provider"])
		if p == "" {
			p = provider
		}
		add(m, level, p)
		add(object(m["second"]), level, p)
	}
	second := object(rev["second_levels"])
	for _, level := range []string{"L2", "L3"} {
		add(object(second[level]), level, provider)
	}
	unavailable, _ := rev["on_unavailable"].([]any)
	for _, v := range unavailable {
		m := object(v)
		level := text(m["level"])
		if level == "" {
			level = "L2"
		}
		p := text(object(levels[level])["provider"])
		if p == "" {
			p = provider
		}
		add(m, level, p)
	}
	return out
}

type Reported struct {
	File               string
	LineStart, LineEnd int
}
type Response struct {
	Findings  []Reported
	Available bool
	USD       *float64
	Seconds   float64
	Reason    string
}
type Spawn func(Route, Case) (Response, error)
type Metrics struct {
	Route
	Cases       int      `json:"cases"`
	TP          int      `json:"tp"`
	FP          int      `json:"fp"`
	FN          int      `json:"fn"`
	Unavailable int      `json:"unavailable"`
	Precision   *float64 `json:"precision"`
	Recall      *float64 `json:"recall"`
	F1          *float64 `json:"f1"`
	USD         *float64 `json:"usd"`
	MedianS     *float64 `json:"median_s"`
	Errors      []string `json:"errors,omitempty"`
}

func ratio(a, b int) *float64 {
	if b == 0 {
		return nil
	}
	v := float64(a) / float64(b)
	return &v
}

// Run measures locations one-to-one. Duplicate predictions count as false
// positives. Unavailable sessions miss every known defect and are never clean
// approvals. The corpus is immutable input; expected answers stay in the scorer.
func Run(cases []Case, routes []Route, spawn Spawn) []Metrics {
	out := make([]Metrics, 0, len(routes))
	for _, route := range routes {
		m := Metrics{Route: route, Cases: len(cases)}
		seconds := []float64{}
		usd := 0.0
		knownUSD := true
		for _, c := range cases {
			res, err := spawn(route, c)
			if res.USD == nil {
				knownUSD = false
			} else {
				usd += *res.USD
			}
			if res.Seconds > 0 {
				seconds = append(seconds, res.Seconds)
			}
			if err != nil || !res.Available {
				m.Unavailable++
				m.FN += len(c.Expected)
				reason := res.Reason
				if err != nil {
					reason = err.Error()
				}
				if reason != "" {
					m.Errors = append(m.Errors, fmt.Sprintf("%s: %s", c.ID, reason))
				}
				continue
			}
			hits := matchFindings(res.Findings, c.Expected)
			m.TP += hits
			m.FP += len(res.Findings) - hits
			m.FN += len(c.Expected) - hits
		}
		m.Precision = ratio(m.TP, m.TP+m.FP)
		m.Recall = ratio(m.TP, m.TP+m.FN)
		m.F1 = ratio(2*m.TP, 2*m.TP+m.FP+m.FN)
		if knownUSD {
			m.USD = &usd
		}
		sort.Float64s(seconds)
		if len(seconds) > 0 {
			n := len(seconds)
			v := (seconds[n/2] + seconds[(n-1)/2]) / 2
			m.MedianS = &v
		}
		out = append(out, m)
	}
	return out
}

// Packet contains only review input; expected findings never enter the prompt.
func Packet(c Case) string {
	return "Review this patch closed-book. Report concrete bugs with file and line ranges. Return the normal finding-schema JSON and copy each diff hunk header into reviewed_hunks.\n\nContext: " + c.Context + "\n\nFile: " + c.File + "\n\nCurrent file:\n" + c.After + "\n\nDiff:\n" + c.Diff
}
func FormatMetric(p *float64) string {
	if p == nil {
		return "n/a"
	}
	return fmt.Sprintf("%.4f", *p)
}
func Models(routes []Route, filter string) ([]Route, error) {
	if filter == "" {
		return routes, nil
	}
	wanted := map[string]bool{}
	for _, m := range strings.Split(filter, ",") {
		if strings.TrimSpace(m) == "" {
			return nil, fmt.Errorf("--models needs comma-separated model names")
		}
		wanted[strings.TrimSpace(m)] = false
	}
	var out []Route
	for _, r := range routes {
		if _, ok := wanted[r.Model]; ok {
			wanted[r.Model] = true
			out = append(out, r)
		}
	}
	for m, found := range wanted {
		if !found {
			return nil, fmt.Errorf("model %q has no configured reviewer route", m)
		}
	}
	return out, nil
}

// matchFindings computes maximum bipartite matching, so broad ranges cannot
// steal a narrower finding's only expected match based on prediction order.
func matchFindings(predicted []Reported, expected []Finding) int {
	owners := make([]int, len(expected))
	for i := range owners {
		owners[i] = -1
	}
	var augment func(int, []bool) bool
	augment = func(p int, seen []bool) bool {
		f := predicted[p]
		for i, w := range expected {
			if seen[i] || f.File != w.File || f.LineStart < 1 || f.LineEnd < f.LineStart || f.LineStart > w.LineEnd || f.LineEnd < w.LineStart {
				continue
			}
			seen[i] = true
			if owners[i] < 0 || augment(owners[i], seen) {
				owners[i] = p
				return true
			}
		}
		return false
	}
	hits := 0
	for p := range predicted {
		if augment(p, make([]bool, len(expected))) {
			hits++
		}
	}
	return hits
}
