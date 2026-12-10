package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func b1289ClosedRestoredLane(t *testing.T) *closeReviewFixture {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newCloseReviewFixture(t, 2)
	closeFixtureWrite(t, filepath.Join(f.top, ".git/info/exclude"), []byte(".code-forge/\n"))
	b1010Git(t, f.top, "branch", "-m", "lane-test")
	const restoredTest = "restored_test.go"
	closeFixtureWrite(t, filepath.Join(f.top, restoredTest), []byte("package fixture\n"))
	b1125Commit(t, f.top, restoredTest, "fixture test base")
	base := b1010Git(t, f.top, "rev-parse", "HEAD")
	closeFixtureWrite(t, filepath.Join(f.top, restoredTest), []byte("package fixture\n// temporary change\n"))
	b827Commit(t, f.top, "B1: change owned files")
	for _, file := range []string{"file1.txt", restoredTest} {
		body := b1010Git(t, f.top, "show", base+":"+file)
		closeFixtureWrite(t, filepath.Join(f.top, file), []byte(body+"\n"))
	}
	b827Commit(t, f.top, "B1: restore files to base")
	if delta := b1010Git(t, f.top, "diff", "--name-only", base, "HEAD"); delta != "file0.txt" {
		t.Fatalf("net diff = %q, want only file0.txt", delta)
	}
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	blocks := blockObject(record.Get("blocks"))
	entry := blockObject(blocks.Get("B1"))
	entry.Set("base_sha", base)
	entry.Set("opened_at", "2000-01-01T00:00:00Z")
	entry.Set("owned_files", []any{"file0.txt", "file1.txt", restoredTest})
	blocks.Set("B1", entry)
	record.Set("blocks", blocks)
	record.Set("lane", ledger.Object{{Key: "base", Value: base}, {Key: "branch", Value: "lane-test"}})
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	// Only the real net change is reviewed; restored files have no review or proof.
	b493Approve(t, f)
	b493Sign(t, f, ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "block", Value: "B1"}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}}}}})
	code, out, errs, reason := b493Close(f)
	if code != 0 || reason != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("net-diff close refused: %d %s %s %v", code, out, errs, reason)
	}
	b1010bChdir(t, f.top)
	return f
}

func TestB1289LaneReadyNetDiffRestoredFile(t *testing.T) {
	f := b1289ClosedRestoredLane(t)
	head := b1010Git(t, f.top, "rev-parse", "HEAD")
	code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-close-fixture", "--json")
	if code != 0 || !strings.Contains(out, `"ready":true`) || !strings.Contains(out, head) {
		t.Fatalf("close passed but ready refused restored files: %d %s %s", code, out, errs)
	}
}

func TestB1289LaneReadyRefusesUnreviewedNetChange(t *testing.T) {
	f := b1289ClosedRestoredLane(t)
	closeFixtureWrite(t, filepath.Join(f.top, "file1.txt"), []byte("real unreviewed change\n"))
	b827Commit(t, f.top, "B1: unreviewed net change")
	code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-close-fixture", "--json")
	if code != 1 || !strings.Contains(out, `"ready":false`) || !strings.Contains(errs, "unreviewed file1.txt") {
		t.Fatalf("real unreviewed net change must block readiness: %d %s %s", code, out, errs)
	}
}
