package review

import (
	"errors"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"os"
	"strings"
	"testing"
)

func b1044Round(t *testing.T, severity string, mode string) (ledger.Object, []ledger.Object, int) {
	t.Helper()
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "old\n"}, After: map[string]string{"a.go": "safe()\n"}})
	cfg := map[string]any{"levels": map[string]any{"L3": map[string]any{"model": "claude-judge", "provider": "anthropic"}}}
	f := ledger.Object{{Key: "id", Value: "F1"}, {Key: "file", Value: "a.go"}, {Key: "line_start", Value: 1.0}, {Key: "line_end", Value: 1.0}, {Key: "severity", Value: severity}, {Key: "category", Value: "architecture"}, {Key: "decision", Value: "A1"}, {Key: "claim", Value: "unsafe"}, {Key: "evidence", Value: "line 1"}}
	rows := []ledger.Object{}
	calls := 0
	deps := LoopDeps{RepoRoot: repo, Cfg: cfg, Input: Input{RepoRoot: repo, File: "a.go", Kind: "light", Cfg: cfg, WorkDir: t.TempDir()}, WriteRow: func(r ledger.Object) error {
		if mode == "write-fail" && r.Get("event") == "review.refuted" {
			return errors.New("disk")
		}
		signed, err := sign.SignRow(r.Map(), []byte("test-refuter-key"))
		if err != nil {
			return err
		}
		encoded, err := ledger.Stringify(signed, false)
		if err != nil {
			return err
		}
		stored, err := ledger.DecodeObject(encoded)
		if err != nil {
			return err
		}
		rows = append(rows, stored)
		return nil
	}, Review: func() (ledger.Object, error) {
		return ledger.Object{{Key: "status", Value: "reviewed"}, {Key: "findings", Value: []any{f}}}, nil
	}}
	deps.Refuter = func(o SpawnOpts) (ledger.Object, error) {
		calls++
		data, err := os.ReadFile(o.PromptPath)
		if err != nil {
			t.Fatal(err)
		}
		if o.Role != "judge" || o.Level != "L3" || !strings.Contains(string(data), `"cited_lines":"safe()"`) || !strings.Contains(string(data), `"decision":"A1"`) {
			t.Fatalf("bad refuter packet: %s", data)
		}
		if mode == "timeout" || mode == "second-timeout" && calls == 2 {
			return ledger.Object{{Key: "status", Value: "timeout"}}, nil
		}
		quote := "safe()"
		if mode == "wrong-quote" {
			quote = "unsafe()"
		}
		answer := ledger.Object{{Key: "passed", Value: true}, {Key: "reviewed_hunks", Value: []any{}}, {Key: "findings", Value: []any{}}, {Key: "needs_file", Value: []any{}}, {Key: "resolved", Value: []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "resolved", Value: true}, {Key: "why", Value: "safe code disproves the claim"}, {Key: "current_lines", Value: quote}}}}}
		return ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer}}, nil
	}
	state, err := RunRound(NewFileState("a.go", "L0", false), deps, "full")
	if err != nil {
		t.Fatal(err)
	}
	return state, rows, calls
}

func TestB1044RefuterVotes(t *testing.T) {
	for _, severity := range []string{"warning", "critical"} {
		t.Run(severity, func(t *testing.T) {
			state, rows, calls := b1044Round(t, severity, "")
			want := 1
			if severity == "critical" {
				want = 2
			}
			if calls != want || state.Get("round") != 0.0 || state.Get("status") != "complete" {
				t.Fatalf("calls=%d state=%s", calls, js(t, state))
			}
			refs, _ := state.Get("refutations").([]any)
			if len(refs) != 1 || asObject(refs[0]).Get("id") != "F1" {
				t.Fatalf("missing advisory: %s", js(t, state))
			}
			refuted := 0
			approved := 0
			for _, r := range rows {
				switch r.Get("event") {
				case "review.refuted":
					refuted++
					verified, err := sign.VerifyRow(r.Map(), []byte("test-refuter-key"))
					if err != nil || !verified.OK || r.Get("cited_lines") != "safe()" || r.Get("content_hash") == nil {
						t.Fatalf("unsigned or unbound evidence: %s", js(t, r))
					}
					for _, v := range r.Get("votes").([]any) {
						vote := asObject(v)
						if vote.Get("current_lines") != "safe()" || vote.Get("reason") != "safe code disproves the claim" {
							t.Fatal(js(t, vote))
						}
					}

					if r.Get("severity") != severity || len(r.Get("votes").([]any)) != want {
						t.Fatal(js(t, r))
					}
				case "review.approved":
					approved++
				case "review.waived":
					t.Fatal("refuter waived a finding")
				}
			}
			if refuted != 1 || approved != 1 {
				t.Fatalf("rows=%s", js(t, rows))
			}
		})
	}
}

func TestB1044RefuterFailClosed(t *testing.T) {
	// The control proves this path used the refuter on the base, rather than
	// passing only because the old implementation never called a judge.
	state, _, calls := b1044Round(t, "critical", "")
	if calls != 2 || state.Get("status") != "complete" {
		t.Fatal("refuter control failed")
	}
	for _, mode := range []string{"timeout", "second-timeout", "wrong-quote", "write-fail"} {
		t.Run(mode, func(t *testing.T) {
			state, rows, _ := b1044Round(t, "critical", mode)
			if len(state.Get("open").([]any)) != 1 || state.Get("round") != 1.0 {
				t.Fatalf("failed vote cleared finding: %s", js(t, state))
			}
			for _, r := range rows {
				if r.Get("event") == "review.approved" || r.Get("event") == "review.waived" {
					t.Fatal(js(t, r))
				}
			}
		})
	}
}
