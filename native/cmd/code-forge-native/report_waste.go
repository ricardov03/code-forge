package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Waste is an observation, not a bill: only measured durations and recorded
// prices are reported. Missing measurements remain null. No polling or coder
// fix-message proxy is inferred from sessions (there is no such ledger signal).
type rpWasteItem struct {
	row                ledger.Object
	minutes, usd       float64
	hasMinutes, hasUSD bool
	count              int
}

func rpWasteKey(row ledger.Object, fields ...string) string {
	parts := []any{}
	for _, field := range fields {
		parts = append(parts, rpOrDefault(rpGet(row, field), nil))
	}
	data, _ := ledger.Stringify(parts, false)
	return string(data)
}

func (w *rpWasteItem) measure(row ledger.Object, price bool) {
	if ms, ok := row.Get("duration_ms").(float64); ok && ms >= 0 && !math.IsInf(ms, 0) && !math.IsNaN(ms) {
		w.minutes += ms / 60000
		w.hasMinutes = true
	}
	if price {
		if usd, ok := rpRowUsd(row); ok {
			w.usd += usd
			w.hasUSD = true
		}
	}
}

func rpWaste(rows []ledger.Object) []any {
	groups := map[string]*rpWasteItem{}
	rounds := map[string]float64{}
	prior := map[string]ledger.Object{}
	results := map[string]bool{}
	get := func(kind string, row ledger.Object, fields ...string) *rpWasteItem {
		identity := kind + ":" + rpWasteKey(row, fields...)
		key := rpWasteKey(row, "run") + ":" + identity
		if groups[key] == nil {
			sum := sha256.Sum256([]byte(identity))
			out := ledger.Object{{Key: "run", Value: rpOrDefault(rpGet(row, "run"), nil)}, {Key: "block", Value: rpOrDefault(rpGet(row, "block"), nil)}, {Key: "file", Value: rpOrDefault(rpGet(row, "file"), nil)}, {Key: "kind", Value: kind}, {Key: "fingerprint", Value: "waste:" + hex.EncodeToString(sum[:])}}
			for _, f := range []string{"provider", "model", "role"} {
				if v := rpGet(row, f); !rpNullish(v) {
					out.Set(f, v)
				}
			}
			groups[key] = &rpWasteItem{row: out}
		}
		return groups[key]
	}
	for _, row := range rows {
		if rpIs(row, "source", "shadow") {
			continue
		}
		fileKey := rpWasteKey(row, "run", "block", "file")
		switch row.Get("event") {
		case "review.round", "review.done":
			n, ok := row.Get("round").(float64)
			if !ok || n < 1 {
				continue
			}
			rounds[fileKey] = n
			if file, _ := row.Get("file").(string); file != "" && n >= 3 {
				w := get("review_rounds", row, "block", "file")
				prev, _ := w.row.Get("rounds").(float64)
				w.row.Set("rounds", math.Max(prev, n))
			}
		case "review.result":
			if rounds[fileKey] < 3 {
				continue
			}
			w := groups[rpWasteKey(row, "run")+":review_rounds:"+rpWasteKey(row, "block", "file")]
			if w == nil {
				continue
			}
			if ticket, _ := row.Get("ticket").(string); ticket != "" {
				key := rpWasteKey(row, "run", "ticket")
				if results[key] {
					continue
				}
				results[key] = true
			}
			w.measure(row, false)
		case "session", "session.background":
			if row.Get("usd_unknown") == true {
				w := get("usd_unknown", row, "block", "file", "role", "provider", "model")
				w.count++
				w.measure(row, false)
			}
			if row.Get("event") != "session" {
				continue
			}
			scope := rpWasteKey(row, "run", "block", "file", "content_hash", "packet_hash", "role", "level", "lens")
			prev := prior[scope]
			provider, pok := row.Get("provider").(string)
			model, mok := row.Get("model").(string)
			if prev.Get("status") == "timeout" && pok && mok && provider != "" && model != "" && prev.Get("provider") == provider && prev.Get("model") == model {
				w := get("same_model_timeout_retry", row, "block", "file", "role", "provider", "model")
				w.count++
				w.measure(prev, true)
			}
			prior[scope] = row
		}
	}
	out := []any{}
	for _, w := range groups {
		w.row.Set("minutesLost", nil)
		w.row.Set("usdLost", nil)
		if w.hasMinutes {
			w.row.Set("minutesLost", w.minutes)
		}
		if w.hasUSD {
			w.row.Set("usdLost", rpRoundUsd(w.usd))
		}
		if w.count > 0 {
			w.row.Set("count", float64(w.count))
		}
		switch w.row.Get("kind") {
		case "review_rounds":
			w.row.Set("evidence", fmt.Sprintf("file reached %.0f review rounds; measured time covers round 3 and later review results", w.row.Get("rounds")))
		case "usd_unknown":
			w.row.Set("evidence", fmt.Sprintf("%d session(s) have usd_unknown; USD loss is unknown, duration is observed exposure", w.count))
		case "same_model_timeout_retry":
			w.row.Set("evidence", fmt.Sprintf("%d timeout(s) followed by the same provider/model in the same session scope; loss covers the timed-out attempts", w.count))
		}
		out = append(out, w.row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].(ledger.Object), out[j].(ledger.Object)
		for _, f := range []string{"run", "block", "file", "kind", "fingerprint"} {
			x, _ := a.Get(f).(string)
			y, _ := b.Get(f).(string)
			if x != y {
				return strings.Compare(x, y) < 0
			}
		}
		return false
	})
	return out
}
