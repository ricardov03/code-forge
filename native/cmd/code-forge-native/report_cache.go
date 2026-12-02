package main

import "github.com/ricardov03/code-forge/native/ledger"

func rpReviewCache(rows []ledger.Object) ledger.Object {
	repeats, hits := 0.0, 0.0
	for _, row := range rows {
		if row.Get("event") == "review.repeat" {
			repeats++
		}
		if row.Get("event") == "review.approved" && row.Get("source") == "cache" {
			hits++
		}
	}
	return ledger.Object{{Key: "re_reviews", Value: repeats}, {Key: "hits", Value: hits}}
}
