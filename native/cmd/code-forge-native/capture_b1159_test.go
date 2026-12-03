package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/memory"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1159CaptureScopesTriggerRun(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh gate", true: "terminal gate"}[terminal], func(t *testing.T) {
			f := newContextFixture(t, map[string]any{}, "version: 1\n")
			t.Setenv("CODE_FORGE_RUN_ID", "unrelated-shell-run")
			record, err := state.ReadRun(f.home, "r-ctx")
			if err != nil {
				t.Fatal(err)
			}
			record.Set("run_id", "r-other")
			if err := state.SaveRun(f.home, record); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.home, ".code-forge", "runs", "r-other.key"), []byte(strings.Repeat("b", 32)), 0600); err != nil {
				t.Fatal(err)
			}
			var trigger ledger.Object
			runs := []string{"r-other", "r-ctx"}
			if !terminal {
				runs = []string{"r-ctx", "r-other"} // Fresh A wins even after B appends.
			}
			for _, run := range runs {
				for _, event := range []string{"review.approved", "gate.red", "gate.done"} {
					row, err := state.WriteSigned(f.home, run, ledger.Object{{Key: "event", Value: event}, {Key: "block", Value: "B1"}, {Key: "file", Value: run + ".go"}, {Key: "content_hash", Value: "approved"}, {Key: "gate", Value: run}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: run}, {Key: "ok", Value: true}}}}})
					if err != nil {
						t.Fatal(err)
					}
					if run == "r-ctx" && event == "gate.red" {
						trigger = row
					}
				}
			}
			if terminal {
				trigger = nil
			}
			if err := ledgerCaptureReviewDrafts(f.workspace, filepath.Join(f.home, ".code-forge", "ledger"), "ctx", trigger); err != nil {
				t.Fatal(err)
			}
			drafts := b1141Drafts(t, f.workspace)
			if len(drafts) != 1 || drafts[0].Run != "r-ctx" {
				t.Fatalf("capture A replayed another run: %+v", drafts)
			}
			if _, err := os.Stat(filepath.Join(f.workspace, ".code-forge", "bench", "review", "drafts", "r-other")); !os.IsNotExist(err) {
				t.Fatalf("capture A touched B draft directory: %v", err)
			}
			report, err := memory.CaptureRunReport(f.workspace, f.home, "r-ctx", nil)
			if err != nil || report.Captured != 1 || len(report.Candidates) != 1 {
				t.Fatalf("A lesson counts include B: %+v %v", report, err)
			}
			lessons, err := memory.Open(f.workspace).Lessons()
			if err != nil || len(lessons) != 1 || lessons[0].Hits != 1 || !strings.Contains(lessons[0].Text, "r-ctx") {
				t.Fatalf("A lesson store: %+v %v", lessons, err)
			}
		})
	}
}

func TestB1159ScanScopesSelectedRun(t *testing.T) {
	home, repo, _ := b1141RevertedRepo(t)
	b1141Approval(t, home, "proj", "review.approved", "a.go", true)
	key := []byte(strings.Repeat("o", 32))
	if err := os.WriteFile(filepath.Join(home, ".code-forge", "runs", "other.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"review.approved", "gate.red"} {
		row, err := sign.SignRow(map[string]any{"event": event, "run": "other", "block": "B2", "file": "other.go", "content_hash": "other-approved", "gate": "test", "ts": "2026-11-07T00:00:00.000Z"}, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ledger.AppendRow(filepath.Join(home, ".code-forge", "ledger"), "proj", row, ledger.DefaultRotateAtBytes); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := ledgerCall(t, "outcome", "--scan-git", "--slug", "proj", "--cwd", repo)
	if code != 0 || errs != "" || out != "scanned git: 1 row(s) marked reverted\n" {
		t.Fatalf("scan: %d %s %s", code, out, errs)
	}
	drafts := b1141Drafts(t, repo)
	if len(drafts) != 1 || drafts[0].Run != "fixture" || drafts[0].Source != "outcome" {
		t.Fatalf("scan replayed historical B evidence: %+v", drafts)
	}
}
