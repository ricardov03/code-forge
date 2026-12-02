package review

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"path/filepath"
	"strings"
	"testing"
)

func b1036Answer(t *testing.T, tail string) ledger.Object {
	t.Helper()
	answer, err := ledger.DecodeObject([]byte(`{"passed":true,"summary":"checked","reviewed_hunks":[],"findings":[]` + tail + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func TestB1036ReviewFoundValidation(t *testing.T) {
	for _, tc := range []struct {
		tail string
		kept int
	}{
		{``, -1},
		{`,"found":[{"title":" friction ","evidence":" help.go:12 ","label":"papercut"}]`, 1},
		{`,"found":[{"title":"friction","evidence":"help.go:12","label":"papercut"},null,{"title":"missing evidence","label":"docs"},{"title":" ","evidence":"e","label":"docs"},{"title":"t","evidence":"e","label":"bad label"}]`, 1},
		{`,"found":"wrong"`, 0},
		{`,"found":null`, 0},
		{`,"found":[{"title":"t","evidence":"e","label":3},{"title":"t","evidence":"e","label":"docs","extra":true}]`, 0},
	} {
		answer := b1036Answer(t, tc.tail)
		session := ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: 300.0}}}}
		v := ValidateReview(session, nil, 120)
		if !v.OK || v.Review.Get("passed") != true {
			t.Fatalf("verdict lost for %s: %+v", tc.tail, v)
		}
		found, _ := v.Review.Get("found").([]any)
		if tc.kept >= 0 && len(found) != tc.kept {
			t.Fatalf("found = %v for %s", found, tc.tail)
		}
		if len(found) > 0 && found[0].(ledger.Object).Get("title") != "friction" {
			t.Fatalf("normalization = %v", found)
		}
		failed := answer.Clone()
		failed.Set("passed", false)
		session.Set("answer", failed)
		failure := ValidateReview(session, nil, 120)
		if !failure.OK || failure.Review.Get("passed") != false {
			t.Fatalf("failure verdict lost: %+v", failure)
		}
		// Core schema violations still refuse the review, even with optional intake.
		bad := answer.Clone()
		bad.Set("summary", 123.0)
		session.Set("answer", bad)
		if ValidateReview(session, nil, 120).Reason != "schema" {
			t.Fatal("invalid core accepted")
		}
	}
}

func TestB1036ReviewFoundEngine(t *testing.T) {
	useRepoLenses(t)
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.txt": "before\n"}, After: map[string]string{"a.txt": "after\n"}})
	answer := b1036Answer(t, `,"found":[{"title":"friction","evidence":"help.go:12","label":"papercut"},{"title":"incomplete"}]`)
	answer.Set("reviewed_hunks", "$HUNKS")
	session := ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: 300.0}}}}
	run := runEngine(t, Input{RepoRoot: repo, File: "a.txt", WorkDir: filepath.Join(t.TempDir(), "packets"), Cfg: map[string]any{"levels": map[string]any{"L2": map[string]any{"provider": "anthropic", "model": "fake"}}}}, []any{session}, false)
	if run.err != nil || run.raw.Get("approved") != true {
		t.Fatalf("result = %v %v", run.raw, run.err)
	}
	sessions := run.raw.Get("sessions").([]any)
	found, _ := sessions[0].(ledger.Object).Get("found").([]any)
	if len(found) != 1 || len(run.warnings) != 1 || !strings.Contains(run.warnings[0], "found[1]") {
		t.Fatalf("found = %v warnings = %v", found, run.warnings)
	}
}
