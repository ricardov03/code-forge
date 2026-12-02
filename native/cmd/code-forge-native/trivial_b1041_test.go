package main

import (
	"encoding/json"
	"fmt"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1041TrivialLimits(t *testing.T) {
	for _, lines := range []int{40, 41} {
		t.Run(fmt.Sprint(lines), func(t *testing.T) {
			f := newB667GateFixtureOn(t, map[string]string{"go.mod": "module test\n\ngo 1.23\n", "a.txt": "old\n"}, nil, nil)
			if err := os.WriteFile(filepath.Join(f.repo, "a.txt"), []byte(strings.Repeat("new\n", lines-1)), 0600); err != nil {
				t.Fatal(err)
			}
			entry := ledger.Object{{Key: "kind", Value: "trivial"}, {Key: "owned_files", Value: []any{"a.txt"}}}
			blocks, ok := lightLimits(f.repo, "HEAD", "", entry, []string{"a.txt"}, nil)
			if !ok {
				t.Fatal("limits could not measure the diff")
			}
			if lines == 40 {
				if len(blocks) != 0 {
					t.Fatalf("exactly 40 changed lines: %v", blocks)
				}
			} else if len(blocks) != 1 || blocks[0].Code != "trivial_limits" || blocks[0].Detail != "1 files, 41 lines exceed trivial block limits (2 files, 40 lines); reopen as code at attempt n+1" {
				t.Fatalf("41 changed lines: %v", blocks)
			}
		})
	}
}

func TestB1041TrivialSpawnLevel(t *testing.T) {
	w := b549Fixture(t, "ok", strings.Replace(b549Record, `"B1":{`, `"B1":{"kind":"trivial","level":"L0","attempt":1,`, 1))
	for _, requested := range []string{"L0", "L1", "L2", "L3"} {
		code, out, errText := b460Call(t, "spawn", "--level", requested, "--role", "coder", "--brief", "brief.md", "--run", "r1", "--block", "B1", "--print-argv")
		var got struct {
			Model, Provider string
			Effort          any
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.Model != "claude-x" || got.Provider != "anthropic" || got.Effort != nil {
			t.Fatalf("trivial spawn requested %s must use L0: code=%d out=%s stderr=%s err=%v", requested, code, out, errText, err)
		}
	}
	// Model the record produced by the permitted code-attempt escalation;
	// TestB1041TrivialEscalation checks the actual reopen boundary.
	record, err := state.ReadRun(filepath.Join(w, "home"), "r1")
	if err != nil {
		t.Fatal(err)
	}
	entry := blockObject(blockObject(record.Get("blocks")).Get("B1"))
	entry.Set("kind", "code")
	entry.Set("level", "L1")
	entry.Set("attempt", int64(2))
	if err := state.SaveRun(filepath.Join(w, "home"), record); err != nil {
		t.Fatal(err)
	}
	code, out, errText := b460Call(t, "spawn", "--level", "L1", "--role", "coder", "--brief", "brief.md", "--run", "r1", "--block", "B1", "--print-argv")
	var got struct{ Effort string }
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.Effort != "high" {
		t.Fatalf("escalated code spawn must use L1: code=%d out=%s stderr=%s err=%v", code, out, errText, err)
	}
}
