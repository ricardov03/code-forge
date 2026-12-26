package review

import (
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// TestB1408JudgedFindingKeepsTrueAtBase: the judge's true_at_base decides
// where a finding on an unchanged line goes, whatever the reviewers said.
func TestB1408JudgedFindingKeepsTrueAtBase(t *testing.T) {
	useRepoLenses(t)
	consensus := b1404Cfg()
	consensus["review"] = map[string]any{"multimodel": true, "second_levels": map[string]any{"L2": map[string]any{"provider": "codex", "model": "mc"}}}
	answer := func(present bool, value any) ledger.Object {
		f := b1210Finding("F1", "app.go", 3, 3, "warning")
		f.Delete("true_at_base")
		if present {
			f.Set("true_at_base", value)
		}
		session := okSession()
		body := session.Get("answer").(ledger.Object)
		body.Set("passed", false)
		body.Set("findings", []any{f})
		session.Set("answer", body)
		return session
	}
	for mode, cfg := range map[string]map[string]any{"dual": b1404Cfg(), "consensus": consensus} {
		for _, tc := range []struct {
			name    string
			present bool
			value   any
			filed   bool
		}{{"true", true, true, true}, {"false", true, false, false}, {"null", true, nil, false}, {"missing", false, nil, false}} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				root, base := b1337StaleMessageRepo(t)
				risk := 2.0
				in := Input{RepoRoot: root, File: "app.go", Base: base, Cfg: cfg, Risk: &risk, WorkDir: filepath.Join(t.TempDir(), "w")}
				rows := []ledger.Object{}
				state, err := RunRound(NewFileState("app.go", "L2", false), LoopDeps{RepoRoot: root, Input: in, Cfg: cfg,
					WriteRow: func(row ledger.Object) error { rows = append(rows, row); return nil },
					Review: func() (ledger.Object, error) {
						run := runEngine(t, in, []any{answer(true, !tc.filed), answer(true, !tc.filed), answer(tc.present, tc.value)}, true)
						if run.err == nil && (len(run.spawns) != 3 || run.spawns[2].Get("role") != "judge") {
							t.Fatalf("want two reviewers and a judge, got %d spawns: %s", len(run.spawns), mustJSON(t, run.result))
						}
						return run.result, run.err
					},
				}, "full")
				if err != nil {
					t.Fatal(err)
				}
				open, pre := b1210OpenIDs(state), b1210Events(rows, "review.pre_existing")
				if tc.filed && (len(open) != 0 || len(pre) != 1 || pre[0].Get("finding") != "F1") {
					t.Fatalf("an old bug the judge kept opened a round: open=%v pre-existing=%v", open, pre)
				}
				if !tc.filed && (len(open) != 1 || open[0] != "F1" || len(pre) != 0) {
					t.Fatalf("a finding of the block was filed as old: open=%v pre-existing=%v", open, pre)
				}
			})
		}
	}
}
