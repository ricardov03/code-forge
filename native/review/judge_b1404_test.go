package review

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func b1404Cfg() map[string]any {
	level := func(model string) map[string]any { return map[string]any{"provider": "claude", "model": model} }
	return map[string]any{"provider": "claude", "levels": map[string]any{"L2": level("m2"), "L3": level("m3")}}
}

func b1404Judge(t *testing.T, d *FileDiff, report string, cfg map[string]any) *Packet {
	t.Helper()
	a := ledger.Object{{Key: "passed", Value: true}, {Key: "summary", Value: report}, {Key: "findings", Value: []any{}}}
	p, err := assembleJudgePacket(d, a, a, cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestB1404JudgePacketShowsChangedSchema(t *testing.T) {
	tree := b1395Changed(t)
	t.Run("dual-review", func(t *testing.T) {
		repo := b1395ChangeRepo(t, tree)
		risk := 2.0
		run := runEngine(t, Input{RepoRoot: repo, File: "lens.md", Cfg: b1404Cfg(), Risk: &risk,
			WorkDir: filepath.Join(t.TempDir(), "b1404-work")}, []any{okSession(), okSession(), okSession()}, true)
		if run.err != nil || len(run.spawns) != 3 || run.spawns[2].Get("role") != "judge" {
			t.Fatalf("want two reviewers and a judge: %v, %d spawns", run.err, len(run.spawns))
		}
		reviewer, judge := run.spawns[0].Get("text").(string), run.spawns[2].Get("text").(string)
		b1395Shown(t, judge, tree)
		if got, want := strings.TrimSpace(b1395Section(t, judge)), strings.TrimSpace(b1395Section(t, reviewer)); got != want {
			t.Fatalf("judge section differs from the reviewer's:\n%s\nwant:\n%s", got, want)
		}
		if !strings.Contains(judge, b1395Section(t, judge)+"\n## diff\n") {
			t.Fatalf("the schema section is not right before the diff:\n%s", judge)
		}
	})
	t.Run("oversized-gives-the-note", func(t *testing.T) {
		repo := b1395ChangeRepo(t, b1395Edit(t, tree, `x\n## diff\ny`, "B1404_BIG "+strings.Repeat("word ", 1000)))
		section := b1395Section(t, b1404Judge(t, b1395Diff(t, repo, "lens.md"), "fine", nil).Text)
		if !strings.Contains(section, "too large") || strings.Contains(section, "B1404_BIG") {
			t.Fatalf("a schema over 1/8 of judge_in must give the note without the body:\n%s", section)
		}
	})
}

func TestB1404JudgePacketOtherwiseUnchanged(t *testing.T) {
	base := b1395Base(t)
	d := b1395Diff(t, b1395ChangeRepo(t, b1395Changed(t)), "lens.md")
	plain := *d
	plain.AnswerSchema = ""

	t.Run("no-schema-change", func(t *testing.T) {
		repo := b1395Repo(t, map[string]string{b1395Schema: base, "lens.md": b1395Lens}, map[string]string{"lens.md": b1395Asks})
		got := b1404Judge(t, b1395Diff(t, repo, "lens.md"), "fine", nil)
		if want := b1404Judge(t, &plain, "fine", nil).Text; got.Text != want || strings.Contains(got.Text, b1395Heading) {
			t.Fatalf("judge packet changed:\n%s\nwant:\n%s", got.Text, want)
		}
	})
	t.Run("schema-fills-the-budget", func(t *testing.T) {
		// The schema is under 1/8 of the budget, but the reports leave no room.
		report := strings.Repeat("word ", 2850)
		want := b1404Judge(t, &plain, report, nil)
		if want.TokensIn > want.Budget || want.TokensIn < want.Budget-450 {
			t.Fatalf("fixture: %d tokens of %d", want.TokensIn, want.Budget)
		}
		if got := b1404Judge(t, d, report, nil); got.Text != want.Text || got.TokensIn != want.TokensIn {
			t.Fatalf("over the judge budget only the schema section goes: %d tokens, want %d", got.TokensIn, want.TokensIn)
		}
	})
	t.Run("note-over-the-budget", func(t *testing.T) {
		want := b1404Judge(t, &plain, "fine", nil)
		cfg := map[string]any{"review": map[string]any{"budgets": map[string]any{"judge_in": float64(want.TokensIn + 5)}}}
		if got := b1404Judge(t, d, "fine", cfg); got.Text != want.Text {
			t.Fatalf("the note does not fit and must go:\n%s", got.Text)
		}
	})
}
