package gates

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// gateTestTimeoutMs is the gate time limit for tests whose point is not the
// limit. B1215: under full-suite load a gate child (started at nice 10
// through the nice trampoline) took over 1 s to run a two-line script, so a
// 1 s limit failed these tests with TIMEOUT. 30 s is the product minimum
// for gates.timeout_s.
const gateTestTimeoutMs = 30000

func TestB1092ScopedGateSelection(t *testing.T) {
	for _, tc := range []struct {
		name, gate string
		argv       []string
		scope      Scope
		want       string
	}{
		{"empty_tests", "test", []string{"test", "./...", "{test_files}"}, Scope{Kind: "changed"}, ""},
		{"empty_changes", "types", []string{"vet", "./...", "{changed_files}"}, Scope{Kind: "changed", Files: []string{"a_test.go"}}, ""},
		{"runner_filtered", "test", []string{"test", "{test_files}"}, Scope{Kind: "related", Files: []string{"foreign.test.mjs"}}, ""},
		{"selected_tests", "test", []string{"test", "{test_files}"}, Scope{Kind: "changed", Files: []string{"a_test.go", "foreign.test.mjs"}}, "test\na_test.go\n"},
		{"selected_changes", "types", []string{"vet", "{changed_files}"}, Scope{Kind: "changed", Changed: []string{"a.go"}}, "vet\na.go\n"},
		{"both_tokens", "test", []string{"test", "{test_files}", "{changed_files}"}, Scope{Kind: "changed", Changed: []string{"a.go"}}, "test\na.go\n"},
		{"explicit_full", "test", []string{"test", "./...", "{test_files}"}, Scope{Kind: "full", Reason: "explicit"}, "test\n./...\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "calls")
			bin := filepath.Join(dir, "go")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$B1092_LOG\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			// No repository exists here. Any new git probe fails; any executed
			// command is recorded, including an accidentally unfiltered suite.
			p := Plan{Commands: map[string]*Command{tc.gate: {Argv: append([]string{bin}, tc.argv...), Env: map[string]string{"B1092_LOG": log}}}}
			starts := 0
			old := afterGateStart
			afterGateStart = func(int) { starts++ }
			t.Cleanup(func() { afterGateStart = old })
			results, ok, err := Run(context.Background(), p, dir, "", gateTestTimeoutMs, tc.scope)
			if err != nil || !ok {
				t.Fatalf("Run: ok=%v err=%v results=%v", ok, err, results)
			}
			data, err := os.ReadFile(log)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(data) != tc.want {
				t.Fatalf("command recorder=%q, want %q", data, tc.want)
			}
			seen := 0
			for _, result := range results {
				r := result.(ledger.Object)
				if r.Get("gate") != tc.gate {
					continue
				}
				seen++
				if tc.want == "" {
					message := "no tests selected for " + tc.gate + ": skipped"
					if starts != 0 || r.Get("skipped") != true || r.Get("ok") != true || r.Get("message") != message || !strings.Contains(r.Get("stdout").(string), message) || r.Get("scope") != tc.scope.Kind {
						t.Fatalf("empty selection started %d children or lost skip evidence: %v", starts, r)
					}
				} else if starts != 1 || r.Get("skipped") != false {
					t.Fatalf("selected command: starts=%d row=%v", starts, r)
				}
			}
			if seen != 1 {
				t.Fatalf("got %d rows for %s", seen, tc.gate)
			}
		})
	}
}
