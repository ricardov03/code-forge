package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1116LateRereview(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	key := []byte(strings.Repeat("k", 32))
	for _, name := range []string{"fixed-approved", "no-rereview", "same-content", "prior-approval", "unsigned-approval", "later-denial", "missing-late-hash"} {
		t.Run(name, func(t *testing.T) {
			lateHash := "old"
			if name == "same-content" {
				lateHash = "tip"
			}
			raw := []gatecheck.Row{{"event": "review.late_finding", "file": "src/value.go", "finding": "N1", "severity": "nit", "content_hash": lateHash}}
			if name == "missing-late-hash" {
				delete(raw[0], "content_hash")
			}
			approval := gatecheck.Row{"event": "review.approved", "file": "src/value.go", "content_hash": "tip", "ticket": "approval-evidence"}
			if name != "no-rereview" {
				raw = append(raw, approval)
			}
			if name == "prior-approval" {
				raw[0], raw[1] = raw[1], raw[0]
			}
			if name == "later-denial" {
				raw = append(raw, gatecheck.Row{"event": "review.result", "file": "src/value.go", "content_hash": "tip", "approved": false, "open": []any{map[string]any{"id": "N2", "severity": "warning"}}})
			}
			rows := []gatecheck.Row{}
			for _, row := range raw {
				row["run"], row["block"] = "r1", "B1"
				signed, err := sign.SignRow(row, key)
				if err != nil {
					t.Fatal(err)
				}
				if name == "unsigned-approval" && row["event"] == "review.approved" {
					delete(signed, "mac")
				}
				rows = append(rows, signed)
			}
			result := gatecheck.Evaluate(gatecheck.Input{Run: "r1", Block: "B1", ProofFiles: []gatecheck.File{{File: "src/value.go", Hash: "tip"}}, Rows: rows, Key: key})
			late := false
			for _, blocker := range result.Blockers {
				if blocker.Code == "late_unruled" {
					late = true
				}
			}
			if result.Unknown || late != (name != "fixed-approved") {
				t.Fatalf("late ruling for %s: %+v", name, result)
			}
		})
	}
	// The real close accepts the fix commit plus its signed approval, without
	// needing a human ruling on the earlier content's late nit.
	f := newCloseReviewFixture(t, 1)
	old := f.parts[0].ContentHash
	b493Sign(t, f, ledger.Object{{Key: "event", Value: "review.late_finding"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "file0.txt"}, {Key: "finding", Value: "N1"}, {Key: "severity", Value: "nit"}, {Key: "content_hash", Value: old}})
	closeFixtureWrite(t, filepath.Join(f.top, "file0.txt"), []byte("fixed content\n"))
	b827Commit(t, f.top, "fix late finding")
	hash, err := gitx.ContentHash(f.top, "file0.txt")
	if err != nil {
		t.Fatal(err)
	}
	f.parts[0].ContentHash = hash
	b493Approve(t, f)
	code, out, errs, reason := b493Close(f)
	if code != 0 || reason != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("fixed reviewed content failed close: %d %s %s %v", code, out, errs, reason)
	}
}
