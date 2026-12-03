package mvp

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"testing"
)

func TestB1082FrozenPolicy(t *testing.T) {
	cfg, err := ledger.DecodeObject([]byte(`{"proof":{"tiers":{"high":{"paths":["data/**"]}}},"review":{"max_rounds_low_risk":9}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := ledger.Object{{Key: "mode", Value: "mvp"}, {Key: "mvp_profile", Value: Freeze(cfg)}}
	changed := map[string]any{"proof": map[string]any{}, "review": map[string]any{"max_rounds_low_risk": 99.0}, "provider": "new-provider"}
	effective := ReviewConfig(r, changed)
	if effective["provider"] != "new-provider" || effective["review"].(map[string]any)["max_rounds_low_risk"] != 2.0 {
		t.Fatalf("policy=%v", effective)
	}
	paths := effective["proof"].(map[string]any)["tiers"].(map[string]any)["high"].(map[string]any)["paths"].([]any)
	if len(paths) != 1 || paths[0] != "data/**" {
		t.Fatalf("paths=%v", paths)
	}
	if changed["review"].(map[string]any)["max_rounds_low_risk"] != 99.0 {
		t.Fatal("mutated caller")
	}
}
