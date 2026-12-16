package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1370CloseAcceptsGreenCIForTip(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, name := range []string{"green", "wrong-sha", "failed", "cancelled", "skipped", "running", "job-running", "missing-jobs", "missing-macos", "no-steps", "local-proof", "wrong-proof", "green-setup-only", "green-no-steps", "red-real-failure-with-proof", "red-fallout-with-proof", "red-fallout-without-proof", "red-test-times-failure-with-proof", "macos-substring", "off", "gh-fails", "bad-json", "dirty", "stale-ci-row", "rebased-ci-row", "dry-run"} {
		t.Run(name, func(t *testing.T) {
			f := newCloseReviewFixture(t, 1)
			closeFixtureWrite(t, filepath.Join(f.top, ".git", "info", "exclude"), []byte(".code-forge/\n"))
			b493Approve(t, f)
			b1345Git(t, f.top, "add", "file0.txt")
			b1345Git(t, f.top, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "owned change")
			sha := b1345Git(t, f.top, "rev-parse", "HEAD")
			cfg := ledger.Object{{Key: "gates", Value: ledger.Object{{Key: "test", Value: []any{"fixture-test"}}}}, {Key: "land", Value: ledger.Object{{Key: "require_ci", Value: "github"}, {Key: "ci_red_list", Value: "known-red.txt"}}}}
			if name == "off" {
				cfg.Set("land", ledger.Object{})
			}
			b493SetConfig(t, f, cfg)
			t.Setenv(landCIRedBlocksEnv, "B9999")
			jobs := []any{
				map[string]any{"name": "linux", "status": "completed", "conclusion": "success", "steps": []any{map[string]any{"name": "test", "status": "completed", "conclusion": "success"}}},
				map[string]any{"name": "macOS shard 1", "status": "completed", "conclusion": "success", "steps": []any{map[string]any{"name": "test", "status": "completed", "conclusion": "success"}}},
			}
			mac := jobs[1].(map[string]any)
			status, conclusion, head := "completed", "success", sha
			switch name {
			case "wrong-sha":
				head = strings.Repeat("a", 40)
			case "failed", "cancelled", "skipped":
				jobs[0].(map[string]any)["conclusion"] = map[string]string{"failed": "failure", "cancelled": "cancelled", "skipped": "skipped"}[name]
			case "running":
				status, conclusion = "in_progress", ""
			case "job-running":
				mac["status"] = "in_progress"
			case "missing-jobs":
				jobs = nil
			case "missing-macos":
				jobs = jobs[:1]
			case "macos-substring":
				mac["name"] = "not a macos shard"
			case "green-setup-only":
				mac["steps"] = []any{
					map[string]any{"name": "Set up job", "status": "completed", "conclusion": "success"},
					map[string]any{"name": "actions/checkout", "status": "completed", "conclusion": "success"},
					map[string]any{"name": "test", "status": "completed", "conclusion": "skipped"},
					map[string]any{"name": "Post actions/checkout", "status": "completed", "conclusion": "success"},
					map[string]any{"name": "Complete job", "status": "completed", "conclusion": "success"},
				}
			case "green-no-steps":
				mac["steps"] = []any{}
			case "red-real-failure-with-proof":
				conclusion, mac["conclusion"] = "failure", "failure"
				b1345Proof(t, f.top, sha)
			case "no-steps", "local-proof", "wrong-proof", "red-fallout-with-proof", "red-fallout-without-proof", "red-test-times-failure-with-proof":
				conclusion, mac["conclusion"] = "failure", "cancelled"
				mac["databaseId"] = 13701
				mac["completedAt"] = "2026-12-16T01:00:00Z"
				mac["steps"] = []any{}
				if name == "red-fallout-with-proof" || name == "red-fallout-without-proof" || name == "red-test-times-failure-with-proof" {
					jobs[0].(map[string]any)["name"] = "test-times"
					jobs[0].(map[string]any)["databaseId"] = 13702
					jobs[0].(map[string]any)["conclusion"] = "failure"
					if name != "red-fallout-without-proof" {
						b1345Proof(t, f.top, sha)
					}
				}
				if name == "local-proof" {
					b1345Proof(t, f.top, sha)
				} else if name == "wrong-proof" {
					b1345Proof(t, f.top, strings.Repeat("b", 40))
				}
			case "dirty":
				closeFixtureWrite(t, filepath.Join(f.top, "file0.txt"), []byte("unproved edit\n"))
			case "stale-ci-row", "rebased-ci-row":
				b493Sign(t, f, ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "block", Value: "B1"}, {Key: "source", Value: "ci"}, {Key: "sha", Value: strings.Repeat("b", 40)}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}}}}})
				if name == "rebased-ci-row" {
					b493Sign(t, f, ledger.Object{{Key: "event", Value: "block.rebase"}, {Key: "block", Value: "B1"}})
				}
			}
			runs, _ := json.Marshal([]any{map[string]any{"databaseId": 1370, "name": "CI", "event": "push", "status": status, "conclusion": conclusion}})
			view, _ := json.Marshal(map[string]any{"headSha": head, "status": status, "conclusion": conclusion, "attempt": 1, "jobs": jobs})
			if name == "stale-ci-row" || name == "rebased-ci-row" {
				runs = []byte("[]")
			}
			if name == "bad-json" {
				view = []byte("{")
			}
			gh := landCIFakeGh(t, string(runs), map[string]string{"1370": string(view)})
			if name == "gh-fails" {
				closeFixtureWrite(t, filepath.Join(gh, "gh"), []byte("#!/bin/sh\nexit 9\n"))
			}
			if conclusion == "failure" {
				// Extend land's fake with read-only annotations and fallout logs.
				data, err := os.ReadFile(filepath.Join(gh, "gh"))
				if err != nil {
					t.Fatal(err)
				}
				script := strings.Replace(string(data), "case \"$1 $2\" in\n", "case \"$1 $2\" in\n  'api repos/{owner}/{repo}/check-runs/13701/annotations') printf '%s\\n' '"+b1336Annotation+"' ;;\n", 1)
				if name == "red-fallout-with-proof" || name == "red-fallout-without-proof" || name == "red-test-times-failure-with-proof" {
					script = strings.Replace(script, "case \"$1 $2\" in\n", "if [ \"${6:-}\" = --log-failed ]; then echo 'macos: missing shard 1 in test-time-records'; exit; fi\ncase \"$1 $2\" in\n", 1)
				}
				if name == "red-test-times-failure-with-proof" {
					script = strings.Replace(script, "macos: missing shard 1 in test-time-records", "macos: lost test TestReal across shards", 1)
				}
				closeFixtureWrite(t, filepath.Join(gh, "gh"), []byte(script))
				read := func(args ...string) (string, error) { return landCIGh(f.top, args...) }
				r := ciRun{DatabaseID: 1370, Name: "CI", Status: status, Conclusion: conclusion}
				check, err := ciNoRunnerInspect(read, r)
				if err != nil {
					t.Fatal(err)
				}
				eligible, covered, approved := ciMacProofCoverage(f.top, sha, check, read, r)
				wantEligible := name != "red-real-failure-with-proof" && name != "red-test-times-failure-with-proof"
				wantCovered := 0
				if name == "local-proof" || name == "red-fallout-with-proof" {
					wantCovered = 1
				}
				if eligible != wantEligible || covered != wantCovered {
					t.Fatalf("land shared proof verdict eligible=%t jobs=%d, want eligible=%t jobs=%d", eligible, covered, wantEligible, wantCovered)
				}
				wantIDs := []int64{}
				if wantCovered > 0 {
					wantIDs = append(wantIDs, 13701)
					if name == "red-fallout-with-proof" {
						wantIDs = append(wantIDs, 13702)
					}
				}
				if len(approved) != len(wantIDs) {
					t.Fatalf("shared proof approved %d job IDs %v, want exactly %v", len(approved), approved, wantIDs)
				}
				for _, id := range wantIDs {
					if !approved[id] {
						t.Errorf("shared proof did not approve job ID %d: %v", id, approved)
					}
				}
			}
			if name == "green-setup-only" || name == "green-no-steps" || name == "local-proof" || name == "red-fallout-with-proof" {
				var output bytes.Buffer
				_, refusal, _ := landCIGate(map[string]any{"land": map[string]any{"require_ci": "github", "ci_wait": "off"}}, f.top, "B1", sha, "main", "resume", &output)
				if refusal != "" {
					t.Fatalf("land must accept the same close fixture: %s", refusal)
				}
			}
			before := b493LedgerLines(t, f)
			var code int
			var out, errs string
			if name == "dry-run" {
				var stdout, stderr bytes.Buffer
				dry := &closeDry{}
				var reason handoverReason
				code = blockCloseStepWithReason([]string{"B1", "--run", "r-close-fixture", "--report", f.report, "--transcript", f.transcript}, &landStep{stdout: &stdout, stderr: &stderr, preflight: true, dry: dry}, &reason)
				out, errs = stdout.String(), stderr.String()
				if len(dry.blockers) != 0 {
					t.Errorf("green CI preview blockers=%+v", dry.blockers)
				}
			} else {
				var reason handoverReason
				code, out, errs, reason = b493Close(f)
				if reason != 0 {
					t.Fatalf("close handed over: %v", reason)
				}
			}
			pass := name == "green" || name == "red-fallout-with-proof" || name == "local-proof" || name == "green-setup-only" || name == "green-no-steps" || name == "dry-run"
			if pass && (code != 0 || strings.Contains(out, "no_green_gates")) {
				t.Fatalf("exact-tip CI accepted by land must pass close: exit=%d out=%s err=%s", code, out, errs)
			}
			if !pass && (code != 1 || !strings.Contains(out, "no_green_gates")) {
				t.Fatalf("unsafe CI must refuse close with no_green_gates: exit=%d out=%s err=%s", code, out, errs)
			}
			after := b493LedgerLines(t, f)
			count := 0
			for _, line := range strings.Split(strings.TrimPrefix(after, before), "\n") {
				var row gatecheck.Row
				if json.Unmarshal([]byte(line), &row) == nil && row["event"] == "gate.done" && row["source"] == "ci" {
					count++
					if row["sha"] != sha || row["ci_run_id"] != float64(1370) || row["block"] != "B1" || row["run"] != "r-close-fixture" || row["all_ok"] != true || !closeRanTestGate(row) || !gatecheck.Verified(row, bytes.Repeat([]byte{7}, 32)) {
						t.Errorf("CI gate row must bind tip, run, block, passing test and signature: %+v", row)
					}
				}
			}
			wantRows := 0
			if pass && name != "dry-run" {
				wantRows = 1
			}
			if count != wantRows {
				t.Errorf("signed CI gate rows=%d, want %d", count, wantRows)
			}
			if name == "dry-run" && before != after {
				t.Error("preview wrote ledger rows")
			}
			calls, _ := os.ReadFile(filepath.Join(gh, "calls"))
			for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
				if call != "" && !strings.HasPrefix(call, "run list ") && !strings.HasPrefix(call, "run view ") && call != "api repos/{owner}/{repo}/check-runs/13701/annotations" {
					t.Errorf("close changed GitHub: %s", call)
				}
			}
			if name == "off" && len(calls) != 0 {
				t.Errorf("require_ci off called gh: %s", calls)
			}
			if pass && !strings.Contains(string(calls), fmt.Sprintf("--commit %s", sha)) {
				t.Errorf("CI lookup did not request exact HEAD %s: %s", sha, calls)
			}
		})
	}
}
