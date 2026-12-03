package main

import (
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1124SkippedGate(t *testing.T) {
	f := newCloseReviewFixture(t, 1)
	for _, owns := range []bool{true, false} {
		for _, skipped := range []bool{true, false} {
			entry := ledger.Object{{Key: "owned_files", Value: []any{"file0.txt"}}}
			if owns {
				entry.Set("test_files", []any{"pkg/value_test.go"})
			}
			rows := []gatecheck.Row{{"event": "gate.done", "block": "B1", "all_ok": true, "results": []any{map[string]any{"gate": "test", "ok": true, "skipped": skipped}}}}
			check, supported := closeTestGate(f.top, "HEAD", "r-close-fixture", "B1", entry, rows)
			want := owns && skipped
			if !supported || (len(check.Blockers) > 0) != want {
				t.Fatalf("owns=%v skipped=%v: %+v supported=%v", owns, skipped, check, supported)
			}
		}
	}
	// Legacy summaries may omit skipped, but a missing test summary is
	// still insufficient when a block owns tests.
	entry := ledger.Object{{Key: "owned_files", Value: []any{"pkg/value_test.go"}}}
	for _, present := range []bool{true, false} {
		var results []any
		if present {
			results = []any{map[string]any{"gate": "test", "ok": true}}
		}
		check, supported := closeTestGate(f.top, "HEAD", "r-close-fixture", "B1", entry, []gatecheck.Row{{"event": "gate.done", "block": "B1", "all_ok": true, "results": results}})
		if !supported || (len(check.Blockers) == 0) != present {
			t.Fatalf("legacy summary present=%v: %+v", present, check)
		}
	}
}

// Exercise the real close on two independent blocks, beyond the proof
// evaluator matrix in gatecheck/b1124_test.go: invalid proof never closes one.
func TestB1124UniformCloseProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, name := range []string{"first-block", "second-block"} {
		t.Run(name, func(t *testing.T) {
			f := newCloseReviewFixture(t, 1)
			b493Approve(t, f)
			file := "pkg/value_test.go"
			closeFixtureWrite(t, filepath.Join(f.top, file), []byte("package value\nimport \"testing\"\nfunc TestValue(t *testing.T) { t.Fatal(\"fixture\") }\n"))
			hash, err := gitx.ContentHash(f.top, file)
			if err != nil {
				t.Fatal(err)
			}
			record, err := state.ReadRun(f.home, "r-close-fixture")
			if err != nil {
				t.Fatal(err)
			}
			blocks := blockObject(record.Get("blocks"))
			entry := blockObject(blocks.Get("B1"))
			entry.Set("owned_files", []any{"file0.txt", file})
			entry.Set("test_files", []any{file})
			if name == "second-block" {
				entry.Set("owned_files", []any{"file0.txt", "pkg"})
				entry.Set("test_files", []any{})
			}
			blocks.Set("B1", entry)
			record.Set("blocks", blocks)
			if err := state.SaveRun(f.home, record); err != nil {
				t.Fatal(err)
			}
			part := ticket.Parts{Run: "r-close-fixture", Block: "B1", File: file, ContentHash: hash}
			f.parts = append(f.parts, part)
			if err := f.result(part, "approved"); err != nil {
				t.Fatal(err)
			}
			b493Sign(t, f,
				ledger.Object{{Key: "event", Value: "proof"}, {Key: "block", Value: "B1"}, {Key: "step", Value: "red-green"}, {Key: "test", Value: file}, {Key: "runner", Value: "go"}, {Key: "red", Value: "RED_INVALID"}, {Key: "red_kind", Value: "compile"}, {Key: "proven", Value: false}, {Key: "covers", Value: []any{file}}},
				ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "block", Value: "B1"}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}}}}})
			code, out, errs, reason := b493Close(f)
			if code != 1 || reason != 0 || !strings.Contains(out, "unproven "+file) {
				t.Fatalf("invalid proof close: %d %s %s %v", code, out, errs, reason)
			}
		})
	}
}
