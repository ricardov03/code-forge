package blockopen

import (
	"encoding/json"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
	"reflect"
	"strings"
	"testing"
)

func TestB841FeatureOpen(t *testing.T) {
	f := newFitFixture(t)
	r, err := state.ReadRun(f.home, f.run)
	if err != nil {
		t.Fatal(err)
	}
	r.Set("mode", "mvp")
	r.Set("mvp_profile", mvp.Freeze(ledger.Object{}))
	if err := state.SaveRun(f.home, r); err != nil {
		t.Fatal(err)
	}
	o := f.options(t, "# feature\n")
	o.Lines = int64(100)
	// Optional metadata is a data fixture so the base API can compile it;
	// proof must fail on missing behavior, not on a newly added Go field.
	if err := json.Unmarshal([]byte(`{"PartOf":"F1","FeatureParts":["B1","B2","B3"]}`), &o); err != nil {
		t.Fatal(err)
	}
	got, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	if got.Block.Get("part_of") != "F1" || got.Block.Get("kind") != "light" {
		t.Fatalf("part=%v", got.Block)
	}
	r, err = state.ReadRun(f.home, f.run)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(object(object(r.Get("mvp_features")).Get("F1")).Get("parts"), []any{"B1", "B2", "B3"}) {
		t.Fatal("membership not frozen")
	}
	o.ID = "B2"
	o.Owned = []string{"app/Other.kt"}
	if err := json.Unmarshal([]byte(`{"FeatureParts":["B2","B3"]}`), &o); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(o); err == nil || !strings.Contains(err.Error(), "membership is frozen") {
		t.Fatal("changed membership accepted")
	}
}
