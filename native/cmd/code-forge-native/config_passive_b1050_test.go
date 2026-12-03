package main

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestB1050PassiveFrozenAndConfig(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	before := ledger.Object{{Key: "review", Value: ledger.Object{{Key: "passive", Value: []any{"notes/**"}}, {Key: "session_timeout_s", Value: float64(100)}}}}
	after := ledger.Object{{Key: "review", Value: ledger.Object{{Key: "passive", Value: []any{"**"}}, {Key: "session_timeout_s", Value: float64(200)}}}}
	if changed := immutableChangesGo(before, after); !slices.Contains(changed, "review.passive") {
		t.Fatalf("passive paths mutable: %v", changed)
	}
	if same := immutableChangesGo(before, before); len(same) != 0 {
		t.Fatalf("same snapshot rejected: %v", same)
	}
	retained, ok := reviewOnlyReloadGo(before, after, []string{"review.passive"})
	if !ok || retained == nil || len(immutableChangesGo(before, retained)) != 0 {
		t.Fatalf("review recovery changed passive paths: %v %v", retained, ok)
	}
	review, _ := retained.Get("review").(ledger.Object)
	if review.Get("session_timeout_s") != float64(200) {
		t.Fatalf("recovery timeout not applied: %v", retained)
	}
	// B845 added a trailing MVP section to the shared fixture.
	old := strings.Replace(b791Old, "review:\n", "review:\n  passive: [notes/**] # owner paths\n", 1)
	_, repo := smallProject(t, old)
	file := filepath.Join(repo, ".code-forge.yml")
	checkSmallCases(t, []smallCase{{[]string{"config", "fix"}, 0, b791Fix + file + ": fixed (1 rule); run code-forge validate to check it\n", ""}})
	b791Unchanged(t, file, strings.Replace(old, "    invariants: scripts/inv.sh # old\n", "", 1))
	for _, existing := range []string{"", "version: 1\nreview:\n  passive: [notes/**]\n"} {
		var setup func(string)
		if existing != "" {
			setup = b527Files(map[string]string{".code-forge.yml": existing})
		}
		side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, setup)
		want := "passive: []"
		if existing != "" {
			want = "notes/**"
		}
		if side.code != 0 || !strings.Contains(b939Config(t, side), want) {
			t.Fatalf("passive config: %d %s", side.code, b939Config(t, side))
		}
	}
}
