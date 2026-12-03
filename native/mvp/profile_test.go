package mvp

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"reflect"
	"testing"
)

func TestB840ProfileFrozen(t *testing.T) {
	cfg, err := ledger.DecodeObject([]byte(`{"proof":{"tiers":{"high":{"paths":["data/**"]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := ledger.Object{{Key: "mode", Value: "mvp"}, {Key: "mvp_profile", Value: Freeze(cfg)}}
	cfg.Set("proof", ledger.Object{})
	copy, ok := Config(r)
	if !ok {
		t.Fatal("missing profile config")
	}
	copy.Set("proof", ledger.Object{})
	frozen, ok := Config(r)
	if !ok || !reflect.DeepEqual(obj(obj(obj(frozen.Get("proof")).Get("tiers")).Get("high")).Get("paths"), []any{"data/**"}) {
		t.Fatalf("frozen=%v", frozen)
	}
	for _, tc := range []struct{ file, kind, level string }{{"ui/card.go", "light", "L1"}, {"data/row.go", "code", "L2"}, {"auth/login.go", "code", "L2"}, {"money/total.go", "code", "L2"}, {"migrations/001.sql", "code", "L2"}, {"src/**", "code", "L2"}} {
		k, l := Select(r, []string{tc.file}, 30, "code", "L0")
		if k != tc.kind || l != tc.level {
			t.Fatalf("%s: %s %s", tc.file, k, l)
		}
	}
}
