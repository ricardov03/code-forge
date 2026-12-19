package review

import (
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1384 customer sample (1.5.0, 2026-12-16): the reviewer asked for a path
// that does not exist and no tracked file has its name.
const b1384Customer = "app/Invoicing/Kinds/InvoiceKindSwitches.php"

func b1384Prompt(t *testing.T, run engineRun, i int) string {
	t.Helper()
	return run.spawns[i].Get("text").(string)
}

func TestB1384MissingPathRepliesDoesNotExist(t *testing.T) {
	run := b1367Run(t, map[string]string{}, []any{b1367Needs(b1384Customer), okSession()})
	if len(run.spawns) != 2 || run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
		t.Fatalf("missing path must get a reply and finish with the verdict: want 2 calls, reviewed, approved; got %d calls: %s", len(run.spawns), mustJSON(t, run.result))
	}
	prompt := b1384Prompt(t, run, 1)
	want := "## needs_file path does not exist\n- \"" + b1384Customer + "\": this path does not exist; no tracked file has this name; review with what you have or ask for another exact path\n"
	if !strings.Contains(prompt, want) {
		t.Fatalf("second prompt lacks the does-not-exist reply %q: %s", want, prompt)
	}
	if strings.Contains(prompt, "## needs_file path not found") {
		t.Fatalf("no tracked file has the name, so no candidate list may be offered: %s", prompt)
	}
	session := run.result.Get("sessions").([]any)[0]
	if got := mustJSON(t, session.(ledger.Object).Get("needs_file_requested")); got != `["`+b1384Customer+`"]` {
		t.Fatalf("needs_file_requested = %s", got)
	}
}

func TestB1384ReplyLimitThenLastRound(t *testing.T) {
	const reply = "## needs_file path does not exist"
	const note = "## needs_file not available\nthe requested file(s) are not available; review with what you have\n"
	for _, lastAsks := range []bool{true, false} {
		script := []any{b1367Needs(b1384Customer), b1367Needs(b1384Customer), b1367Needs(b1384Customer)}
		if lastAsks {
			script = append(script, b1367Needs(b1384Customer))
		} else {
			script = append(script, okSession())
		}
		run := b1367Run(t, map[string]string{}, script)
		if len(run.spawns) != 4 {
			t.Fatalf("lastAsks=%t: want 4 reviewer calls (ask, 2 replies, 1 last round), got %d: %s", lastAsks, len(run.spawns), mustJSON(t, run.result))
		}
		replies := 0
		for i := range run.spawns {
			replies += strings.Count(b1384Prompt(t, run, i), reply)
		}
		if replies != 2 {
			t.Fatalf("lastAsks=%t: want exactly 2 does-not-exist replies, got %d", lastAsks, replies)
		}
		for i := 1; i <= 2; i++ {
			if p := b1384Prompt(t, run, i); !strings.Contains(p, reply) || strings.Contains(p, note) {
				t.Fatalf("lastAsks=%t: call %d must carry the reply, not the last-round note: %s", lastAsks, i+1, p)
			}
		}
		last := b1384Prompt(t, run, 3)
		if !strings.Contains(last, note) || strings.Contains(last, reply) {
			t.Fatalf("lastAsks=%t: last round must carry only the not-available note: %s", lastAsks, last)
		}
		if lastAsks {
			b1367Refused(t, run, 4)
		} else if run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
			t.Fatalf("last round's verdict must be the result: %s", mustJSON(t, run.result))
		}
	}
}

func TestB1384CandidateStillOffered(t *testing.T) {
	const candidate = "app/Settings/InvoiceKindSwitches.php"
	const body = "B1384_CANDIDATE_BODY"
	run := b1367Run(t, map[string]string{candidate: body}, []any{b1367Needs(b1384Customer), okSession()})
	if len(run.spawns) != 2 || run.result.Get("approved") != true {
		t.Fatalf("candidate reply must permit review: %d calls, %s", len(run.spawns), mustJSON(t, run.result))
	}
	prompt := b1384Prompt(t, run, 1)
	if !strings.Contains(prompt, "## needs_file path not found") || strings.Count(prompt, "- \""+candidate+"\"") != 1 {
		t.Fatalf("B1367 candidate %s must be offered once: %s", candidate, prompt)
	}
	if strings.Contains(prompt, "## needs_file path does not exist") || strings.Contains(prompt, body) {
		t.Fatalf("a path with a same-name candidate gets no does-not-exist reply and no body: %s", prompt)
	}
}

// The last round keeps the files earlier rounds attached, including a
// git-ignored file read as context under context.readable_ignored.
func TestB1384LastRoundKeepsIgnoredContext(t *testing.T) {
	wt := b1380Block(t)
	script := []any{b1367Needs("wayfinder/routes.ts", b1384Customer), b1367Needs(b1384Customer), b1367Needs(b1384Customer), okSession()}
	run := b1380Engine(t, wt, []any{"wayfinder/**"}, script)
	if len(run.spawns) != 4 || run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
		t.Fatalf("want 4 calls (ask, 2 replies, last round) and the last round's approval, got %d: %s", len(run.spawns), mustJSON(t, run.result))
	}
	last := b1384Prompt(t, run, 3)
	if !strings.Contains(last, "## needs_file not available") {
		t.Fatalf("call 4 must be the last round: %s", last)
	}
	if !strings.Contains(last, "### wayfinder/routes.ts (git-ignored, context only") || !strings.Contains(last, "1| "+b1380Body) {
		t.Fatalf("last round dropped the ignored context file attached earlier: %s", last)
	}
	sessions := run.result.Get("sessions").([]any)
	got := mustJSON(t, sessions[0].(ledger.Object).Get("needs_file_ignored"))
	if !strings.HasPrefix(got, `["wayfinder/routes.ts sha256:`) {
		t.Fatalf("needs_file_ignored = %s, want wayfinder/routes.ts with its hash", got)
	}
}

// A name over the file system's limit (lstat fails with ENAMETOOLONG, not
// ENOENT) is still a missing path: it gets the same does-not-exist reply on
// every OS (CI run 50514838130: Linux dropped it, macOS kept it).
func TestB1384OverlongNameRepliesDoesNotExist(t *testing.T) {
	long := strings.Repeat("y", 300) + ".php"
	run := b1367Run(t, map[string]string{}, []any{b1367Needs(long), okSession()})
	if len(run.spawns) != 2 || run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
		t.Fatalf("over-long missing path must get a reply and finish with the verdict: got %d calls: %s", len(run.spawns), mustJSON(t, run.result))
	}
	prompt := b1384Prompt(t, run, 1)
	if !strings.Contains(prompt, "## needs_file path does not exist\n- \"yyyy") || !strings.Contains(prompt, needsFileDoesNotExistText) {
		t.Fatalf("second prompt lacks the does-not-exist reply for the over-long path: %s", prompt)
	}
	if strings.Contains(prompt, "## needs_file not available") {
		t.Fatalf("the reply round must not be the last round: %s", prompt)
	}
}

const needsFileDoesNotExistText = "this path does not exist; no tracked file has this name; review with what you have or ask for another exact path"

// A path under a tracked file (lstat fails with ENOTDIR, not ENOENT) is
// still searched by its basename: a tracked file of the same name is
// offered, not a false "no tracked file has this name" reply.
func TestB1384NotDirPathOffersCandidate(t *testing.T) {
	const candidate = "app/Thing.php"
	const body = "B1384_NOTDIR_BODY"
	run := b1367Run(t, map[string]string{"src/real.go": "package real\n", candidate: body}, []any{b1367Needs("src/real.go/Thing.php"), okSession()})
	if len(run.spawns) != 2 || run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
		t.Fatalf("want 2 calls and the verdict, got %d: %s", len(run.spawns), mustJSON(t, run.result))
	}
	prompt := b1384Prompt(t, run, 1)
	if !strings.Contains(prompt, "## needs_file path not found") || strings.Count(prompt, "- \""+candidate+"\"") != 1 {
		t.Fatalf("the tracked %s must be offered once: %s", candidate, prompt)
	}
	if strings.Contains(prompt, "## needs_file path does not exist") || strings.Contains(prompt, body) {
		t.Fatalf("a path with a same-name candidate gets no does-not-exist reply and no body: %s", prompt)
	}
}
