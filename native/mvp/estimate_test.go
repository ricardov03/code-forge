package mvp

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/ledger"
	"testing"
)

func TestB842Estimates(t *testing.T) {
	for _, c := range []struct{ lines, want int }{{0, 8}, {80, 8}, {81, 9}, {200, 20}, {900, 45}} {
		if got := EstimateBlock(c.lines, nil); got.Minutes != c.want || got.Source != "default" {
			t.Fatalf("%d: %+v", c.lines, got)
		}
	}
	samples := []Sample{{100, 20}, {100, 20}, {100, 20}, {100, 20}}
	if got := EstimateBlock(100, samples); got.Source != "default" {
		t.Fatalf("four blocks: %+v", got)
	}
	samples = append(samples, Sample{100, 20})
	if got := EstimateBlock(125, samples); got.Source != "pace" || got.Minutes != 25 {
		t.Fatalf("five blocks: %+v", got)
	}
	samples = append(samples, Sample{0, 0})
	if got := EstimateBlock(125, samples); got.Minutes != 25 {
		t.Fatalf("invalid sample: %+v", got)
	}
}
func TestB842LedgerPace(t *testing.T) {
	rows := []ledger.Object{}
	for i := 0; i < 5; i++ {
		rows = append(rows, ledger.Object{{Key: "run", Value: "r"}, {Key: "block", Value: fmt.Sprint(i)}, {Key: "event", Value: "dispatch"}, {Key: "ts", Value: "2026-12-03T00:00:00Z"}, {Key: "lines_forecast", Value: float64(100)}}, ledger.Object{{Key: "run", Value: "r"}, {Key: "block", Value: fmt.Sprint(i)}, {Key: "event", Value: "block.close"}, {Key: "ts", Value: "2026-12-03T00:20:00Z"}})
	}
	if got := EstimateBlock(150, SamplesFromLedger(rows)); got.Source != "pace" || got.Minutes != 30 {
		t.Fatalf("ledger pace: %+v", got)
	}
	rows = append(rows, ledger.Object{{Key: "run", Value: "r"}, {Key: "block", Value: "0"}, {Key: "event", Value: "dispatch"}, {Key: "ts", Value: "2026-12-03T01:00:00Z"}})
	if got := EstimateBlock(150, SamplesFromLedger(rows)); got.Source != "default" {
		t.Fatalf("open block counted: %+v", got)
	}
}
