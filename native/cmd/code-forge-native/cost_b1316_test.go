package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1316: the total_cost_usd of a claude answer is the usd of its row, and
// every place that adds up a run counts that amount.

// b1316Fake makes the claude of the fixture print an answer whose tokens cost
// 0.3177 on the price table at L1, while the CLI itself says 0.9912.
func b1316Fake(t *testing.T, f runFixture, answer string) {
	t.Helper()
	b460Write(t, filepath.Join(f.workspace, "bin", "claude"), "#!/bin/sh\ncat > /dev/null\ncat <<'EOF'\n"+
		`{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"done","structured_output":`+answer+`,"total_cost_usd":0.9912,"usage":{"input_tokens":4,"cache_creation_input_tokens":21000,"cache_read_input_tokens":84000,"output_tokens":900}}`+"\nEOF\n")
}

func TestB1316ReportedCostIsRecordedAndCounted(t *testing.T) {
	f := b482Fixture(t, "1", "", `,"started_at":"2020-01-01T00:00:00.000Z","worker":null,"blocks":{}`)
	b1316Fake(t, f, `{"passed":true,"summary":"fine","reviewed_hunks":["h1"],"findings":[]}`)
	code, out, errText := b482Spawn(t)
	if code != 0 {
		t.Fatalf("spawn = %d\n%s\n%s", code, out, errText)
	}
	want := `"tokens_in":105004,"tokens_out":900,"tokens_source":"reported","usd":0.9912,"cost_source":"reported","duration_ms":N`
	if rows := b482Rows(t, f.home); len(rows) != 1 || !strings.Contains(rows[0], want) {
		t.Errorf("ledger rows = %v, want one with %s", rows, want)
	}
	if code, out, errText := b460Call(t, "run", "status", "--run", "r1"); code != 0 || !strings.Contains(out, `"spent_usd":0.9912,`) {
		t.Errorf("run status = %d, want spent_usd 0.9912\n%s\n%s", code, out, errText)
	}
	if code, out, errText := b456Report(t, "--slug", "unit"); code != 0 || !strings.Contains(out, "run r1: $0.9912 · 1 session(s)") {
		t.Errorf("report = %d, want $0.9912 for the run\n%s\n%s", code, out, errText)
	}
	// 0.9912 leaves no room for one more session under budget.usd 1; the
	// price table (0.3177) would let it start.
	if code, out, _ := b482Spawn(t); code != 3 || !strings.Contains(out, "budget.usd 1.00 would be exceeded: spent 0.99, this session about 0.02") {
		t.Errorf("second spawn = %d, want the budget refusal\n%s", code, out)
	}
}

// The author command prints the same amount as the row of its session.
func TestB1316AuthorPrintsTheReportedCost(t *testing.T) {
	f, _ := newB550Fixture(t, "anthropic")
	b1316Fake(t, f, `{"draft":"# Plan\n","questions":[]}`)
	code, out, errText := b460Call(t, "author", "--job", "plan", "--brief", "brief.md", "--facts", "facts.md")
	if code != 0 || !strings.Contains(out, `"usd_estimated":0.9912}`) {
		t.Fatalf("author = %d, want usd_estimated 0.9912\n%s\n%s", code, out, errText)
	}
	// A row without an amount above zero is counted from its tokens.
	if usd := b550CostUSD("anthropic", ledger.Object{{Key: "usd", Value: 0.0}, {Key: "tokens_in", Value: 1000.0}}); usd != 0.03 {
		t.Errorf("cost of a row with usd 0 = %v, want 0.03", usd)
	}
}
