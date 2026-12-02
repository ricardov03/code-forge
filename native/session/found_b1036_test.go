package session

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"strings"
	"testing"
)

func TestB1036SessionFoundOptional(t *testing.T) {
	for _, found := range []string{``, `,"found":[{"title":"friction","evidence":"help.go:12","label":"papercut"}]`, `,"found":[{"title":"incomplete"}]`} {
		o, _ := testSetup(t)
		o.Schema, _ = LoadFindingSchema()
		raw := `{"passed":true,"summary":"ok","reviewed_hunks":[],"findings":[]` + found + `}`
		res, err := Spawn(o, Deps{Stderr: &strings.Builder{}, Exec: func(execOpts) execResult {
			return execResult{OK: true, Code: 0.0, Stdout: `{"is_error":false,"structured_output":` + raw + `}`}
		}})
		if err != nil || res.Get("status") != "ok" {
			t.Fatalf("provider lost verdict for %s: %v %v", found, res, err)
		}
		strict, err := ledger.DecodeObject([]byte(strings.TrimSuffix(raw, "}") + `,"resolved":null,"needs_file":null}`))
		if err != nil {
			t.Fatal(err)
		}
		if !codexFindingValid(strict, o.Schema) {
			t.Fatalf("Codex lost verdict for %s", found)
		}
		// Sessions preserve optional raw intake for the engine, which drops bad
		// entries and emits review_found warnings after all verdict guards pass.
		answer := res.Get("answer").(ledger.Object)
		rawFound, _ := answer.Get("found").([]any)
		if found != "" && len(rawFound) != 1 {
			t.Fatalf("session lost found: %v", answer)
		}
		if strings.Contains(found, `"friction"`) && rawFound[0].(ledger.Object).Get("title") != "friction" {
			t.Fatalf("changed found: %v", rawFound)
		}
		res.Set("usage", ledger.Object{{Key: "tokens_out", Value: 300.0}})
		verdict := review.ValidateReview(res, nil, 120)
		clean, _ := verdict.Review.Get("found").([]any)
		want := 0
		if strings.Contains(found, `"friction"`) {
			want = 1
		}
		if !verdict.OK || len(clean) != want {
			t.Fatalf("engine intake=%v verdict=%+v", clean, verdict)
		}
		if !review.ValidAnswer(res.Get("answer")) {
			t.Fatalf("core rejected %v", res)
		}
	}
}
