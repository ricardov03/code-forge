package gates

import (
	"reflect"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1138RelatedScopeRetainsAllChanges(t *testing.T) {
	changed := []string{"a/source.go", "z/source.go"}
	old := map[string]any{changed[0]: "old", changed[1]: "old"}
	current := ledger.Object{{Key: changed[0], Value: "new"}, {Key: changed[1], Value: "new"}}
	related := []string{"checks/related_test.go"}
	listed := append(append([]string{}, changed...), related...)
	for _, threshold := range []int{50, 1} {
		scope := ChangedEmptyGraph(old, current, Scope{Kind: "related", Files: related}, listed, threshold)
		if !reflect.DeepEqual(scope.Changed, changed) {
			t.Fatalf("threshold %d: changed=%v, want every source %v", threshold, scope.Changed, changed)
		}
		if threshold == 50 && !reflect.DeepEqual(scope.Files, related) {
			t.Fatalf("fallback tests=%v, want %v", scope.Files, related)
		}
	}
	// Related test selection never discards an independently supplied source set.
	plan := Plan{Commands: map[string]*Command{"types": {Argv: []string{"go", "vet", "{changed_files}"}}}}
	items, err := prepare(plan, Scope{Kind: "related", Files: related, Changed: changed})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, item := range items {
		if item.name == "types" {
			seen++
			if !reflect.DeepEqual(item.argv, append([]string{"go", "vet"}, changed...)) {
				t.Fatalf("types argv=%v", item.argv)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("types row count=%d, want 1", seen)
	}
}
