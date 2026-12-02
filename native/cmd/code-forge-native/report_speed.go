package main

import (
	"math"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Keep measured round high-water marks by the risk observed for that file.
// Missing risk is never inferred from a fixture, a lane name or a round cap.
func rpRoundsByRisk(rows []ledger.Object) ledger.Object {
	risks := map[string]float64{}
	out := ledger.Object{}
	for _, row := range rows {
		prefix := rpTemplate(rpGet(row, "run")) + "/" + rpTemplate(rpGet(row, "block")) + "/"
		if rpIs(row, "event", "dispatch") {
			for key := range risks {
				if strings.HasPrefix(key, prefix) {
					delete(risks, key)
				}
			}
		}
		key := prefix + rpTemplate(rpGet(row, "file"))
		if rpIs(row, "event", "review.plan") {
			delete(risks, key)
		}
		if rpIs(row, "event", "review.plan") || rpIs(row, "event", "review.round") {
			if risk, ok := row.Get("risk").(float64); ok && !math.IsNaN(risk) && risk >= 0 && risk <= 3 {
				risks[key] = risk
			}
		}
		if !rpIs(row, "event", "review.round") && !rpIs(row, "event", "review.done") {
			continue
		}
		risk, known := risks[key]
		round, measured := row.Get("round").(float64)
		file, hasFile := row.Get("file").(string)
		if !known || !measured || math.IsNaN(round) || math.IsInf(round, 0) || round < 0 || !hasFile || file == "" {
			continue
		}
		bucket, _ := out.Get(rpJSNum(risk)).(ledger.Object)
		prev, _ := bucket.Get(key).(float64)
		bucket.Set(key, max(prev, round))
		out.Set(rpJSNum(risk), bucket)
	}
	return out
}
