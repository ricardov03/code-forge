package worker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestC30FrozenRoundRiskTelemetry(t *testing.T) {
	for _, risk := range []float64{0, 0.5} {
		t.Run(fmt.Sprint(risk), func(t *testing.T) {
			fx, w, calls, _ := b1046Fixture(t, b545Cfg, false)
			if risk != 0 {
				server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
					out.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(out, `{"answers":{"risk":{"type":"score","score":%v}}}`, risk)
				}))
				defer server.Close()
				w.JevKey, w.JevOpts.URL = "test-key", server.URL
			}
			out := b1046Ticket(t, fx, w, "a.txt")
			if out.Get("approved") != true || out.Get("review_scope") != "block_diff" || *calls != 1 {
				t.Fatalf("frozen control: calls=%d %s", *calls, mustJSON(t, out))
			}
			rows, err := w.readObjects()
			if err != nil {
				t.Fatal(err)
			}
			rounds := 0
			for _, row := range rows {
				if row.Get("event") == "review.round" {
					if row.Get("risk") != risk || row.Get("round") != 1.0 || !verified(row, w.Key) {
						t.Fatalf("round must retain the measured risk: %s", mustJSON(t, row))
					}
					rounds++
				}
			}
			if rounds != 2 {
				t.Fatalf("expected each file's measured round, got %d", rounds)
			}
		})
	}
}
