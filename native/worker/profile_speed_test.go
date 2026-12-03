package worker

import (
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/state"
	"testing"
)

func TestB1082MVPFrozenRouting(t *testing.T) {
	for _, high := range []bool{false, true} {
		name := "low"
		if high {
			name = "high"
		}
		t.Run(name, func(t *testing.T) {
			fx, w, calls, _ := b1046Fixture(t, `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"},"L3":{"model":"claude-x","provider":"anthropic"}}}`, false)
			spawn := w.ReviewSession
			var lastHeads []any
			w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
				res, err := spawn(o)
				if err != nil {
					return res, err
				}
				answer := func() ledger.Object { a, _ := res.Get("answer").(ledger.Object); return a }()
				if o.Role == "judge" {
					answer.Set("reviewed_hunks", lastHeads)
					res.Set("answer", answer)
				} else {
					lastHeads, _ = answer.Get("reviewed_hunks").([]any)
				}
				return res, nil
			}
			cfg, err := ledger.DecodeObject([]byte(`{"proof":{"tiers":{"high":{"paths":[]}}}}`))
			if err != nil {
				t.Fatal(err)
			}
			if high {
				cfg, _ = ledger.DecodeObject([]byte(`{"proof":{"tiers":{"high":{"paths":["b.txt"]}}}}`))
			}
			// Freeze the actual worker configuration plus its configured path floor.
			full := mvpCfgObject(t, w.Cfg)
			full.Set("proof", cfg.Get("proof"))
			rec, err := state.ReadRun(fx.home, "r1")
			if err != nil {
				t.Fatal(err)
			}
			rec.Set("mode", "mvp")
			rec.Set("mvp_profile", mvp.Freeze(full))
			// A later config snapshot deliberately removes the floor and raises rounds.
			current := mvpCfgObject(t, w.Cfg)
			current.Set("review", ledger.Object{{Key: "max_rounds_low_risk", Value: 99.0}})
			data, err := ledger.Stringify(current, false)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := ledger.ParseRow(data)
			if err != nil {
				t.Fatal(err)
			}
			hash := config.Hash(plain)
			rec.Set("config", ledger.Object{{Key: "hash", Value: hash}, {Key: "snapshots", Value: ledger.Object{{Key: hash, Value: current}}}, {Key: "pins", Value: ledger.Object{}}})
			if err := state.SaveRun(fx.home, rec); err != nil {
				t.Fatal(err)
			}
			effective, bad, err := w.configFor("", false)
			if err != nil || bad {
				t.Fatalf("config=%v bad=%v", err, bad)
			}
			if effective["review"].(map[string]any)["max_rounds_low_risk"] != 2.0 {
				t.Fatalf("round cap=%v", effective)
			}
			first := b1046Ticket(t, fx, w, "a.txt")
			second := b1046Ticket(t, fx, w, "b.txt")
			if first.Get("approved") != true || second.Get("approved") != true {
				t.Fatalf("outcomes=%v %v", first, second)
			}
			if high {
				if first.Get("review_scope") == "block_diff" || second.Get("review_scope") == "block_diff" || *calls < 2 {
					t.Fatalf("high used shortcut: %v %v calls=%d", first, second, *calls)
				}
			} else if first.Get("review_scope") != "block_diff" || *calls != 1 {
				t.Fatalf("low lost frozen review: %v calls=%d", first, *calls)
			}
		})
	}
}

func mvpCfgObject(t *testing.T, cfg map[string]any) ledger.Object {
	t.Helper()
	data, err := ledger.Stringify(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	o, err := ledger.DecodeObject(data)
	if err != nil {
		t.Fatal(err)
	}
	return o
}
