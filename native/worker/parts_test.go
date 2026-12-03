package worker

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"strings"
	"testing"
)

func TestB841FeatureFullReview(t *testing.T) {
	// A grouped part still goes through the existing profile review. The
	// feature marker is absent: membership must never bypass that review.
	partFX, partWorker, partCalls, _ := b1046Fixture(t, b545Cfg, false)
	partRecord, err := state.ReadRun(partFX.home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	partBlocks, _ := partRecord.Get("blocks").(ledger.Object)
	partEntry, _ := partBlocks.Get("L").(ledger.Object)
	partEntry.Set("part_of", "F1")
	partBlocks.Set("L", partEntry)
	partRecord.Set("blocks", partBlocks)
	if err := state.SaveRun(partFX.home, partRecord); err != nil {
		t.Fatal(err)
	}
	partOutcome := b1046Ticket(t, partFX, partWorker, "a.txt")
	if partOutcome.Get("approved") != true || partOutcome.Get("review_scope") != "block_diff" || *partCalls != 1 {
		t.Fatalf("part review skipped: %v calls=%d", partOutcome, *partCalls)
	}
	fx, w, calls, packets := b1046Fixture(t, b545Cfg, false)
	rec, err := state.ReadRun(fx.home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	blocks, _ := rec.Get("blocks").(ledger.Object)
	entry, _ := blocks.Get("L").(ledger.Object)
	entry.Set("kind", "code")
	entry.Set("feature_review", true)
	entry.Set("status", "closed")
	blocks.Set("L", entry)
	rec.Set("blocks", blocks)
	if err := state.SaveRun(fx.home, rec); err != nil {
		t.Fatal(err)
	}
	first := b1046Ticket(t, fx, w, "a.txt")
	second := b1046Ticket(t, fx, w, "b.txt")
	if first.Get("approved") != true || second.Get("approved") != true || first.Get("review_scope") != "block_diff" || *calls != 1 {
		t.Fatalf("feature review: %v %v calls=%d", first, second, *calls)
	}
	if len(*packets) != 1 || !strings.Contains((*packets)[0], "### a.txt") || !strings.Contains((*packets)[0], "### b.txt") || !strings.Contains((*packets)[0], "ONE full session") {
		t.Fatal("not one whole feature packet")
	}
}
