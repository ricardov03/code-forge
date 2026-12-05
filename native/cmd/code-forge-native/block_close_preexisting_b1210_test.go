package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// B1210: block close copies the block's signed review.pre_existing rows to
// the backlog (the run's found list and .code-forge/next-release.md), lists
// each one in the close summary, and shows a pre-existing CRITICAL loudly.
// They never block the close and need no waiver.

func b1210PreRow(finding, file, severity, claim string, start, end float64) ledger.Object {
	return ledger.Object{{Key: "event", Value: "review.pre_existing"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "file0.txt"},
		{Key: "round", Value: 1.0}, {Key: "finding", Value: finding}, {Key: "finding_file", Value: file},
		{Key: "line_start", Value: start}, {Key: "line_end", Value: end}, {Key: "severity", Value: severity},
		{Key: "category", Value: "correctness"}, {Key: "claim", Value: claim}, {Key: "evidence", Value: "seen at " + file},
		{Key: "fix", Value: "fix " + finding}, {Key: "pre_existing", Value: true}}
}

func TestB1210ClosePutsPreExistingFindingsInTheBacklog(t *testing.T) {
	f := newCloseReviewFixture(t, 1)
	for _, row := range []ledger.Object{
		b1210PreRow("F1", "old.go", "critical", "old.go drops the error", 3, 4),
		b1210PreRow("F2", "util.go", "warning", "util.go leaks a file handle", 10, 10),
		b1210PreRow("F1", "old.go", "critical", "old.go drops the error", 3, 4), // round 2 repeats it
	} {
		if _, err := state.WriteSigned(f.home, "r-close-fixture", row); err != nil {
			t.Fatal(err)
		}
	}
	// an unsigned row is not a pre-existing finding
	forged := b1210PreRow("F9", "x.go", "critical", "forged claim", 1, 1)
	forged.Set("run", "r-close-fixture")
	if _, err := ledger.AppendObject(filepath.Join(f.home, ".code-forge", "ledger"), "fixture", forged, ledger.DefaultRotateAtBytes); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.top, ".code-forge/queue"), 0700); err != nil {
		t.Fatal(err)
	}
	done := f.reviewer("approved")
	code, out, errs := f.close()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if code != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("pre-existing findings blocked the close: %d %s %s", code, out, errs)
	}
	if strings.Contains(out+errs, "forged claim") {
		t.Fatalf("an unsigned row reached the summary: %s %s", out, errs)
	}
	if !strings.Contains(errs, "PRE-EXISTING CRITICAL in block B1 at old.go:3-4 F1: old.go drops the error") || strings.Count(errs, "PRE-EXISTING CRITICAL") != 1 {
		t.Fatalf("the pre-existing critical is not loud (once) on stderr: %s", errs)
	}
	if !strings.Contains(out, "pre-existing old.go:3-4 F1 critical") || !strings.Contains(out, "pre-existing util.go:10 F2 warning") {
		t.Fatalf("the close summary does not list the pre-existing findings: %s", out)
	}
	found := b821Found(t, f.home, "r-close-fixture")
	if len(found) != 2 {
		t.Fatalf("want 2 backlog entries, got %v (stderr %s)", found, errs)
	}
	for _, e := range found {
		if e.Get("source") != "review" || e.Get("state") != "backlog" || e.Get("from_block") != "B1" || e.Get("block") != nil {
			t.Fatalf("not a backlog review finding: %v", e)
		}
	}
	if found[0].Get("title") != "old.go drops the error" || !strings.Contains(autopilotText(found[0].Get("evidence")), "old.go:3-4") {
		t.Fatalf("backlog entry lost the finding: %v", found[0])
	}
	plan, err := os.ReadFile(filepath.Join(f.top, ".code-forge", "next-release.md"))
	if err != nil || !strings.Contains(string(plan), "old.go drops the error") || !strings.Contains(string(plan), "util.go leaks a file handle") {
		t.Fatalf("next-release plan: %v\n%s", err, plan)
	}
	if !strings.Contains(out, "backlog F1") {
		t.Fatalf("the summary does not name the backlog entry: %s", out)
	}
}
