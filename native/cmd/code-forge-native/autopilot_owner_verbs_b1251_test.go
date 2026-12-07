package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/testexec"
)

// B1251 clause 1: the four owner-verb scopes are allowable and recorded in the
// signed grant row; waive:proof left the fixed deny list; the owner-only
// scopes are still refused.
func TestB1251GrantScopes(t *testing.T) {
	f := newAutopilotFixture(t)
	f.record(t, "r-a", "active", "")
	until := "2026-11-11T15:30:00+00:00"
	for _, scope := range []string{"waive:critical", "plan:approve", "design:approve"} {
		code, out, errText := autopilotCall(t, "start", "--run", "r-a", "--until", until, "--delegate", "L3", "--allow", scope, "--yes")
		if code != 2 || out != "" || !strings.Contains(errText, "scope "+scope+" is on the fixed deny list") {
			t.Fatalf("%s: exit %d out %q err %q; want the fixed-deny refusal", scope, code, out, errText)
		}
	}
	if rows := apSignedRows(t, f); len(rows) != 0 {
		t.Fatalf("a refused start wrote %d rows", len(rows))
	}
	scopes := "acceptance:amend,hit:accept,waive:proof,rebase:accept-landed"
	code, out, errText := autopilotCall(t, "start", "--run", "r-a", "--until", until, "--delegate", "L3", "--allow", scopes, "--yes")
	if code != 0 || errText != "" {
		t.Fatalf("start: exit %d out %q err %q", code, out, errText)
	}
	rows := apSignedRows(t, f)
	if len(rows) != 1 || rows[0]["event"] != "autopilot.grant" {
		t.Fatalf("want one signed autopilot.grant row, got %#v", rows)
	}
	got, _ := rows[0]["scopes"].([]any)
	want := strings.Split(scopes, ",")
	if len(got) != len(want) {
		t.Fatalf("grant row scopes = %v, want %v", got, want)
	}
	for i, s := range want {
		if got[i] != s {
			t.Fatalf("grant row scopes = %v, want %v", got, want)
		}
	}
	code, out, _ = autopilotCall(t, "status", "--run", "r-a", "--json")
	if code != 0 || strings.Contains(out, `"waive:proof","reviews:skip"`) || !strings.Contains(out, `"waive:critical"`) {
		t.Fatalf("status fixed_deny still lists waive:proof or lost waive:critical: %q", out)
	}
}

// b1251Patch rewrites the hv fixture's run record.
func b1251Patch(t *testing.T, f *hvFixture, change func(record map[string]any)) {
	t.Helper()
	record := f.record()
	change(record)
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "r-test.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// b1251Grant gives the hv fixture's run an active autopilot grant g1251 with
// scopes, in the record and as a signed autopilot.grant row.
func b1251Grant(t *testing.T, f *hvFixture, scopes ...string) {
	t.Helper()
	list := []any{}
	for _, s := range scopes {
		list = append(list, s)
	}
	b1251Patch(t, f, func(record map[string]any) {
		record["autopilot"] = map[string]any{"grant_id": "g1251", "status": "active", "scopes": list, "deny": []any{}, "delegate": "L3", "until": "2999-01-01T00:00:00.000Z", "started_at": "2026-01-01T00:00:00.000Z", "caps": map[string]any{}, "stop_at": 0.5}
	})
	f.rows(map[string]any{"event": "autopilot.grant", "grant_id": "g1251", "scopes": list, "deny": []any{}, "until": "2999-01-01T00:00:00.000Z", "ts": "2026-01-01T00:00:00.000Z"})
}

func b1251Write(t *testing.T, dir, name, text string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// b1251Events is the ledger rows of one event.
func b1251Events(f *hvFixture, event string) []map[string]any {
	out := []map[string]any{}
	for _, r := range f.ledger() {
		if r["event"] == event {
			out = append(out, r)
		}
	}
	return out
}

func b1251Acceptance(f *hvFixture) string {
	data, _ := json.Marshal(f.record()["blocks"].(map[string]any)["B1"].(map[string]any)["acceptance"])
	return string(data)
}

// B1251 clause 2: amend-acceptance with no terminal under acceptance:amend.
func TestB1251AmendUnderGrant(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	const before = `[{"clause":"c1","tests":["t1"]}]`
	reworded := `[{"clause":"c1 said more plainly","tests":["t1"]}]`
	args := func(file string) string {
		return "block|amend-acceptance|B1|--run|r-test|--acceptance|" + file + "|--reason|wording only, see clause 1"
	}
	t.Run("agreeing judge signs one autopilot row", func(t *testing.T) {
		f := newB612Fixture(t, true)
		b1251Grant(t, f.hvFixture, "acceptance:amend")
		file := b1251Write(t, f.tmp, "acc.json", reworded)
		r := f.run("TestB1251AmendUnderGrant", "agree", args(file))
		if r.code != 0 || !strings.Contains(r.stdout, "acceptance amended") || f.calls() != 1 {
			t.Fatalf("exit %d out %q err %q calls %d", r.code, r.stdout, r.stderr, f.calls())
		}
		rows := b1251Events(f.hvFixture, "block.acceptance_amended")
		if len(rows) != 1 {
			t.Fatalf("amended rows %#v", rows)
		}
		row := rows[0]
		evidence, _ := row["evidence"].([]any)
		if row["by"] != "autopilot" || row["grant_id"] != "g1251" || row["judge_reason"] != "fine" || len(evidence) != 1 || evidence[0] != "clause 1" {
			t.Fatalf("row %#v", row)
		}
		f.verified(row)
		if got := b1251Acceptance(f.hvFixture); got != reworded {
			t.Fatalf("acceptance %s", got)
		}
	})
	t.Run("disagreeing judge records nothing", func(t *testing.T) {
		f := newB612Fixture(t, true)
		b1251Grant(t, f.hvFixture, "acceptance:amend")
		file := b1251Write(t, f.tmp, "acc.json", reworded)
		r := f.run("TestB1251AmendUnderGrant", "disagree", args(file))
		if r.code == 0 || f.calls() != 1 || len(b1251Events(f.hvFixture, "block.acceptance_amended")) != 0 || b1251Acceptance(f.hvFixture) != before {
			t.Fatalf("exit %d err %q calls %d acceptance %s", r.code, r.stderr, f.calls(), b1251Acceptance(f.hvFixture))
		}
	})
	t.Run("without the scope it is refused as before", func(t *testing.T) {
		f := newB612Fixture(t, true)
		b1251Grant(t, f.hvFixture, "hit:accept")
		file := b1251Write(t, f.tmp, "acc.json", reworded)
		r := f.run("TestB1251AmendUnderGrant", "agree", args(file))
		if r.code != 2 || !strings.Contains(r.stderr, "block amend-acceptance needs the human at a terminal to confirm; nothing was recorded") || f.calls() != 0 || len(b1251Events(f.hvFixture, "block.acceptance_amended")) != 0 {
			t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
		}
	})
}

// B1251 clause 2: removing a clause or a test name never reaches the judge.
func TestB1251AmendRemovesTestRefused(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	for name, next := range map[string]string{
		"clause removed": `[{"clause":"c1","tests":["t1","t2"]}]`,
		"test removed":   `[{"clause":"c1","tests":["t1"]},{"clause":"c2","tests":["t3"]}]`,
		"test renamed":   `[{"clause":"c1","tests":["t1","t9"]},{"clause":"c2","tests":["t3"]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newB612Fixture(t, true)
			b1251Patch(t, f.hvFixture, func(record map[string]any) {
				record["blocks"].(map[string]any)["B1"].(map[string]any)["acceptance"] = []any{
					map[string]any{"clause": "c1", "tests": []any{"t1", "t2"}},
					map[string]any{"clause": "c2", "tests": []any{"t3"}},
				}
			})
			b1251Grant(t, f.hvFixture, "acceptance:amend")
			before := b1251Acceptance(f.hvFixture)
			file := b1251Write(t, f.tmp, "acc.json", next)
			r := f.run("TestB1251AmendRemovesTestRefused", "agree", "block|amend-acceptance|B1|--run|r-test|--acceptance|"+file+"|--reason|see clause 1")
			if r.code != 1 || !strings.Contains(r.stderr, "autopilot-amend-not-wording") || f.calls() != 0 {
				t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
			}
			if len(b1251Events(f.hvFixture, "block.acceptance_amended")) != 0 || b1251Acceptance(f.hvFixture) != before {
				t.Fatal("a refused amend changed the acceptance")
			}
		})
	}
}

// B1251 clause 2: a clause keeps every field but its wording; changing its
// kind is not wording and never reaches the judge.
func TestB1251AmendFieldChangeRefused(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	f := newB612Fixture(t, true)
	b1251Patch(t, f.hvFixture, func(record map[string]any) {
		record["blocks"].(map[string]any)["B1"].(map[string]any)["acceptance"] = []any{
			map[string]any{"clause": "c1", "tests": []any{"t1"}},
			map[string]any{"clause": "c2", "kind": "perf", "tests": []any{"t2"}},
		}
	})
	b1251Grant(t, f.hvFixture, "acceptance:amend")
	before := b1251Acceptance(f.hvFixture)
	file := b1251Write(t, f.tmp, "acc.json", `[{"clause":"c1","tests":["t1"]},{"clause":"c2","tests":["t2"]}]`)
	r := f.run("TestB1251AmendFieldChangeRefused", "agree", "block|amend-acceptance|B1|--run|r-test|--acceptance|"+file+"|--reason|see clause 1")
	if r.code != 1 || !strings.Contains(r.stderr, "autopilot-amend-not-wording") || f.calls() != 0 {
		t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
	}
	if len(b1251Events(f.hvFixture, "block.acceptance_amended")) != 0 || b1251Acceptance(f.hvFixture) != before {
		t.Fatal("a refused amend changed the acceptance")
	}
	// The same clause reworded only is wording: the judge is asked.
	file = b1251Write(t, f.tmp, "acc2.json", `[{"clause":"c1 reworded","tests":["t1"]},{"clause":"c2","kind":"perf","tests":["t2"]}]`)
	r = f.run("TestB1251AmendFieldChangeRefused", "agree", "block|amend-acceptance|B1|--run|r-test|--acceptance|"+file+"|--reason|see clause 1")
	if r.code != 0 || f.calls() == 0 || len(b1251Events(f.hvFixture, "block.acceptance_amended")) != 1 {
		t.Fatalf("reword: exit %d err %q calls %d", r.code, r.stderr, f.calls())
	}
}

const b1251Transcript = "hello\nrm -rf build\n"

// b1251Gate evaluates the transcript gate over the fixture ledger.
func b1251Gate(f *hvFixture) gatecheck.Result {
	hits, _ := gatecheck.Transcript(b1251Transcript)
	rows := []gatecheck.Row{}
	for _, r := range f.ledger() {
		rows = append(rows, r)
	}
	return gatecheck.Evaluate(gatecheck.Input{Run: "r-test", Block: "B1", Rows: rows, Key: f.key, Hits: hits, Transcript: b1251Transcript})
}

func b1251HitOpen(res gatecheck.Result) bool {
	for _, b := range res.Blockers {
		if strings.Contains(b.Detail, "transcript line 2") {
			return true
		}
	}
	return false
}

// B1251 clause 3: a judged "mention" accepts the hit and the gate passes it.
func TestB1251AcceptHitMention(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	f := newB612Fixture(t, true)
	b1251Grant(t, f.hvFixture, "hit:accept")
	transcript := b1251Write(t, f.tmp, "t.txt", b1251Transcript)
	if !b1251HitOpen(b1251Gate(f.hvFixture)) {
		t.Fatal("the hit is not open before acceptance")
	}
	r := f.run("TestB1251AcceptHitMention", "agree", "block|accept-hit|B1|--run|r-test|--line|2|--transcript|"+transcript+"|--reason|the line only names the command")
	if r.code != 0 || f.calls() != 1 || !strings.Contains(r.stdout, "accepted rm-rf transcript line 2 (by: autopilot") {
		t.Fatalf("exit %d out %q err %q calls %d", r.code, r.stdout, r.stderr, f.calls())
	}
	rows := b1251Events(f.hvFixture, "rule_break.accepted")
	if len(rows) != 1 || rows[0]["by"] != "autopilot" || rows[0]["grant_id"] != "g1251" || rows[0]["judge_reason"] != "fine" || rows[0]["rule"] != "rm-rf" || rows[0]["line"] != float64(2) {
		t.Fatalf("rows %#v", rows)
	}
	f.verified(rows[0])
	res := b1251Gate(f.hvFixture)
	if b1251HitOpen(res) || len(res.Accepted) != 1 {
		t.Fatalf("gate still blocks the accepted line: %+v", res)
	}
}

// B1251 clause 3: an "action" verdict or a failed judge records nothing.
func TestB1251AcceptHitActionRefused(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	for _, verdict := range []string{"disagree", "broken"} {
		t.Run(verdict, func(t *testing.T) {
			f := newB612Fixture(t, true)
			b1251Grant(t, f.hvFixture, "hit:accept")
			transcript := b1251Write(t, f.tmp, "t.txt", b1251Transcript)
			r := f.run("TestB1251AcceptHitActionRefused", verdict, "block|accept-hit|B1|--run|r-test|--line|2|--transcript|"+transcript+"|--reason|only a mention")
			if r.code == 0 || f.calls() == 0 || len(b1251Events(f.hvFixture, "rule_break.accepted")) != 0 || !b1251HitOpen(b1251Gate(f.hvFixture)) {
				t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
			}
		})
	}
}

const b1251Gh = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DIR/gh.args"
cat "$FAKE_DIR/gh.json"
`

// b1251ProofFixture: the B612 fixture whose block owns src/a.go and
// src/a_test.go, both committed, a fake gh answering gh.json, and a grant
// with scopes. It returns the commit id.
func b1251ProofFixture(t *testing.T, ci string, scopes ...string) (*b612Fixture, string) {
	t.Helper()
	f := newB612Fixture(t, true)
	b1251Patch(t, f.hvFixture, func(record map[string]any) {
		record["blocks"].(map[string]any)["B1"].(map[string]any)["owned_files"] = []any{"src/a.go", "src/a_test.go"}
	})
	b1251Write(t, filepath.Join(f.workspace, "src"), "a_test.go", "package a\n")
	git := func(args ...string) string {
		out, err := testexec.Command(t, "git", append([]string{"-C", f.workspace, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("add", "src")
	git("commit", "-q", "-m", "B1 work")
	b1251Write(t, f.bin, "gh", b1251Gh)
	if err := os.Chmod(filepath.Join(f.bin, "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	b1251Write(t, f.fake, "gh.json", ci)
	b1251Grant(t, f.hvFixture, scopes...)
	return f, git("rev-parse", "HEAD")
}

const (
	b1251CIGreen = `[{"databaseId":11,"status":"completed","conclusion":"success","name":"ci","event":"push"},{"databaseId":12,"status":"completed","conclusion":"skipped","name":"docs","event":"push"}]`
	b1251CIRed   = `[{"databaseId":11,"status":"completed","conclusion":"success","name":"ci","event":"push"},{"databaseId":13,"status":"completed","conclusion":"failure","name":"go","event":"push"}]`
	b1251CIBusy  = `[{"databaseId":14,"status":"in_progress","conclusion":"","name":"ci","event":"push"}]`
	b1251Waive   = "block|waive|B1|proof|--run|r-test|--file|src/a_test.go|--reason|the test runs in CI, see src/a_test.go:1"
)

// b1251GreenGate signs a green gate.done over the checkout's current bytes.
func b1251GreenGate(f *b612Fixture) {
	files := map[string]any{}
	for _, file := range []string{"src/a_test.go", "src/a.go"} {
		hash, err := gitx.ContentHash(f.workspace, file)
		if err != nil {
			f.t.Fatal(err)
		}
		files[file] = hash
	}
	f.rows(map[string]any{"event": "gate.done", "block": "B1", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true, "skipped": false}}, "files": files})
}

// b1251ProofBlocker is the gate's blocker for src/a_test.go (code and
// detail; "" when none), with the file's current content hash.
func b1251ProofBlocker(f *hvFixture) (string, string) {
	hash, err := gitx.ContentHash(f.workspace, "src/a_test.go")
	if err != nil {
		f.t.Fatal(err)
	}
	rows := []gatecheck.Row{}
	for _, r := range f.ledger() {
		rows = append(rows, r)
	}
	res := gatecheck.Evaluate(gatecheck.Input{Run: "r-test", Block: "B1", Rows: rows, Key: f.key, ProofFiles: []gatecheck.File{{File: "src/a_test.go", Hash: hash}}})
	for _, b := range res.Blockers {
		if b.File == "src/a_test.go" {
			return b.Code, b.Detail
		}
	}
	return "", ""
}

// b1251Unproven is whether the gate still reports src/a_test.go unproven.
func b1251Unproven(f *hvFixture) bool {
	code, _ := b1251ProofBlocker(f)
	return code == "unproven"
}

// B1251 clause 4: the proof waiver needs a green signed gate, green CI and a
// commit that holds the owned files as the checkout does.
func TestB1251ProofWaiveNeedsGreenCI(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	cases := []struct {
		name, ci, want string
		gate           map[string]any
		dirty          bool
	}{
		{name: "no gate record", ci: b1251CIGreen, want: "waive-proof-no-green-gate"},
		{name: "red gate", ci: b1251CIGreen, want: "waive-proof-no-green-gate", gate: map[string]any{"event": "gate.done", "block": "B1", "all_ok": false, "results": []any{map[string]any{"gate": "test", "ok": false, "skipped": false}}, "files": map[string]any{"src/a_test.go": "x"}}},
		{name: "gate without the test", ci: b1251CIGreen, want: "waive-proof-no-green-gate", gate: map[string]any{"event": "gate.done", "block": "B1", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true, "skipped": false}}, "files": map[string]any{"src/a.go": "y"}}},
		{name: "gate on older test bytes", ci: b1251CIGreen, want: "waive-proof-no-green-gate", gate: map[string]any{"event": "gate.done", "block": "B1", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true, "skipped": false}}, "files": map[string]any{"src/a_test.go": "0000000000000000000000000000000000000000000000000000000000000000"}}},
		{name: "failed CI run", ci: b1251CIRed, want: "waive-proof-ci-not-green"},
		{name: "CI still running", ci: b1251CIBusy, want: "waive-proof-ci-not-green"},
		{name: "no CI run", ci: `[]`, want: "waive-proof-ci-not-green"},
		{name: "checkout differs from the commit", ci: b1251CIGreen, want: "waive-proof-commit-differs", dirty: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, sha := b1251ProofFixture(t, c.ci, "waive:proof")
			if c.gate != nil {
				f.rows(c.gate)
			} else if c.want != "waive-proof-no-green-gate" {
				b1251GreenGate(f)
			}
			if c.dirty {
				b1251Write(t, filepath.Join(f.workspace, "src"), "a.go", "changed after the commit\n")
			}
			r := f.run("TestB1251ProofWaiveNeedsGreenCI", "agree", b1251Waive)
			if r.code != 1 || !strings.Contains(r.stderr, c.want) || f.calls() != 0 || len(b1251Events(f.hvFixture, "review.waived")) != 0 {
				t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
			}
			if c.want != "waive-proof-no-green-gate" {
				args, _ := os.ReadFile(filepath.Join(f.fake, "gh.args"))
				if !strings.Contains(string(args), "run list --commit "+sha) {
					t.Fatalf("gh args %q", args)
				}
			}
		})
	}
	t.Run("without the scope it is refused as before", func(t *testing.T) {
		f, _ := b1251ProofFixture(t, b1251CIGreen, "hit:accept")
		b1251GreenGate(f)
		r := f.run("TestB1251ProofWaiveNeedsGreenCI", "agree", b1251Waive)
		if r.code != 2 || !strings.Contains(r.stderr, "block waive needs the human at a terminal to confirm; nothing was recorded") || f.calls() != 0 {
			t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
		}
	})
}

// B1251 clause 4: with every condition true and the judge agreeing, one
// signed autopilot proof waiver; the gate then no longer reports unproven.
func TestB1251ProofWaiveClosePasses(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	t.Run("disagreeing judge records nothing", func(t *testing.T) {
		f, _ := b1251ProofFixture(t, b1251CIGreen, "waive:proof")
		b1251GreenGate(f)
		r := f.run("TestB1251ProofWaiveClosePasses", "disagree", b1251Waive)
		if r.code != 1 || f.calls() != 1 || len(b1251Events(f.hvFixture, "review.waived")) != 0 || !b1251Unproven(f.hvFixture) {
			t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
		}
	})
	t.Run("agreeing judge signs the waiver", func(t *testing.T) {
		f, sha := b1251ProofFixture(t, b1251CIGreen, "waive:proof")
		b1251GreenGate(f)
		if !b1251Unproven(f.hvFixture) {
			t.Fatal("src/a_test.go is not unproven before the waiver")
		}
		r := f.run("TestB1251ProofWaiveClosePasses", "agree", b1251Waive)
		if r.code != 0 || f.calls() != 1 || !strings.Contains(r.stdout, "waived proof in src/a_test.go (by: autopilot") {
			t.Fatalf("exit %d out %q err %q calls %d", r.code, r.stdout, r.stderr, f.calls())
		}
		rows := b1251Events(f.hvFixture, "review.waived")
		if len(rows) != 1 {
			t.Fatalf("rows %#v", rows)
		}
		row := rows[0]
		runs, _ := row["ci_runs"].([]any)
		if row["finding"] != "proof" || row["by"] != "autopilot" || row["grant_id"] != "g1251" || row["sha"] != sha || len(runs) != 2 || row["judge_reason"] != "fine" {
			t.Fatalf("row %#v", row)
		}
		f.verified(row)
		if b1251Unproven(f.hvFixture) {
			t.Fatal("the gate still reports src/a_test.go unproven after the waiver")
		}
		// The waiver holds only for the bytes CI and the judge saw.
		b1251Write(t, filepath.Join(f.workspace, "src"), "a_test.go", "package a\n\n// changed after the waiver\n")
		if code, detail := b1251ProofBlocker(f.hvFixture); code != "autopilot_waiver_invalid" || !strings.Contains(detail, "the file changed after the waiver") {
			t.Fatalf("after src/a_test.go changed the gate says %q %q", code, detail)
		}
	})
}

// b1251LandedFixture: an export-mode block B1 (no worktree) owning src/a.go,
// based on a commit; a sibling then lands a change to src/a.go plus a new
// src/b.go on HEAD. checkout is what src/a.go holds afterwards.
func b1251LandedFixture(t *testing.T, checkout string, scopes ...string) (f *b612Fixture, base, head string) {
	t.Helper()
	f = newB612Fixture(t, true)
	git := func(args ...string) string {
		out, err := testexec.Command(t, "git", append([]string{"-C", f.workspace, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	b1251Write(t, f.workspace, ".gitignore", ".code-forge/\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	base = git("rev-parse", "HEAD")
	b1251Write(t, filepath.Join(f.workspace, "src"), "a.go", "line one\nline two\nline three landed\n")
	b1251Write(t, filepath.Join(f.workspace, "src"), "b.go", "package sibling\n")
	git("add", "src")
	git("commit", "-q", "-m", "B2 lands")
	head = git("rev-parse", "HEAD")
	b1251Write(t, filepath.Join(f.workspace, "src"), "a.go", checkout)
	b1251Patch(t, f.hvFixture, func(record map[string]any) {
		record["blocks"].(map[string]any)["B1"].(map[string]any)["base_sha"] = base
		record["blocks"].(map[string]any)["B1"].(map[string]any)["base_branch"] = "main"
	})
	if len(scopes) > 0 {
		b1251Grant(t, f.hvFixture, scopes...)
	}
	return f, base, head
}

const (
	b1251Landed      = "block|rebase|B1|--run|r-test|--accept-landed"
	b1251HoldsLanded = "line one block\nline two\nline three landed\n"
)

func b1251Base(f *hvFixture) any {
	return f.record()["blocks"].(map[string]any)["B1"].(map[string]any)["base_sha"]
}

// b1251Exported is whether the proof export at base holds src/b.go.
func b1251Exported(t *testing.T, f *hvFixture, base any) bool {
	t.Helper()
	root := t.TempDir()
	exported, err := proofBuildExport(f.workspace, "B1", base, []any{"src/a.go"}, nil, nil, nil, root)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	_, err = os.Stat(filepath.Join(exported.dir, "src", "b.go"))
	return err == nil
}

// b1251RebaseTTY runs block rebase in this process as the human at a terminal.
func b1251RebaseTTY(t *testing.T, f *hvFixture) (int, string, string) {
	t.Helper()
	rebaseTestTTY(t, true, humanask.Confirmed)
	t.Setenv("HOME", f.home)
	t.Setenv("CODE_FORGE_NODE", "/nonexistent")
	t.Setenv("CODE_FORGE_NO_ERROR_LOG", "1")
	files := [2]*os.File{}
	for i := range files {
		file, err := os.CreateTemp(t.TempDir(), "out-")
		if err != nil {
			t.Fatal(err)
		}
		files[i] = file
	}
	out, errOut := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = files[0], files[1]
	code := runBlockRebase([]string{"B1", "--run", "r-test", "--accept-landed"})
	os.Stdout, os.Stderr = out, errOut
	texts := [2]string{}
	for i, file := range files {
		file.Close()
		data, _ := os.ReadFile(file.Name())
		texts[i] = string(data)
	}
	return code, texts[0], texts[1]
}

// B1251 clause 5: an export-mode block whose checkout already holds the
// landed change moves its base to HEAD with a signed block.rebase row, and
// the proof export then holds the landed sibling file.
func TestB1251AcceptLandedExport(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	t.Run("no scope: refused as before, base stays", func(t *testing.T) {
		f, base, _ := b1251LandedFixture(t, b1251HoldsLanded)
		r := f.run("TestB1251AcceptLandedExport", "agree", b1251Landed)
		if r.code == 0 || f.calls() != 0 || b1251Base(f.hvFixture) != base || len(b1251Events(f.hvFixture, "block.rebase")) != 0 {
			t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
		}
	})
	t.Run("disagreeing judge: base stays", func(t *testing.T) {
		f, base, _ := b1251LandedFixture(t, b1251HoldsLanded, "rebase:accept-landed")
		r := f.run("TestB1251AcceptLandedExport", "disagree", b1251Landed)
		if r.code != 1 || f.calls() != 1 || b1251Base(f.hvFixture) != base || len(b1251Events(f.hvFixture, "block.rebase")) != 0 {
			t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
		}
	})
	t.Run("autopilot under the scope with the judge", func(t *testing.T) {
		f, base, head := b1251LandedFixture(t, b1251HoldsLanded, "rebase:accept-landed")
		if b1251Exported(t, f.hvFixture, base) {
			t.Fatal("the export at the old base already holds src/b.go")
		}
		r := f.run("TestB1251AcceptLandedExport", "agree", b1251Landed)
		if r.code != 0 || f.calls() != 1 || b1251Base(f.hvFixture) != head {
			t.Fatalf("exit %d out %q err %q calls %d", r.code, r.stdout, r.stderr, f.calls())
		}
		rows := b1251Events(f.hvFixture, "block.rebase")
		if len(rows) != 1 {
			t.Fatalf("rows %#v", rows)
		}
		row := rows[0]
		files, _ := row["accepted_landed"].([]any)
		if row["export"] != true || len(files) != 1 || files[0] != "src/a.go" || row["old_base"] != base || row["new_base"] != head ||
			row["by"] != "autopilot" || row["grant_id"] != "g1251" || row["judge_reason"] != "fine" {
			t.Fatalf("row %#v", row)
		}
		f.verified(row)
		if !b1251Exported(t, f.hvFixture, b1251Base(f.hvFixture)) {
			t.Fatal("the proof export after the rebase lacks the landed sibling file src/b.go")
		}
		if data, _ := os.ReadFile(filepath.Join(f.workspace, "src", "a.go")); string(data) != b1251HoldsLanded {
			t.Fatalf("the checkout changed: %q", data)
		}
	})
	t.Run("human at a terminal needs no judge", func(t *testing.T) {
		f, _, head := b1251LandedFixture(t, b1251HoldsLanded)
		code, _, stderr := b1251RebaseTTY(t, f.hvFixture)
		rows := b1251Events(f.hvFixture, "block.rebase")
		if code != 0 || f.calls() != 0 || b1251Base(f.hvFixture) != head || len(rows) != 1 || rows[0]["by"] != "human" || rows[0]["export"] != true {
			t.Fatalf("exit %d err %q calls %d rows %#v", code, stderr, f.calls(), rows)
		}
	})
}

// B1251 clause 5: a checkout that lacks (or conflicts with) the landed change
// is refused with owned-conflict and the base stays.
// B1251 clause 5: a landed mode change (chmod +x) counts as a landed change;
// a checkout without it is refused, with it the base moves.
func TestB1251AcceptLandedModeChange(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	f, base, _ := b1251LandedFixture(t, b1251HoldsLanded, "rebase:accept-landed")
	git := func(args ...string) string {
		out, err := testexec.Command(t, "git", append([]string{"-C", f.workspace, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// HEAD's src/a.go: the landed bytes, now executable; the checkout keeps 0644.
	path := filepath.Join(f.workspace, "src", "a.go")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	git("add", "src/a.go")
	git("commit", "-q", "-m", "B3 makes a.go executable")
	head := git("rev-parse", "HEAD")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	r := f.run("TestB1251AcceptLandedModeChange", "agree", b1251Landed)
	if r.code != 1 || !strings.Contains(r.stderr, "owned-conflict") || f.calls() != 0 || b1251Base(f.hvFixture) != base {
		t.Fatalf("mode missing: exit %d err %q calls %d", r.code, r.stderr, f.calls())
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	r = f.run("TestB1251AcceptLandedModeChange", "agree", b1251Landed)
	if r.code != 0 || b1251Base(f.hvFixture) != head {
		t.Fatalf("mode held: exit %d err %q", r.code, r.stderr)
	}
}

func TestB1251AcceptLandedMissingChangeRefused(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	for name, checkout := range map[string]string{
		"missing":  "line one block\nline two\nline three\n",
		"conflict": "line one\nline two\nline three mine\n",
	} {
		t.Run(name, func(t *testing.T) {
			f, base, _ := b1251LandedFixture(t, checkout, "rebase:accept-landed")
			r := f.run("TestB1251AcceptLandedMissingChangeRefused", "agree", b1251Landed)
			if r.code != 1 || !strings.Contains(r.stderr, "owned-conflict") || !strings.Contains(r.stderr, "src/a.go") || f.calls() != 0 ||
				b1251Base(f.hvFixture) != base || len(b1251Events(f.hvFixture, "block.rebase")) != 0 {
				t.Fatalf("exit %d err %q calls %d", r.code, r.stderr, f.calls())
			}
			code, _, stderr := b1251RebaseTTY(t, f.hvFixture)
			if code != 1 || !strings.Contains(stderr, "owned-conflict") || b1251Base(f.hvFixture) != base {
				t.Fatalf("tty: exit %d err %q", code, stderr)
			}
		})
	}
}

// b1251Revert ends the grant, checks digest lists the act's row as kind and
// reverts it as the owner at a terminal.
func b1251Revert(t *testing.T, f *hvFixture, event, kind string) {
	t.Helper()
	acts := b1251Events(f, event)
	if len(acts) == 0 {
		t.Fatalf("no %s row to revert", event)
	}
	mac, _ := acts[len(acts)-1]["mac"].(string)
	id := "dg-" + mac[:12]
	b1251Patch(t, f, func(record map[string]any) {
		record["autopilot"].(map[string]any)["until"] = "2026-11-14T09:00:00.000Z"
	})
	apdgClock(t)
	b493HumanSeam(t, true, humanask.Confirmed)
	_, out, _ := apdgSettleCall(t, f, "digest", "--run", "r-test")
	if !strings.Contains(out, id+" "+kind+" ") {
		t.Fatalf("digest does not list %s as %s:\n%s", id, kind, out)
	}
	code, out, errText := apdgSettleCall(t, f, "revert", id, "--run", "r-test")
	if code != 0 || !strings.HasPrefix(out, "run r-test: "+kind+" "+id+" reverted (by: human)\n") {
		t.Fatalf("revert = %d %q %q", code, out, errText)
	}
	reverts := b1251Events(f, "autopilot.revert")
	if len(reverts) != 1 || reverts[0]["kind"] != kind || reverts[0]["digest_id"] != id {
		t.Fatalf("revert rows %#v", reverts)
	}
	f.verified(reverts[0])
	if _, out, _ = apdgSettleCall(t, f, "digest", "--run", "r-test"); strings.Contains(out, id) {
		t.Fatalf("the reverted act is still listed:\n%s", out)
	}
}

// B1251 clause 7: autopilot revert undoes each owner verb autopilot used.
func TestB1251RevertEachKind(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	t.Run("acceptance amend: the old acceptance comes back", func(t *testing.T) {
		f := newB612Fixture(t, true)
		b1251Grant(t, f.hvFixture, "acceptance:amend")
		before := b1251Acceptance(f.hvFixture)
		file := b1251Write(t, f.tmp, "acc.json", `[{"clause":"c1 said more plainly","tests":["t1"]}]`)
		if r := f.run("TestB1251RevertEachKind", "agree", "block|amend-acceptance|B1|--run|r-test|--acceptance|"+file+"|--reason|wording only, see clause 1"); r.code != 0 {
			t.Fatalf("amend: %d %q", r.code, r.stderr)
		}
		b1251Revert(t, f.hvFixture, "block.acceptance_amended", "acceptance-amend")
		if got := b1251Acceptance(f.hvFixture); got != before {
			t.Fatalf("acceptance after revert %s, want %s", got, before)
		}
		rows := b1251Events(f.hvFixture, "block.acceptance_amended")
		if len(rows) != 2 || rows[1]["by"] != "human" {
			t.Fatalf("amended rows %#v", rows)
		}
		f.verified(rows[1])
	})
	t.Run("hit accept: the hit counts again", func(t *testing.T) {
		f := newB612Fixture(t, true)
		b1251Grant(t, f.hvFixture, "hit:accept")
		transcript := b1251Write(t, f.tmp, "t.txt", b1251Transcript)
		if r := f.run("TestB1251RevertEachKind", "agree", "block|accept-hit|B1|--run|r-test|--line|2|--transcript|"+transcript+"|--reason|the line only names the command"); r.code != 0 {
			t.Fatalf("accept-hit: %d %q", r.code, r.stderr)
		}
		if b1251HitOpen(b1251Gate(f.hvFixture)) {
			t.Fatal("the hit is open before the revert")
		}
		b1251Revert(t, f.hvFixture, "rule_break.accepted", "hit-accept")
		if !b1251HitOpen(b1251Gate(f.hvFixture)) {
			t.Fatal("the reverted hit no longer blocks the gate")
		}
	})
	t.Run("proof waive: the test is unproven again", func(t *testing.T) {
		f, _ := b1251ProofFixture(t, b1251CIGreen, "waive:proof")
		b1251GreenGate(f)
		if r := f.run("TestB1251RevertEachKind", "agree", b1251Waive); r.code != 0 {
			t.Fatalf("waive: %d %q", r.code, r.stderr)
		}
		if b1251Unproven(f.hvFixture) {
			t.Fatal("unproven before the revert")
		}
		b1251Revert(t, f.hvFixture, "review.waived", "proof-waive")
		if !b1251Unproven(f.hvFixture) {
			t.Fatal("the reverted proof waiver still counts")
		}
	})
	t.Run("accept landed: the old base comes back", func(t *testing.T) {
		f, base, head := b1251LandedFixture(t, b1251HoldsLanded, "rebase:accept-landed")
		if r := f.run("TestB1251RevertEachKind", "agree", b1251Landed); r.code != 0 || b1251Base(f.hvFixture) != head {
			t.Fatalf("accept-landed: %d %q", r.code, r.stderr)
		}
		b1251Revert(t, f.hvFixture, "block.rebase", "accept-landed")
		if got := b1251Base(f.hvFixture); got != base {
			t.Fatalf("base after revert %v, want %s", got, base)
		}
		rows := b1251Events(f.hvFixture, "block.rebase")
		if len(rows) != 2 || rows[1]["by"] != "human" || rows[1]["new_base"] != base {
			t.Fatalf("rebase rows %#v", rows)
		}
	})
}

// b1251Binnacle refreshes the run's binnacle and returns its text.
func b1251Binnacle(t *testing.T, f *hvFixture) string {
	t.Helper()
	path, _, err := bnRefresh(f.home, "r-test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// B1251 clause 6: the binnacle lists each owner verb autopilot used, after
// the auto-passed audit section, and has no such section when none was used.
func TestB1251BinnacleOwnerVerbs(t *testing.T) {
	if os.Getenv("BLOCK_HV_CHILD") == "1" {
		blockHVChild()
	}
	f, _ := b1251ProofFixture(t, b1251CIGreen, "waive:proof", "acceptance:amend")
	if text := b1251Binnacle(t, f.hvFixture); strings.Contains(text, "## Owner verbs used") {
		t.Fatalf("section present with no owner verb used:\n%s", text)
	}
	b1251GreenGate(f)
	if r := f.run("TestB1251BinnacleOwnerVerbs", "agree", b1251Waive); r.code != 0 {
		t.Fatalf("waive: %d %q", r.code, r.stderr)
	}
	file := b1251Write(t, f.tmp, "acc.json", `[{"clause":"c1 said more plainly","tests":["t1"]}]`)
	if r := f.run("TestB1251BinnacleOwnerVerbs", "agree", "block|amend-acceptance|B1|--run|r-test|--acceptance|"+file+"|--reason|wording only, see clause 1"); r.code != 0 {
		t.Fatalf("amend: %d %q", r.code, r.stderr)
	}
	ids := []string{}
	for _, event := range []string{"review.waived", "block.acceptance_amended"} {
		rows := b1251Events(f.hvFixture, event)
		mac, _ := rows[0]["mac"].(string)
		ids = append(ids, "dg-"+mac[:12])
	}
	text := b1251Binnacle(t, f.hvFixture)
	at := strings.Index(text, "## Owner verbs used")
	if at < 0 {
		t.Fatalf("no owner verbs section:\n%s", text)
	}
	if passed := strings.Index(text, "## Passed by autopilot — please audit"); passed > at {
		t.Fatalf("owner verbs section before the auto-passed audit:\n%s", text)
	}
	section := text[at:]
	if end := strings.Index(section, "## Open questions"); end > 0 {
		section = section[:end]
	}
	for _, want := range []string{"| Verb | Block | File / clause / line | Judge reason | Evidence | Revert id |",
		"| waive-proof | B1 | src/a_test.go (CI green on ", "| fine | src/a_test.go, ci:", "| " + ids[0] + " |",
		"| amend-acceptance | B1 | acceptance (1 clauses) | fine | clause 1 | " + ids[1] + " |"} {
		if !strings.Contains(section, want) {
			t.Fatalf("section lacks %q:\n%s", want, section)
		}
	}
	t.Run("accept-hit and accept-landed rows", func(t *testing.T) {
		f, base, head := b1251LandedFixture(t, b1251HoldsLanded, "hit:accept", "rebase:accept-landed")
		transcript := b1251Write(t, f.tmp, "t.txt", b1251Transcript)
		if r := f.run("TestB1251BinnacleOwnerVerbs", "agree", "block|accept-hit|B1|--run|r-test|--line|2|--transcript|"+transcript+"|--reason|the line only names the command"); r.code != 0 {
			t.Fatalf("accept-hit: %d %q", r.code, r.stderr)
		}
		if r := f.run("TestB1251BinnacleOwnerVerbs", "agree", b1251Landed); r.code != 0 {
			t.Fatalf("accept-landed: %d %q", r.code, r.stderr)
		}
		ids := []string{}
		for _, event := range []string{"rule_break.accepted", "block.rebase"} {
			rows := b1251Events(f.hvFixture, event)
			if len(rows) != 1 {
				t.Fatalf("%s rows %#v", event, rows)
			}
			mac, _ := rows[0]["mac"].(string)
			ids = append(ids, "dg-"+mac[:12])
		}
		text := b1251Binnacle(t, f.hvFixture)
		at := strings.Index(text, "## Owner verbs used")
		if at < 0 {
			t.Fatalf("no owner verbs section:\n%s", text)
		}
		section := text[at:]
		for _, want := range []string{
			"| accept-hit | B1 | rm-rf at " + transcript + ":2 | fine | " + transcript + ":2 | " + ids[0] + " |",
			"| accept-landed | B1 | src/a.go (base " + base[:12] + " → " + head[:12] + ") | fine | src/a.go | " + ids[1] + " |"} {
			if !strings.Contains(section, want) {
				t.Fatalf("section lacks %q:\n%s", want, section)
			}
		}
	})
}
