package blockopen

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
	"testing"
)

func TestB840ProfileOpen(t *testing.T) {
	for _, tc := range []struct{ file, kind, level string }{{"app/Screen.kt", "light", "L1"}, {"data/row.go", "code", "L2"}, {"auth/login.go", "code", "L2"}} {
		t.Run(tc.file, func(t *testing.T) {
			f := newFitFixture(t)
			r, _ := state.ReadRun(f.home, f.run)
			cfg, _ := ledger.DecodeObject([]byte(`{"proof":{"tiers":{"high":{"paths":["data/**"]}}}}`))
			r.Set("mode", "mvp")
			r.Set("mvp_profile", mvp.Freeze(cfg))
			if err := state.SaveRun(f.home, r); err != nil {
				t.Fatal(err)
			}
			o := f.options(t, "# MVP\n")
			o.Owned = []string{tc.file}
			o.Level = "L0"
			o.Lines = int64(30)
			selected, _, _, pickErr := PickLevel(f.home, f.run, o.ID, map[string]any{"owned": o.Owned, "lines": "30"}, r, nil)
			if pickErr != nil || selected != tc.level {
				t.Fatalf("pick=%s err=%v", selected, pickErr)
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
