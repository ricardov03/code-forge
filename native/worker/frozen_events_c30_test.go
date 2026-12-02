package worker

import (
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
)

func TestC30FrozenPreservesLightReservationsAndCap(t *testing.T) {
	fx, w, calls, _ := b1046Fixture(t, b545Cfg, false)
	spawn := w.ReviewSession
	w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
		res, err := spawn(o)
		if err == nil && o.RowExtra.Get("review_scope") == "block_diff" {
			answer := res.Get("answer").(ledger.Object)
			answer.Delete("resolved")
			res.Set("answer", answer)
		}
		return res, err
	}
	for attempt := 1; attempt <= 3; attempt++ {
		out := b1046Ticket(t, fx, w, "a.txt")
		if attempt < 3 && (out.Get("status") != "unavailable" || out.Get("reason") != "file-check-schema") {
			t.Fatalf("missing checks must fail closed: %s", mustJSON(t, out))
		}
		if attempt == 3 && (out.Get("approved") != true || out.Get("review_scope") == "block_diff") {
			t.Fatalf("third attempt must use per-file review: %s", mustJSON(t, out))
		}
	}
	reservations, frozen := 0, 0
	for _, row := range b1047Rows(t, w) {
		switch row.Get("event") {
		case "review.light_batch":
			reservations++
			if row.Get("round") != float64(reservations) || row.Get("signature") == nil {
				t.Fatalf("lost light reservation contract: %s", mustJSON(t, row))
			}
		case "review.frozen":
			frozen++
			if reservations != frozen || row.Get("tree_sha") == nil || row.Get("review_session") == nil {
				t.Fatalf("frozen event must follow its reservation: %s", mustJSON(t, row))
			}
		}
	}
	if reservations != 2 || frozen != 2 || *calls != 3 {
		t.Fatalf("reservations=%d frozen=%d sessions=%d", reservations, frozen, *calls)
	}
}
