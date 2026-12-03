package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1142ScanGitModernReviews(t *testing.T) {
	for _, tc := range []struct {
		name     string
		events   []string
		approved bool
		want     int
	}{
		{"result", []string{"review.result"}, true, 1},
		{"approval", []string{"review.approved"}, true, 1},
		{"both", []string{"review.result", "review.approved"}, true, 1},
		{"failed", []string{"review.result"}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, repo, commit := b1141RevertedRepo(t)
			key := []byte(strings.Repeat("k", 32))
			appendReview := func(event, block, ts string, approved bool) {
				t.Helper()
				row := map[string]any{"event": event, "run": "fixture", "block": block, "file": "a.go", "ts": ts, "content_hash": "approved-hash"}
				if event == "review.result" {
					row["approved"] = approved
					row["status"] = "reviewed"
				}
				signed, err := sign.SignRow(row, key)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ledger.AppendRow(filepath.Join(home, ".code-forge", "ledger"), "proj", signed, ledger.DefaultRotateAtBytes); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(home, ".code-forge", "runs")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "fixture.key"), key, 0600); err != nil {
				t.Fatal(err)
			}
			for _, event := range tc.events {
				appendReview(event, "B1", "2026-11-08T00:00:00.000Z", tc.approved)
			}
			// This later failed review must never replace the approved block attribution.
			appendReview("review.result", "B2", "2026-11-09T00:00:00.000Z", false)
			code, out, errText := ledgerCall(t, "outcome", "--scan-git", "--slug", "proj", "--cwd", repo)
			want := "scanned git: 0 row(s) marked reverted\n"
			if tc.want == 1 {
				want = "scanned git: 1 row(s) marked reverted\n"
			}
			if code != 0 || out != want || errText != "" {
				t.Fatalf("Go-era scan must record %d reverted miss(es): code=%d out=%q err=%s", tc.want, code, out, errText)
			}
			outcomes := []map[string]any{}
			for _, row := range ledgerLines(t, home, "proj") {
				if row["event"] == "outcome" {
					outcomes = append(outcomes, row)
				}
			}
			if len(outcomes) != tc.want {
				t.Fatalf("reverted outcomes = %+v, want %d", outcomes, tc.want)
			}
			if tc.want == 1 {
				row := outcomes[0]
				if row["outcome"] != "reverted" || row["outcome_source"] != "git" || row["file"] != "a.go" || row["block"] != "B1" || row["commit"] != commit {
					t.Fatalf("wrong Go review revert attribution: %+v", row)
				}
				code, out, errText = ledgerCall(t, "outcome", "--scan-git", "--slug", "proj", "--cwd", repo)
				if code != 0 || out != "scanned git: 0 row(s) marked reverted\n" || errText != "" {
					t.Fatalf("repeat scan must deduplicate modern reviews: %d %s %s", code, out, errText)
				}
			}
		})
	}
}
