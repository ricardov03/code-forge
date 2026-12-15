package review

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// TestB545MarkdownSectionsMatchNode checks the original section cases and
// B1019 Go behaviour for formerly oversized sections: split them into bounded
// paragraph/diff-line parts and approve only after every part passes. Only
// those former split_required goldens are recorded from Go; the remaining
// results, rows, packets and work directories retain their Node recordings.
func TestB545MarkdownSectionsMatchNode(t *testing.T) {
	b545MatchNode(t, "b545_md_fixture.json", "b545_md_golden.json")
}

// TestB545DualConsensusMatchNode: risk 2+ runs two blind lenses (A, B) and an
// L3 judge, and review.multimodel runs two full reviewers on two providers
// (review.second_levels / second_provider, the second ladder without the
// first provider) and the judge, like Node's reviewFile: the judge packet
// (both reports, the hunk list, the diff with review.judge_sees_diff), a
// failed lens ending the file before the judge, a failed judge, the four
// consensus refusals before any session, single_reviewer_max_risk and the
// docs-kind rule. Result, rows, packet text and work dir match Node (goldens:
// Node's reviewFile on the same repository).
func TestB545DualConsensusMatchNode(t *testing.T) {
	b545MatchNode(t, "b545_dual_fixture.json", "b545_dual_golden.json")
}

// B1036 added the found[] paragraph to the lens (+97/98 tokens): lens text
// and token counts are recorded from Go, and the Markdown fixtures raise
// full_in by 98 (md-group-too-big by 97) so section packing stays Node's.
func b545MatchNode(t *testing.T, fixtureName, goldenName string) {
	useRepoLenses(t)
	fxRaw := readOrdered(t, fixtureName)
	fx := fixture{Commit: map[string]string{}, After: map[string]string{}}
	for key, dst := range map[string]map[string]string{"commit": fx.Commit, "after": fx.After} {
		for _, f := range fxRaw.Get(key).(ledger.Object) {
			dst[f.Key] = f.Value.(string)
		}
	}
	repo := buildRepo(t, fx)
	golden := readOrdered(t, goldenName).Get("cases").(ledger.Object)
	cases := fxRaw.Get("cases").([]any)
	if len(cases) != len(golden) {
		t.Fatalf("cases %d, golden %d", len(cases), len(golden))
	}
	for _, raw := range cases {
		c := raw.(ledger.Object)
		name := c.Get("name").(string)
		t.Run(name, func(t *testing.T) {
			want := golden.Get(name).(ledger.Object)
			risk := 1.0
			if r, ok := c.Get("risk").(float64); ok {
				risk = r
			}
			work := filepath.Join(t.TempDir(), name)
			in := Input{RepoRoot: repo, File: c.Get("file").(string), Cfg: plainCfg(t, c.Get("cfg")), Risk: &risk,
				RulesDigest: "rule one\nrule two", FactsExcerpt: "facts here", WorkDir: work}
			if k, ok := c.Get("kind").(string); ok {
				in.Kind = k
			}
			// B537: a case with peers diffs against HEAD like the Node generator
			if peers, ok := c.Get("peers").([]any); ok {
				in.Base = "HEAD"
				for _, p := range peers {
					in.Peers = append(in.Peers, p.(string))
				}
			}
			if err := Check(in); err != nil {
				t.Fatalf("Check refused a case Node reviews: %v", err)
			}
			run := runEngine(t, in, c.Get("script").([]any), true)
			if run.err != nil {
				t.Fatalf("File: %v", run.err)
			}

			if os.Getenv("CODE_FORGE_GOLDEN_OUT") != "" {
				recordedSpawns := []any{}
				for _, spawn := range run.spawns {
					item := ledger.Object{{Key: "text", Value: spawn.Get("text")}, {Key: "rowExtra", Value: spawn.Get("rowExtra")}}
					if goldenName != "b683_md_engine_golden.json" {
						item = append(ledger.Object{{Key: "level", Value: spawn.Get("level")}, {Key: "role", Value: spawn.Get("role")}}, item...)
					}
					recordedSpawns = append(recordedSpawns, item)
				}
				fields := ledger.Object{{Key: "result", Value: mustJSON(t, run.result)}, {Key: "rows", Value: toAny(run.rows)}, {Key: "spawns", Value: recordedSpawns}, {Key: "left", Value: b1359Left(t, work)}}

				if b1359Record(t, goldenName, []string{"cases", name}, fields) {
					return
				}
			}

			if got := mustJSON(t, run.result); got != want.Get("result").(string) {
				t.Errorf("result\ngot  %s\nNode %s", got, want.Get("result"))
			}
			wantRows := want.Get("rows").([]any)
			if len(run.rows) != len(wantRows) {
				t.Fatalf("rows: got %d %v, Node %d %v", len(run.rows), run.rows, len(wantRows), wantRows)
			}
			for k, r := range run.rows {
				if r != wantRows[k].(string) {
					t.Errorf("row %d\ngot  %s\nNode %s", k, r, wantRows[k])
				}
			}
			wantSpawns := want.Get("spawns").([]any)
			if len(run.spawns) != len(wantSpawns) {
				t.Fatalf("spawns: got %d, Node %d", len(run.spawns), len(wantSpawns))
			}
			for k, s := range run.spawns {
				w := wantSpawns[k].(ledger.Object)
				if s.Get("text") != w.Get("text") {
					t.Errorf("spawn %d packet\ngot  %s\nNode %s", k, s.Get("text"), w.Get("text"))
				}
				if got, ws := mustJSON(t, s.Get("rowExtra")), mustJSON(t, w.Get("rowExtra")); got != ws {
					t.Errorf("spawn %d rowExtra %s, Node %s", k, got, ws)
				}
			}
			var left any
			if entries, err := os.ReadDir(work); err == nil {
				names := []any{}
				for _, e := range entries {
					names = append(names, e.Name())
				}
				left = names
			}
			if got, ws := mustJSON(t, left), mustJSON(t, want.Get("left")); got != ws {
				t.Errorf("work dir left %s, Node %s", got, ws)
			}
		})
	}
}

func TestB1359RegenB545Sections(t *testing.T) {
	b1359CheckRegen(t, []string{"b545_md_golden.json", "b545_dual_golden.json"}, func(t *testing.T) {
		t.Run("TestB545MarkdownSectionsMatchNode", TestB545MarkdownSectionsMatchNode)
		t.Run("TestB545DualConsensusMatchNode", TestB545DualConsensusMatchNode)
	})
}
