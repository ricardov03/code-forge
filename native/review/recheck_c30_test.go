package review

import (
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1325: the stale section now gets one quote check; only its explicit
// resolved:true closes B1. The fixture budgets the added check with bounded current lines.
func TestC30SectionRecheckRetainsReviewerAnswers(t *testing.T) {
	useRepoLenses(t)
	t.Setenv("HOME", t.TempDir())
	name := "sections-kept-stale-new-late"
	for _, raw := range readOrdered(t, "b683_md_recheck_fixture.json").Get("cases").([]any) {
		c := raw.(ledger.Object)
		if c.Get("name") == name {
			want := readOrdered(t, "b683_md_recheck_golden.json").Get("cases").(ledger.Object).Get(name).(ledger.Object)
			b683RunCase(t, c, want)
			return
		}
	}
	t.Fatal("missing section recheck fixture")
}
