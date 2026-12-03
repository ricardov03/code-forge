package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestHandoverTelemetry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODE_FORGE_NODE", filepath.Join(home, "missing-node"))
	t.Setenv("CODE_FORGE_HANDOVER_LOG", "1")
	t.Setenv("CODE_FORGE_NATIVE", "1")
	// B690a: an unknown verb writes nothing; a refusal (here with the
	// default unrouted reason) writes one private-safe row, exit 1
	code, _ := run([]string{"private-verb", "private-value"})
	if code != 2 {
		t.Fatalf("unknown verb exit = %d, want 2 (B878)", code)
	}
	if _, err := os.Stat(handoverLogPath()); err == nil {
		t.Fatal("an unknown verb wrote a hand-over row")
	}
	code = refuseUnported([]string{"private-verb", "private-value"})
	if code != 1 {
		t.Fatalf("refusal exit = %d, want 1", code)
	}
	data, err := os.ReadFile(filepath.Join(home, ".code-forge", "native", "handovers.jsonl"))
	if err != nil {
		t.Fatalf("one handover must write one row: %v", err)
	}
	var row map[string]string
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	if len(row) != 5 || row["reason"] != "unrouted" || row["verb"] != "unknown" || row["sub"] != "unknown" {
		t.Fatalf("unexpected private-safe row: %#v", row)
	}
	if _, err := time.Parse(time.RFC3339Nano, row["at"]); err != nil {
		t.Fatalf("invalid UTC timestamp %q: %v", row["at"], err)
	}
	seen := map[string]bool{}
	pattern := regexp.MustCompile(`^[a-z]+(?:-[a-z]+)*(?::[a-z]+(?:-[a-z]+)*)?$`)
	for _, reason := range handoverReasons {
		if seen[reason] || !pattern.MatchString(reason) {
			t.Fatalf("reason must be unique and kebab-case: %q", reason)
		}
		seen[reason] = true
		recordHandover([]string{"block", "close", "/private/customer", "--report", "secret-id"}, reason)
	}
	data, err = os.ReadFile(handoverLogPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != len(handoverReasons)+1 {
		t.Fatalf("helper wrote %d rows, want %d", len(lines), len(handoverReasons)+1)
	}
	for i, line := range lines[1:] {
		var got handoverRow
		if err := json.Unmarshal(line, &got); err != nil {
			t.Fatal(err)
		}
		if got.Reason != handoverReasons[i] || got.Verb != "block" || got.Sub != "close" || got.Version != version {
			t.Fatalf("reason %d: incorrect helper row %#v", i, got)
		}
	}
	for _, args := range [][]string{{"review-file", "/private/customer"}, {"block", "--report", "close"}, {"doctor", "secret-id"}} {
		_, sub := handoverCommand(args)
		if sub != "unknown" {
			t.Fatalf("private argument treated as subcommand for %q: %q", args, sub)
		}
	}
	t.Setenv("CODE_FORGE_HANDOVER_LOG", "0")
	recordHandover([]string{"doctor"}, "unrouted")
	after, _ := os.ReadFile(handoverLogPath())
	if !bytes.Equal(after, data) {
		t.Fatal("CODE_FORGE_HANDOVER_LOG=0 changed log")
	}
	t.Setenv("CODE_FORGE_HANDOVER_LOG", "1")
}

// TestB760NativeZeroStillLogsHandover: CODE_FORGE_NATIVE=0 was Node's switch;
// with Node gone it no longer turns the handover log off.
func TestB760NativeZeroStillLogsHandover(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODE_FORGE_HANDOVER_LOG", "1")
	t.Setenv("CODE_FORGE_NATIVE", "0")
	recordHandover([]string{"doctor"}, "unrouted")
	data, err := os.ReadFile(handoverLogPath())
	if err != nil || !bytes.Contains(data, []byte(`"doctor"`)) {
		t.Fatalf("CODE_FORGE_NATIVE=0 dropped the handover row: %q %v", data, err)
	}
}

func TestHandoverCommandVocabulary(t *testing.T) {
	// Keep the single production allowlist aligned with both public routers.
	verbs := map[string]bool{}
	for verb := range routes {
		verbs[verb] = true
	}
	for _, verb := range b690bNodeVerbs {
		verbs[verb] = true
	}
	for verb := range verbs {
		if got, sub := handoverCommand([]string{verb}); got != verb || sub != "" {
			t.Errorf("public verb %q recorded as (%q, %q)", verb, got, sub)
		}
	}
	for verb := range handoverCommands {
		if !verbs[verb] {
			t.Errorf("allowlisted verb %q is not a public command", verb)
		}
	}
	for sub := range designSubs {
		if got, gotSub := handoverCommand([]string{"design", sub}); got != "design" || gotSub != sub {
			t.Errorf("design subcommand %q recorded as (%q, %q)", sub, got, gotSub)
		}
	}
	// B1069/B1072–B1076 and B1077: public benchmark and hook subcommands.
	for sub := range benchSubs {
		if got, gotSub := handoverCommand([]string{"bench", sub}); got != "bench" || gotSub != sub {
			t.Errorf("bench subcommand %q recorded as (%q, %q)", sub, got, gotSub)
		}
	}
	for sub := range mvpSubs {
		if got, gotSub := handoverCommand([]string{"mvp", sub}); got != "mvp" || gotSub != sub {
			t.Errorf("mvp subcommand %q recorded as (%q, %q)", sub, got, gotSub)
		}
	}
	for _, tt := range []struct {
		args      []string
		verb, sub string
	}{
		{nil, "", ""},
		{[]string{"my-secret-project-name"}, "unknown", ""},
		{[]string{"/private/customer", "close"}, "unknown", "unknown"},
		{[]string{"bench"}, "bench", ""},
		{[]string{"bench", "mvp"}, "bench", "mvp"},
		{[]string{"bench", "review"}, "bench", "review"},
		{[]string{"hook", "install"}, "hook", "install"},
		{[]string{"hook", "private-value"}, "hook", "unknown"},
		{[]string{"mvp", "private-value"}, "mvp", "unknown"},
		{[]string{"doctor", "close"}, "doctor", "unknown"},
		{[]string{"block", "my-secret-project-name"}, "block", "unknown"},
		{[]string{"block", "join"}, "block", "unknown"},
		{[]string{"block", "--report", "close"}, "block", "unknown"},
		{[]string{"block", "close", "private-id"}, "block", "close"},
		{[]string{"block", "amend-acceptance"}, "block", "amend-acceptance"},
		{[]string{"logs", "handovers"}, "logs", "handovers"},
		{[]string{"keys", "set"}, "keys", "set"},
		{[]string{"autopilot", "approve"}, "autopilot", "approve"},
		{[]string{"pipeline", "next"}, "pipeline", "next"},
		{[]string{"architect", "check"}, "architect", "check"},
		{[]string{"architect", "apply"}, "architect", "apply"},
		{[]string{"architect", "rules"}, "architect", "rules"},
		{[]string{"architect", "docs-check"}, "architect", "docs-check"},
		{[]string{"design", "review", "import", "/private/customer.json"}, "design", "review"},
		{[]string{"design", "approve", "private-screen@v1"}, "design", "approve"},
		{[]string{"design", "my-secret-project-name"}, "design", "unknown"},
		{[]string{"design", "import"}, "design", "unknown"},
		{[]string{"memory", "list"}, "memory", "list"},
		{[]string{"memory", "capture"}, "memory", "capture"},
		{[]string{"memory", "audit"}, "memory", "audit"},
		{[]string{"gates", "precommit"}, "gates", "precommit"},
		{[]string{"run", "end"}, "run", "end"},
		{[]string{"run", "resume"}, "run", "unknown"},
	} {
		if verb, sub := handoverCommand(tt.args); verb != tt.verb || sub != tt.sub {
			t.Errorf("handoverCommand(%q) = (%q, %q), want (%q, %q)", tt.args, verb, sub, tt.verb, tt.sub)
		}
	}
}
