package blockopen

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
	"testing"
)

func TestB1082SpeedSelection(t *testing.T) {
	for _, tc := range []struct {
		file, kind, level string
		explicit          bool
	}{{"app/Screen.kt", "trivial", "L0", false}, {"data/row.go", "code", "L2", false}, {"app/Screen.kt", "light", "L2", true}} {
		t.Run(tc.file+tc.level, func(t *testing.T) {
			f := newFitFixture(t)
			r, err := state.ReadRun(f.home, f.run)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := ledger.DecodeObject([]byte(`{"proof":{"tiers":{"high":{"paths":["data/**"]}}}}`))
			if err != nil {
				t.Fatal(err)
			}
			r.Set("mode", "mvp")
			r.Set("mvp_profile", mvp.Freeze(cfg))
			if err := state.SaveRun(f.home, r); err != nil {
				t.Fatal(err)
			}
			o := f.options(t, "# tiny\n")
			o.Owned = []string{tc.file}
			o.Level = "L1"
			o.Lines = int64(30)
			o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
			if tc.explicit {
				o.Level = "L2"
			} else {
				o.Decision = ledger.Object{{Key: "source", Value: "mvp"}, {Key: "question", Value: "lane"}, {Key: "answer", Value: "L1"}}
			}
			got, err := Open(o)
			if err != nil {
				t.Fatal(err)
			}
			if got.Block.Get("kind") != tc.kind || got.Block.Get("level") != tc.level {
				t.Fatalf("block=%v", got.Block)
			}
		})
	}
}
