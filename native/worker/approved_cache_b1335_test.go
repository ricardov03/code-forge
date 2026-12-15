package worker

import (
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/reviewcache"
)

func TestB1335LegacyStaleApprovalIsCacheMiss(t *testing.T) {
	for _, mode := range []string{"legacy", "no-block", "open", "resolved", "null-outcome", "none", "other-run", "other-block", "other-file", "other-round"} {
		t.Run(mode, func(t *testing.T) {
			clock := fixedNow
			fx, w, _ := b497Fixture(t, &clock)
			fields := reviewcache.Fields{Content: sha("hello\nworld\n")}
			p := &enginePlan{ticket: FixLoopTicket{Block: "B1", File: "a.txt", ContentHash: fields.Content}}
			approval, err := w.signObject(ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.txt"}, {Key: "content_hash", Value: fields.Content}, {Key: "round", Value: float64(1)}})
			if err != nil {
				t.Fatal(err)
			}
			if err := w.writeRow(approval); err != nil {
				t.Fatal(err)
			}
			stale := ledger.Object{{Key: "event", Value: "review.stale_finding"}, {Key: "run", Value: "r1"}, {Key: "file", Value: "a.txt"}, {Key: "round", Value: float64(1)}}
			if mode != "no-block" {
				stale.Set("block", "B1")
			}
			switch mode {
			case "open", "resolved":
				stale.Set("outcome", mode)
			case "null-outcome":
				stale.Set("outcome", nil)
			case "other-run":
				stale.Set("run", "r0")
			case "other-block":
				stale.Set("block", "B2")
			case "other-file":
				stale.Set("file", "b.txt")
			case "other-round":
				stale.Set("round", float64(2))
			}
			if mode != "none" {
				if err := w.writeRow(stale); err != nil {
					t.Fatal(err)
				}
			}
			want := mode != "legacy" && mode != "no-block"
			store := reviewcache.Store{Root: fx.root}
			w.storeApproval(p, fields)
			if _, ok := store.Get(fields); ok != want {
				t.Errorf("storeApproval cached=%v, want %v", ok, want)
			}
			// Seed an authentic pre-upgrade cache entry even when new storage refuses it.
			if err := store.Put(fields, approval.Map(), w.Key); err != nil {
				t.Fatal(err)
			}
			w.RunID = "r2" // the stale row is in the source run, not the consumer run
			if _, hit := w.reuseApproval(p, fields); hit != want {
				t.Errorf("reuseApproval hit=%v, want %v", hit, want)
			}
			rows, err := w.readObjects()
			if err != nil {
				t.Fatal(err)
			}
			hits := 0
			for _, row := range rows {
				if row.Get("event") == "review.approved" && row.Get("source") == "cache" {
					hits++
				}
			}
			expected := 0
			if want {
				expected = 1
			}
			if hits != expected {
				t.Fatalf("cache approval rows=%d, want %d", hits, expected)
			}
		})
	}
}
