package worker

import (
	"crypto/subtle"
	"os"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// authenticatedBench verifies against the row's own run signer, so results from
// a previous benchmark run can inform a later review run. State validates run
// ids, signer permissions and key length before computing the expected MAC.
func authenticatedBench(row map[string]any) bool {
	run, _ := row["run"].(string)
	mac, _ := row["mac"].(string)
	if run == "" || len(mac) != 64 {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	expected, err := state.SignRow(home, run, ledger.ObjectFromMap(row))
	if err != nil {
		return false
	}
	want, _ := expected.Get("mac").(string)
	return subtle.ConstantTimeCompare([]byte(mac), []byte(want)) == 1
}
func reviewerBenchKey(provider, model, effort string) string {
	return provider + "/" + model + "/" + effort + "/L2"
}

func applyBenchRecallStats(rows []any, stats map[string]*modelStat, now time.Time) {
	latest := map[string]float64{}
	for _, raw := range rows {
		r, ok := obj(raw)
		if !ok || r["event"] != "bench.review" || r["level"] != "L2" {
			continue
		}
		at, valid, err := dateParse(r["ts"])
		if err != nil || !valid || at > float64(now.UnixMilli()) || at < float64(now.Add(-14*24*time.Hour).UnixMilli()) {
			continue
		}
		recall, ok := r["recall"].(float64)
		if !ok || recall < 0 || recall > 1 {
			continue
		}
		cases, ok := r["cases"].(float64)
		if !ok || cases <= 0 || r["unavailable"] != float64(0) {
			continue
		}
		provider, _ := r["provider"].(string)
		model, _ := r["model"].(string)
		effort, _ := r["effort"].(string)
		if provider == "" || model == "" || !authenticatedBench(r) {
			continue
		}
		key := reviewerBenchKey(provider, model, effort)
		if old, ok := latest[key]; ok && old > at {
			continue
		}
		latest[key] = at
		s := stats[model]
		if s == nil {
			s = &modelStat{}
			stats[model] = s
		}
		if s.benchRecall == nil {
			s.benchRecall = map[string]float64{}
		}
		s.benchRecall[key] = recall
	}
}
