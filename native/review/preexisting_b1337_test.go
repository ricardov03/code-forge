package review

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func b1337StaleMessageRepo(t *testing.T) (root, base string) {
	t.Helper()
	root = t.TempDir()
	b1210Git(t, root, "init", "-q")
	file := filepath.Join(root, "app.go")
	if err := os.WriteFile(file, []byte("package app\nconst Limit = 2\nconst Message = \"limit is 2\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b1210Git(t, root, "add", "app.go")
	b1210Git(t, root, "commit", "-q", "-m", "base")
	base = b1210Git(t, root, "rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("package app\nconst Limit = 3\nconst Message = \"limit is 2\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, base
}

func TestB1337StaleOldLineBelongsToBlock(t *testing.T) {
	root, base := b1337StaleMessageRepo(t)
	for _, tc := range []struct {
		name    string
		present bool
		value   any
	}{{"false", true, false}, {"missing", false, nil}, {"null", true, nil}} {
		t.Run(tc.name, func(t *testing.T) {
			f := b1210Finding("stale-message", "app.go", 3, 3, "warning")
			f.Delete("true_at_base")
			if tc.present {
				f.Set("true_at_base", tc.value)
			}
			kept, pre := SplitPreExisting(root, base, []any{f})
			if len(kept) != 1 || len(pre) != 0 {
				t.Fatalf("stale message: want 1 kept, 0 pre-existing; got %d kept, %d pre-existing", len(kept), len(pre))
			}
			if asObject(kept[0]).Get("id") != "stale-message" || f.Get("pre_existing") != nil {
				t.Fatalf("kept finding changed: %v", kept)
			}
		})
	}
}

func TestB1337OldBugStaysPreExisting(t *testing.T) {
	root, base := b1337StaleMessageRepo(t)
	f := b1210Finding("old-bug", "app.go", 3, 3, "warning")
	f.Set("true_at_base", true)
	kept, pre := SplitPreExisting(root, base, []any{f})
	if len(kept) != 0 || len(pre) != 1 {
		t.Fatalf("old bug: want 0 kept, 1 pre-existing; got %d kept, %d pre-existing", len(kept), len(pre))
	}
	if got := asObject(pre[0]); got.Get("id") != "old-bug" || got.Get("pre_existing") != true || got.Get("true_at_base") != true {
		t.Fatalf("pre-existing finding lost its identity or tags: %v", got)
	}
	if f.Get("pre_existing") != nil {
		t.Fatalf("split mutated its input: %v", f)
	}
}

func TestB1337SchemaTrueAtBase(t *testing.T) {
	for _, tc := range []struct {
		name    string
		present bool
		value   any
		valid   bool
	}{{"true", true, true, true}, {"false", true, false, true}, {"null", true, nil, true}, {"missing", false, nil, true}, {"string", true, "true", false}, {"number", true, 1.0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := b1210Finding("F1", "app.go", 3, 3, "warning")
			f.Delete("true_at_base")
			if tc.present {
				f.Set("true_at_base", tc.value)
			}
			answer := ledger.Object{{Key: "passed", Value: false}, {Key: "summary", Value: "message is stale"},
				{Key: "reviewed_hunks", Value: []any{}}, {Key: "findings", Value: []any{f}}}
			session := ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer},
				{Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: 200.0}}}}
			got := ValidateReview(session, nil, DefaultMinTokensOut)
			if got.OK != tc.valid || (!tc.valid && got.Reason != "schema") {
				t.Fatalf("true_at_base=%v: want valid=%v; got %+v", tc.value, tc.valid, got)
			}
		})
	}
}
