package main

import (
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

// closeRefutations lists hash-current signed advisory decisions separately
// from waivers. A refuted critical is never a review.waived event.
func closeRefutations(run, block string, rows []gatecheck.Row, key []byte, root string) []ledger.Object {
	out := []ledger.Object{}
	seen := map[string]bool{}
	for _, row := range rows {
		if row["event"] != "review.refuted" || row["run"] != run || row["block"] != block || !gatecheck.Verified(row, key) {
			continue
		}
		file, _ := row["file"].(string)
		finding, _ := row["finding"].(string)
		hash, err := gitx.ContentHash(root, file)
		if err != nil || hash != row["content_hash"] {
			continue
		}
		pair := file + "\x00" + finding
		if seen[pair] {
			continue
		}
		seen[pair] = true
		out = append(out, ledger.Object{{Key: "file", Value: file}, {Key: "finding", Value: finding}, {Key: "severity", Value: row["severity"]}, {Key: "content_hash", Value: hash}, {Key: "votes", Value: row["votes"]}})
	}
	return out
}
