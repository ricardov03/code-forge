package main

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"testing"
)

func TestB1048RepeatReviewReport(t *testing.T) {
	rows := []ledger.Object{{{Key: "event", Value: "review.repeat"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}}}
	counts, _ := rpBuild(rows).sections.Get("review_cache").(ledger.Object)
	if counts.Get("re_reviews") != float64(1) {
		t.Fatalf("repeat review missing: %v", counts)
	}
}
