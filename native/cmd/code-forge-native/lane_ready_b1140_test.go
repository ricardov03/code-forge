package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1140CloseAndReadyAgreeOnRepairedLateFinding(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newCloseReviewFixture(t, 2)
	closeFixtureWrite(t, filepath.Join(f.top, ".git/info/exclude"), []byte(".code-forge/\n"))
	b1010Git(t, f.top, "branch", "-m", "lane-test")
	b827Commit(t, f.top, "B1: initial work")
	b493Sign(t, f, ledger.Object{{Key: "event", Value: "review.late_finding"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "file1.txt"}, {Key: "content_hash", Value: f.parts[1].ContentHash}, {Key: "finding", Value: "N1"}, {Key: "severity", Value: "nit"}})
	closeFixtureWrite(t, filepath.Join(f.top, "file1.txt"), []byte("repaired\n"))
	b827Commit(t, f.top, "B1: repair late finding")
	hash, err := gitx.ContentHash(f.top, "file1.txt")
	if err != nil {
		t.Fatal(err)
	}
	f.parts[1].ContentHash = hash
	b493Approve(t, f)
	if err := f.result(f.parts[1], "approved"); err != nil {
		t.Fatal(err)
	}
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	blocks := blockObject(record.Get("blocks"))
	entry := blockObject(blocks.Get("B1"))
	entry.Set("opened_at", "2000-01-01T00:00:00Z")
	blocks.Set("B1", entry)
	record.Set("blocks", blocks)
	record.Set("lane", ledger.Object{{Key: "base", Value: entry.Get("base_sha")}, {Key: "branch", Value: "lane-test"}})
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	code, out, errs, reason := b493Close(f)
	if code != 0 || reason != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("repaired late finding refused at close: %d %s %s %v", code, out, errs, reason)
	}
	b1010bChdir(t, f.top)
	code, out, errs = runCaptured(t, "lane", "ready", "--run", "r-close-fixture", "--json")
	if code != 0 || !strings.Contains(out, `"ready":true`) {
		t.Fatalf("close passed but ready refused: %d %s %s", code, out, errs)
	}
}

func TestB1140LedgerDirectoryAndGlobOwnership(t *testing.T) {
	script := filepath.Join(b458Repo(t), "plans/tools/forge/p4/lane-ledger-check.py")
	for _, owned := range []string{"corpus", "corpus/**", "corpus/{a,b}.txt", "corpus/?.txt"} {
		t.Run(owned, func(t *testing.T) {
			f, base, _ := b1010bLane(t)
			if err := os.MkdirAll(filepath.Join(f.repo, "corpus"), 0700); err != nil {
				t.Fatal(err)
			}
			file := "corpus/a.txt"
			b1010bWrite(t, filepath.Join(f.repo, file), []byte("corpus\n"))
			b1010Git(t, f.repo, "add", ".")
			b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: corpus")
			b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) {
				r["blocks"].(map[string]any)["B1"].(map[string]any)["owned_files"] = []string{"feature_test.go", owned}
			})
			b1010bApprove(t, f, file, "corpus\n", true)
			fake := filepath.Join(t.TempDir(), "code-forge")
			b462Write(t, fake, []byte("#!/bin/sh\nexec cat \"$C33_RUN_RECORD\"\n"), 0755)
			cmd := testexec.Command(t, "python3", "-I", script, f.repo, base, "--run", "r-lane", "--json")
			cmd.Env = append(os.Environ(), "CODE_FORGE="+fake, "CODE_FORGE_RUN_ID=", "C33_RUN_RECORD="+filepath.Join(f.home, ".code-forge/runs/r-lane.json"))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ledger disagrees with close directory/glob ownership: %v %s", err, out)
			}
		})
	}
}

func TestB1140ReadyUsesWholeCommittedBlock(t *testing.T) {
	for _, scenario := range []string{"resolved", "unresolved", "same-content", "missing-proof"} {
		t.Run(scenario, func(t *testing.T) {
			f, _, _ := b1010bLane(t)
			// Two directory-owned corpus files exercise the same scope as close.
			files := []string{"corpus/a.txt", "corpus/b.txt"}
			if err := os.MkdirAll(filepath.Join(f.repo, "corpus"), 0700); err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				b1010bWrite(t, filepath.Join(f.repo, file), []byte("repaired\n"))
			}
			b1010Git(t, f.repo, "add", ".")
			b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: repair corpus")
			b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) {
				b := r["blocks"].(map[string]any)["B1"].(map[string]any)
				b["owned_files"] = []string{"feature_test.go", "corpus"}
			})
			old := "earlier-content"
			if scenario == "same-content" {
				old = fmt.Sprintf("%x", sha256.Sum256([]byte("repaired\n")))
			}
			if _, err := state.WriteSigned(f.home, "r-lane", ledger.Object{{Key: "event", Value: "review.late_finding"}, {Key: "block", Value: "B1"}, {Key: "file", Value: files[1]}, {Key: "content_hash", Value: old}, {Key: "finding", Value: "N1"}, {Key: "severity", Value: "nit"}}); err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				if scenario != "unresolved" || file != files[1] {
					b1010bApprove(t, f, file, "repaired\n", true)
				}
			}
			if scenario == "missing-proof" {
				// Keep signatures valid while omitting proof, as a real missing row.
				path := filepath.Join(f.home, ".code-forge/ledger/unit.jsonl")
				var kept []string
				for _, line := range strings.Split(string(b1010bRead(t, path)), "\n") {
					if !strings.Contains(line, `"event":"proof"`) && line != "" {
						kept = append(kept, line)
					}
				}
				b1010bWrite(t, path, []byte(strings.Join(kept, "\n")+"\n"))
			}
			code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-lane", "--json")
			switch scenario {
			case "resolved":
				if code != 0 || !strings.Contains(out, `"ready":true`) {
					t.Fatalf("resolved close evidence refused: %d %s %s", code, out, errs)
				}
			case "missing-proof":
				if code != 1 || !strings.Contains(errs, "unproven feature_test.go") {
					t.Fatalf("missing actual proof blocker: %d %s %s", code, out, errs)
				}
			default:
				if code != 1 || !strings.Contains(errs, "late_unruled corpus/b.txt N1") {
					t.Fatalf("missing actual late blocker: %d %s %s", code, out, errs)
				}
			}
		})
	}
}
