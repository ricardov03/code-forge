package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func b1325Answer(id string, resolved bool, quote string) ledger.Object {
	return ledger.Object{{Key: "id", Value: id}, {Key: "resolved", Value: resolved}, {Key: "why", Value: "checked current code"}, {Key: "current_lines", Value: quote}}
}

// The scripted sessions exercise the real round, packet validation and ladder.
func b1325Loop(t *testing.T, answers [][]any) (ledger.Object, LoopDeps, *[]ledger.Object, *[]string) {
	t.Helper()
	oldLens := LensDir
	liveLens, err := filepath.Abs("lenses")
	if err != nil {
		t.Fatal(err)
	}
	LensDir = func() (string, error) { return liveLens, nil }
	t.Cleanup(func() { LensDir = oldLens })
	fx := readOrdered(t, "b545_recheck_fixture.json")
	before := fx.Get("commit").(ledger.Object).Get("a.go").(string)
	after := fx.Get("after").(ledger.Object).Get("a.go").(string)
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": before}, After: map[string]string{"a.go": after}})
	state, err := ledger.DecodeObject([]byte(mustJSON(t, fx.Get("state"))))
	if err != nil {
		t.Fatal(err)
	}
	rows, packets := []ledger.Object{}, []string{}
	cfg := map[string]any{"levels": map[string]any{"L2": map[string]any{"provider": "p", "model": "m"}}, "review": map[string]any{"min_tokens_out": 40}}
	deps := LoopDeps{RepoRoot: repo, Cfg: cfg, Input: Input{RepoRoot: repo, File: "a.go", Cfg: cfg, WorkDir: filepath.Join(t.TempDir(), "work")},
		WriteRow: func(r ledger.Object) error { rows = append(rows, r.Clone()); return nil },
		Session: Deps{Warn: func(string, string) {}, Lock: func(_ string, fn func() error) error { return fn() }, Spawn: func(o SpawnOpts) (ledger.Object, error) {
			data, err := os.ReadFile(o.PromptPath)
			if err != nil {
				t.Fatal(err)
			}
			packets = append(packets, string(data))
			n := len(packets) - 1
			if n >= len(answers) {
				t.Fatalf("unexpected session %d", n+1)
			}
			return ledger.Object{{Key: "status", Value: "ok"}, {Key: "usage", Value: ledger.Object{{Key: "tokens_in", Value: 100.0}, {Key: "tokens_out", Value: 500.0}}}, {Key: "answer", Value: ledger.Object{{Key: "passed", Value: false}, {Key: "summary", Value: "checked"}, {Key: "reviewed_hunks", Value: hunksOf(string(data))}, {Key: "findings", Value: []any{}}, {Key: "resolved", Value: answers[n]}}}}, nil
		}}}
	return state, deps, &rows, &packets
}

func b1325Run(t *testing.T, state ledger.Object, deps LoopDeps) ledger.Object {
	t.Helper()
	got, err := RunRound(state, deps, "recheck")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func b1325Rows(rows []ledger.Object, event string) []ledger.Object {
	out := []ledger.Object{}
	for _, r := range rows {
		if r.Get("event") == event {
			out = append(out, r)
		}
	}
	return out
}

// Decode only the data following the quote-check heading. The diff and
// original context cannot satisfy any of these current-line assertions.
func b1325CheckQuoteData(t *testing.T, packet, quote, currentLines string, wantWindow bool) {
	t.Helper()
	_, section, ok := strings.Cut(packet, "\n## quote check\n")
	if !ok {
		t.Fatal("second packet lacks quote-check section")
	}
	_, data, ok := strings.Cut(section, "\n")
	if !ok {
		t.Fatal("quote-check section lacks JSON data")
	}
	var entries []struct {
		Finding struct {
			ID string `json:"id"`
		} `json:"finding"`
		MissingQuote  string  `json:"missing_quote"`
		CurrentLines  *string `json:"current_lines"`
		CurrentWindow *string `json:"current_window"`
	}
	if err := json.Unmarshal([]byte(data), &entries); err != nil {
		t.Fatalf("quote-check JSON: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("quote-check entries=%d want 1", len(entries))
	}
	entry := entries[0]
	if entry.Finding.ID != "f1" || entry.MissingQuote != quote {
		t.Fatalf("quote-check finding=%q missing_quote=%q; want f1 and %q", entry.Finding.ID, entry.MissingQuote, quote)
	}
	if entry.CurrentLines == nil {
		t.Fatalf("quote-check current_lines=<nil>; want %q", currentLines)
	}
	if *entry.CurrentLines != currentLines {
		t.Fatalf("quote-check current_lines=%q; want %q", *entry.CurrentLines, currentLines)
	}
	if wantWindow {
		if entry.CurrentWindow == nil {
			t.Fatal("quote-check current_window is missing")
		}
		if !strings.Contains(*entry.CurrentWindow, "12| "+currentLines) {
			t.Fatalf("quote-check current_window=%q; want numbered current line %q", *entry.CurrentWindow, currentLines)
		}
	} else if entry.CurrentWindow != nil {
		t.Fatalf("quote-check window was not dropped: %q", *entry.CurrentWindow)
	}
}

func TestB1325MisquotedOpenFindingStaysOpen(t *testing.T) {
	a := []any{b1325Answer("f1", false, "return missing")}
	state, deps, rows, packets := b1325Loop(t, [][]any{a, a, a, a, a, a})
	// The normal ladder and round cap must still bound misquoted findings.
	for round := 2; round <= 4; round++ {
		if round > 2 {
			text := strings.Replace(state.Get("reviewed_content").(string), "package a", "package a\n// real edit", 1)
			if err := os.WriteFile(filepath.Join(deps.RepoRoot, "a.go"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
		state = b1325Run(t, state, deps)
		if state.Get("status") == "complete" || len(state.Get("open").([]any)) != 1 {
			t.Fatalf("misquoted false approved: %s", mustJSON(t, state))
		}
		if num(state, "rounds_at_level") != round {
			t.Fatalf("round %d lost ladder weight: %s", round, mustJSON(t, state))
		}
	}
	if state.Get("next").(ledger.Object).Get("action") != "patch" {
		t.Fatalf("cap did not bound rounds: %v", state.Get("next"))
	}
	stale := b1325Rows(*rows, "review.stale_finding")
	if len(*packets) != 6 || len(stale) != 3 || len(b1325Rows(*rows, "review.approved")) != 0 {
		t.Fatalf("sessions=%d stale=%v rows=%v", len(*packets), stale, *rows)
	}
	for _, r := range stale {
		if r.Get("outcome") != "open" {
			t.Fatalf("stale outcome: %v", r)
		}
	}
	b1325CheckQuoteData(t, (*packets)[1], "return missing", "func F10() int { return 100 }", true)
}

func TestB1325ContradictoryAnswersStayOpen(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(map[bool]string{false: "true-first", true: "false-first"}[reverse], func(t *testing.T) {
			a, b := b1325Answer("f1", true, ""), b1325Answer("f1", false, "func F10() int { return 100 }")
			if reverse {
				a, b = b, a
			}
			state, deps, rows, packets := b1325Loop(t, [][]any{{a, b}})
			state = b1325Run(t, state, deps)
			if state.Get("status") == "complete" || len(state.Get("open").([]any)) != 1 || len(b1325Rows(*rows, "review.approved")) != 0 {
				t.Fatalf("contradictory answers approved: %s", mustJSON(t, state))
			}
			if len(*packets) != 1 {
				t.Fatalf("sessions=%d", len(*packets))
			}
		})
	}
}

func TestB1325SecondCheckClosesFixedFinding(t *testing.T) {
	state, deps, rows, packets := b1325Loop(t, [][]any{{b1325Answer("f1", false, "gone")}, {b1325Answer("f1", true, "")}})
	state = b1325Run(t, state, deps)
	stale := b1325Rows(*rows, "review.stale_finding")
	rounds := b1325Rows(*rows, "review.round")
	if state.Get("status") != "complete" || len(state.Get("open").([]any)) != 0 || len(b1325Rows(*rows, "review.approved")) != 1 || len(stale) != 1 || stale[0].Get("outcome") != "resolved" || len(*packets) != 2 {
		t.Fatalf("state=%s rows=%v sessions=%d", mustJSON(t, state), *rows, len(*packets))
	}
	if len(rounds) != 1 || rounds[0].Get("tokens_in") != 200.0 || rounds[0].Get("tokens_out") != 1000.0 {
		t.Fatalf("both sessions' usage missing: %v", rounds)
	}
	if mustJSON(t, hunksOf((*packets)[0])) != mustJSON(t, hunksOf((*packets)[1])) {
		t.Fatal("second packet changed hunk headers")
	}
	b1325CheckQuoteData(t, (*packets)[1], "gone", "func F10() int { return 100 }", true)
}

func TestB1325SecondCheckUnavailableNeverApproves(t *testing.T) {
	for _, failure := range []string{"timeout", "schema", "capacity"} {
		t.Run(failure, func(t *testing.T) {
			state, deps, rows, packets := b1325Loop(t, [][]any{{b1325Answer("f1", false, "gone")}})
			spawn := deps.Session.Spawn
			calls := 0
			deps.Session.Spawn = func(o SpawnOpts) (ledger.Object, error) {
				calls++
				if calls == 1 {
					return spawn(o)
				}
				return ledger.Object{{Key: "status", Value: failure}}, nil
			}
			state = b1325Run(t, state, deps)
			if num(state, "round") != 1 || num(state, "rounds_at_level") != 1 || len(state.Get("open").([]any)) != 1 || state.Get("next").(ledger.Object).Get("action") != "retry" {
				t.Fatalf("failed second check changed state: %s", mustJSON(t, state))
			}
			for _, event := range []string{"review.approved", "review.stale_finding", "review.round"} {
				if len(b1325Rows(*rows, event)) != 0 {
					t.Fatalf("%s written on retry: %v", event, *rows)
				}
			}
			if len(b1325Rows(*rows, "review.unavailable")) != 1 || len(*packets) != 1 || calls < 2 {
				t.Fatalf("unavailable missing: calls=%d rows=%v", calls, *rows)
			}
		})
	}
	// A failed stale evidence write cannot close even a reviewer-resolved finding.
	t.Run("ledger", func(t *testing.T) {
		state, deps, rows, _ := b1325Loop(t, [][]any{{b1325Answer("f1", false, "gone")}, {b1325Answer("f1", true, "")}})
		write := deps.WriteRow
		deps.WriteRow = func(r ledger.Object) error {
			if r.Get("event") == "review.stale_finding" {
				return os.ErrPermission
			}
			return write(r)
		}
		state = b1325Run(t, state, deps)
		if state.Get("status") == "complete" || num(state, "round") != 1 || len(state.Get("open").([]any)) != 1 || len(b1325Rows(*rows, "review.approved")) != 0 {
			t.Fatalf("failed ledger write approved: %s", mustJSON(t, state))
		}
	})
}

func TestB1325SecondCheckOverBudgetStaysOpen(t *testing.T) {
	for _, room := range []int{0, 240} {
		t.Run(map[int]string{0: "no-session", 240: "drop-window"}[room], func(t *testing.T) {
			state, deps, rows, packets := b1325Loop(t, [][]any{{b1325Answer("f1", false, "gone")}, {b1325Answer("f1", false, "gone again")}})
			content, err := checkLoopBase(state, "recheck", deps)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := planRecheck(state, "recheck", deps, true, content)
			if err != nil {
				t.Fatal(err)
			}
			budget := EstimateTokens(plan.whole.Text) + room
			deps.Cfg["review"].(map[string]any)["budgets"] = map[string]any{"full_in": budget}
			state = b1325Run(t, state, deps)
			if state.Get("status") == "complete" || len(state.Get("open").([]any)) != 1 || len(b1325Rows(*rows, "review.approved")) != 0 {
				t.Fatalf("budget approved: %s", mustJSON(t, state))
			}
			want := 1
			if room > 0 {
				want = 2
			}
			if len(*packets) != want {
				t.Fatalf("budget=%d sessions=%d want %d", budget, len(*packets), want)
			}
			if room > 0 {
				if EstimateTokens((*packets)[1]) > budget {
					t.Fatal("second packet exceeds budget")
				}
				b1325CheckQuoteData(t, (*packets)[1], "gone", "func F10() int { return 100 }", false)
			}
		})
	}
}

func TestB1325SecondCheckKeepsNewFinding(t *testing.T) {
	// Only the misquoted id is sent back; conflicting new ids are renamed,
	// while a duplicate problem reported by both sessions is kept just once.
	state, deps, rows, packets := b1325Loop(t, [][]any{{b1325Answer("f1", false, "gone"), b1325Answer("f2", true, "")}, {b1325Answer("f1", true, "")}})
	old := asObject(state.Get("open").([]any)[0]).Clone()
	old.Set("id", "f2")
	old.Set("claim", "other old problem")
	state.Set("open", append(state.Get("open").([]any), old))
	spawn := deps.Session.Spawn
	calls := 0
	deps.Session.Spawn = func(o SpawnOpts) (ledger.Object, error) {
		result, err := spawn(o)
		if err != nil {
			return nil, err
		}
		calls++
		finding := old.Clone()
		finding.Set("id", "f1")
		finding.Set("claim", "new problem")
		findings := []any{finding}
		if calls == 2 {
			other := finding.Clone()
			other.Set("claim", "different second problem")
			findings = append(findings, other)
		}
		answer := result.Get("answer").(ledger.Object)
		answer.Set("findings", findings)
		return result, nil
	}
	state = b1325Run(t, state, deps)
	open := state.Get("open").([]any)
	if len(open) != 2 || len(b1325Rows(*rows, "review.approved")) != 0 || len(*packets) != 2 {
		t.Fatalf("new findings lost: state=%s sessions=%d", mustJSON(t, state), len(*packets))
	}
	ids := map[string]bool{}
	for _, v := range open {
		id := idKey(asObject(v).Get("id"))
		if ids[id] || id == idKey("f1") || id == idKey("f2") {
			t.Fatalf("finding id collision: %v", open)
		}
		ids[id] = true
	}
	if strings.Contains((*packets)[1], "- f2 (") || !strings.Contains((*packets)[1], "- f1 (") {
		t.Fatal("second packet did not narrow open finding ids")
	}
	b1325CheckQuoteData(t, (*packets)[1], "gone", "func F10() int { return 100 }", true)
}

func TestB1325SameClaimOnOtherLinesKept(t *testing.T) {
	for _, tc := range []struct {
		name   string
		second bool
		line   int
		want   int
	}{
		{"one-session-other-line", false, 12, 2},
		{"one-session-same-line", false, 11, 2},
		{"second-session-other-line", true, 12, 2},
		{"second-session-same-lines", true, 11, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers := [][]any{{b1325Answer("f1", true, "")}}
			if tc.second {
				answers = [][]any{{b1325Answer("f1", false, "gone")}, {b1325Answer("f1", true, "")}}
			}
			state, deps, rows, packets := b1325Loop(t, answers)
			prior := asObject(state.Get("open").([]any)[0]).Clone()
			prior.Set("claim", "same claim")
			prior.Set("evidence", "same evidence")
			state.Set("open", []any{prior})
			spawn := deps.Session.Spawn
			calls := 0
			deps.Session.Spawn = func(o SpawnOpts) (ledger.Object, error) {
				result, err := spawn(o)
				if err != nil {
					return nil, err
				}
				calls++
				first := asObject(state.Get("open").([]any)[0]).Clone()
				first.Set("id", "f1")
				first.Set("claim", "same claim")
				first.Set("evidence", "same evidence")
				first.Set("line_start", 11.0)
				first.Set("line_end", 11.0)
				other := first.Clone()
				other.Set("id", "n2")
				other.Set("line_start", float64(tc.line))
				other.Set("line_end", float64(tc.line))
				findings := []any{first, other}
				if tc.second {
					if calls == 1 {
						findings = []any{first}
					} else {
						findings = []any{other}
					}
				}
				answer := result.Get("answer").(ledger.Object)
				answer.Set("findings", findings)
				return result, nil
			}
			state = b1325Run(t, state, deps)
			open := state.Get("open").([]any)
			if len(open) != tc.want {
				t.Fatalf("same claim findings lost: got %d want %d; open=%s", len(open), tc.want, mustJSON(t, open))
			}
			counts := map[int]int{}
			for _, v := range open {
				f := asObject(v)
				if f.Get("id") == "f1" {
					t.Fatalf("different-location finding reused an open id: %s", mustJSON(t, open))
				}
				counts[num(f, "line_start")]++
			}
			if tc.line == 12 && (counts[11] != 1 || counts[12] != 1) {
				t.Fatalf("wrong finding locations: %v", counts)
			}
			sessions := 1
			if tc.second {
				sessions = 2
			}
			rounds := b1325Rows(*rows, "review.round")
			if len(*packets) != sessions || len(rounds) != 1 || rounds[0].Get("new_in_hunks") != float64(tc.want) || len(b1325Rows(*rows, "review.approved")) != 0 {
				t.Fatalf("sessions=%d rows=%v", len(*packets), *rows)
			}
		})
	}
}
