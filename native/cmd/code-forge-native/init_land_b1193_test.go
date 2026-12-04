package main

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
)

// B1193: init writes land.after, land.max_file_mb and land.min_free_gb with
// their defaults, and a value already in the config stays.

var b1193NextEntry = regexp.MustCompile(`(?m)^(home:$|\S+ [-dl][-rwx]{9})`)

func TestB1193InitWritesLandDefaults(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	text := b939Config(t, side)
	// The file tree goes on with the next entry or the home part.
	if i := b1193NextEntry.FindStringIndex(text); i != nil {
		text = text[:i[0]]
	}
	cfg, _, err := config.ParseTextOrdered(text, ".code-forge.yml")
	if err != nil {
		t.Fatalf("init config does not parse: %v", err)
	}
	if issues := config.SchemaIssues(cfg, ""); len(issues) != 0 {
		t.Fatalf("init config fails the schema: %v", issues)
	}
	land, _ := cfg["land"].(map[string]any)
	if after, ok := land["after"].([]any); !ok || len(after) != 0 {
		t.Fatalf("land.after = %#v, want []", land["after"])
	}
	if land["max_file_mb"] != float64(5) || land["min_free_gb"] != float64(15) {
		t.Fatalf("land.max_file_mb = %#v, land.min_free_gb = %#v, want 5 and 15", land["max_file_mb"], land["min_free_gb"])
	}
	// The written values are the ones land and the disk guard use.
	if landBigFileLimit(cfg) != landBigFileLimit(map[string]any{}) || diskGuardMinGB(cfg) != diskGuardMinGB(map[string]any{}) {
		t.Fatalf("written land limits differ from the engine defaults: %d MB-bytes, %g GB", landBigFileLimit(cfg), diskGuardMinGB(cfg))
	}
}

func TestB1193InitKeepsLandValues(t *testing.T) {
	ex := ledger.Object{{Key: "land", Value: ledger.Object{
		{Key: "after", Value: []any{"sh scripts/notify.sh"}},
		{Key: "max_file_mb", Value: float64(0)},
		{Key: "min_free_gb", Value: float64(40)},
	}}}
	land, _ := initNewKeys(ex).Get("land").(ledger.Object)
	if got := land.Get("after"); !reflect.DeepEqual(got, []any{"sh scripts/notify.sh"}) {
		t.Fatalf("kept land.after = %#v", got)
	}
	if land.Get("max_file_mb") != float64(0) || land.Get("min_free_gb") != float64(40) {
		t.Fatalf("kept land.max_file_mb = %#v, land.min_free_gb = %#v", land.Get("max_file_mb"), land.Get("min_free_gb"))
	}
	// A land section that is not a map is left alone.
	if got := initNewKeys(ledger.Object{{Key: "land", Value: "off"}}).Get("land"); got != nil {
		t.Fatalf("non-map land section rewritten: %#v", got)
	}
}
