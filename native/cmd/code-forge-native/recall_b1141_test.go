package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	reviewbench "github.com/ricardov03/code-forge/native/bench/review"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
)

func b1141Approval(t *testing.T, home, slug, event, file string, signed bool) {
	t.Helper()
	key := []byte(strings.Repeat("k", 32))
	dir := filepath.Join(home, ".code-forge", "runs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	row := map[string]any{"event": event, "run": "fixture", "block": "B1", "file": file, "content_hash": "approved-hash", "ts": "2026-11-08T00:00:00.000Z"}
	if signed {
		var err error
		row, err = sign.SignRow(row, key)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ledger.AppendRow(filepath.Join(home, ".code-forge", "ledger"), slug, row, ledger.DefaultRotateAtBytes); err != nil {
		t.Fatal(err)
	}
}

func b1141Drafts(t *testing.T, root string) []reviewbench.Draft {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, ".code-forge", "bench", "review", "drafts", "*", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var drafts []reviewbench.Draft
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var draft reviewbench.Draft
		if err := json.Unmarshal(data, &draft); err != nil {
			t.Fatal(err)
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

func TestB1141GateRedCapturesDraft(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	cfg := b450Green()
	cfg["gates"].(map[string]any)["test"] = []string{"/bin/sh", "-c", "exit 1"}
	f := b450Setup(t, cfg, nil)
	b1141Approval(t, f.home, "fixture", "review.approved", "a.go", true)
	b1141Approval(t, f.home, "fixture", "review.approved", "forged.go", false)
	code, out, errText := f.call(nil, "gates", "run", "--run", "fixture", "--block", "B1", "--no-preflight")
	if code != 1 || f.result(out).AllOK {
		t.Fatalf("gate must fail: %d %s %s", code, out, errText)
	}
	drafts := b1141Drafts(t, f.repo)
	if len(drafts) != 1 || drafts[0].Source != "gate.red" || drafts[0].File != "a.go" || drafts[0].ContentHash != "approved-hash" {
		t.Fatalf("failed gate must capture only authenticated approval without another review: %+v; stderr=%s", drafts, errText)
	}
}

func b1141RevertedRepo(t *testing.T) (string, string, string) {
	t.Helper()
	home := ledgerHome(t)
	t.Setenv("CODE_FORGE_RUN_ID", "")
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(date string, args ...string) string {
		t.Helper()
		cmd := testexec.Command(t, "git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("2026-11-01T00:00:00Z", "init", "-q", "-b", "fixture")
	write("package a\n")
	git("2026-11-01T00:00:00Z", "add", "a.go")
	git("2026-11-01T00:00:00Z", "commit", "-qm", "base")
	write("package a\nvar Bug = true\n")
	git("2026-11-09T00:00:00Z", "commit", "-qam", "bug")
	git("2026-11-10T00:00:00Z", "revert", "--no-edit", "HEAD")
	commit := git("2026-11-10T00:00:00Z", "rev-parse", "HEAD")
	before := ledgerNow
	ledgerNow = func() time.Time { return time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { ledgerNow = before })
	return home, repo, commit
}

func TestB1141ScanGitCapturesDraft(t *testing.T) {
	home, repo, commit := b1141RevertedRepo(t)
	// Node-era row selects the revert until B1142 adds modern-row selection.
	b1141Approval(t, home, "proj", "review.done", "a.go", false)
	b1141Approval(t, home, "proj", "review.approved", "a.go", true)
	for i, want := range []string{"scanned git: 1 row(s) marked reverted\n", "scanned git: 0 row(s) marked reverted\n"} {
		code, out, errText := ledgerCall(t, "outcome", "--scan-git", "--slug", "proj", "--cwd", repo)
		if code != 0 || out != want || errText != "" {
			t.Fatalf("scan %d: %d %s %s", i, code, out, errText)
		}
		drafts := b1141Drafts(t, repo)
		if len(drafts) != 1 || drafts[0].Source != "outcome" || drafts[0].Evidence["commit"] != commit || drafts[0].ContentHash != "approved-hash" {
			t.Fatalf("revert must capture one draft without another review: %+v", drafts)
		}
	}
}

func TestB1141TerminalGateRedCapturesDraft(t *testing.T) {
	home := ledgerHome(t)
	root := t.TempDir()
	b1141Approval(t, home, "proj", "review.approved", "a.go", true)
	row, err := sign.SignRow(map[string]any{"event": "gate.red", "run": "fixture", "block": "B1", "gate": "test", "ts": "2026-11-10T00:00:00.000Z"}, []byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".code-forge", "ledger")
	if _, err := ledger.AppendRow(dir, "proj", row, ledger.DefaultRotateAtBytes); err != nil {
		t.Fatal(err)
	}
	if err := ledgerCaptureReviewDrafts(root, dir, "proj", nil); err != nil {
		t.Fatal(err)
	}
	drafts := b1141Drafts(t, root)
	if len(drafts) != 1 || drafts[0].Source != "gate.red" || drafts[0].Block != "B1" {
		t.Fatalf("terminal gate.red must capture draft: %+v", drafts)
	}
	rows := ledgerLines(t, home, "proj")
	if rows[len(rows)-1]["event"] != "gate.red" {
		t.Fatalf("capture required later ledger activity: %+v", rows)
	}
}
