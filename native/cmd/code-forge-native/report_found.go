package main

import (
	"sort"

	"github.com/ricardov03/code-forge/native/ledger"
)

// rpFound uses ledger snapshots, not run records: seen is cumulative, so a
// duplicate row replaces its predecessor rather than adding its count again.
// Fingerprints are scoped to a run, like autopilot found's deduplication.
func rpFound(rows []ledger.Object) []any {
	groups := map[string]ledger.Object{}
	closed := map[string]bool{}
	for _, row := range rows {
		run, _ := row.Get("run").(string)
		block, _ := row.Get("block").(string)
		key := run + "\x00" + block
		switch row.Get("event") {
		case "block.close", "block.human_pass", "block.human_checks_cleared":
			closed[key] = true
		case "dispatch", "block.stop", "block.awaiting_human_check", "human_check.reopened":
			closed[key] = false
		}
		fp, _ := row.Get("fingerprint").(string)
		if row.Get("event") != "autopilot.found" || fp == "" {
			continue
		}
		groupKey := run + "\x00" + fp
		out := ledger.Object{{Key: "run", Value: rpOrDefault(rpGet(row, "run"), nil)}, {Key: "fingerprint", Value: fp}}
		for _, name := range []string{"finding", "title", "source", "block"} {
			out.Set(name, rpOrDefault(rpGet(row, name), nil))
		}
		seen, ok := row.Get("seen").(float64)
		if !ok || seen < 1 {
			seen = 1
		}
		if prev, ok := groups[groupKey].Get("seen").(float64); ok && prev > seen {
			seen = prev
		}
		out.Set("seen", seen)
		labels := []string{}
		if list, ok := row.Get("labels").([]any); ok {
			for _, v := range list {
				if s, ok := v.(string); ok {
					labels = append(labels, s)
				}
			}
		}
		sort.Strings(labels)
		list := []any{}
		for _, label := range labels {
			if len(list) == 0 || list[len(list)-1] != label {
				list = append(list, label)
			}
		}
		out.Set("labels", list)
		out.Set("state", "open")
		if row.Get("state") == "queued" {
			out.Set("state", "queued")
		}
		groups[groupKey] = out
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := []any{}
	for _, key := range keys {
		row := groups[key]
		run, _ := row.Get("run").(string)
		block, _ := row.Get("block").(string)
		if block != "" && closed[run+"\x00"+block] {
			row.Set("state", "fixed")
		}
		out = append(out, row)
	}
	return out
}
