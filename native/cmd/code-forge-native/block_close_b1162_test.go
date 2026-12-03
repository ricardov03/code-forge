package main

import (
	"strings"
	"testing"
)

// B1162: keep the recorded Node reports, extending only the expected close
// ledger row with the Go provenance contract. The complete report is still
// compared byte-for-byte; missing, different or extra fields fail comparison.
func b1162CloseGolden(recorded string) string {
	prefix, rows, ok := strings.Cut(recorded, "--- new rows\n")
	if !ok {
		return recorded
	}
	rows, suffix, ok := strings.Cut(rows, "--- status ")
	// Provenance is emitted by worktree close; the shared-workspace path
	// retains its original row and must continue matching it exactly.
	if !ok || !strings.Contains(suffix, `"worktree": {`) {
		return recorded
	}
	const closePrefix = `{"run":"r-b684","event":"block.close","block":"B1","status":"complete",`
	const provenance = `"commit":"<SHA>","base_sha":"<SHA>","owned_files":["sample.mjs"],"owned_kinds":null,`
	lines := strings.Split(rows, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, closePrefix) {
			lines[i] = closePrefix + provenance + strings.TrimPrefix(line, closePrefix)
		}
	}
	return prefix + "--- new rows\n" + strings.Join(lines, "\n") + "--- status " + suffix
}

func TestB1162CloseGoldenAdditions(t *testing.T) {
	const row = `{"run":"r-b684","event":"block.close","block":"B1","status":"complete","tokens_source":null,"cost_source":null}`
	const extended = `{"run":"r-b684","event":"block.close","block":"B1","status":"complete","commit":"<SHA>","base_sha":"<SHA>","owned_files":["sample.mjs"],"owned_kinds":null,"tokens_source":null,"cost_source":null}`
	wrap := func(r string) string {
		return "--- stdout\n" + row + "\n--- new rows\n" + r + "\n--- status closed\n" + row + "\n" + `"worktree": {}` + "\n"
	}
	if got, want := b1162CloseGolden(wrap(row)), wrap(extended); got != want {
		t.Fatalf("adapted report:\n%s\nwant:\n%s", got, want)
	}
	shared := strings.ReplaceAll(wrap(row), `"worktree": {}`, "")
	if got := b1162CloseGolden(shared); got != shared {
		t.Fatalf("shared-workspace report changed: %s", got)
	}
	for _, r := range []string{
		strings.Replace(row, "block.close", "block.open", 1),
		strings.Replace(row, "complete", "stopped", 1),
		strings.Replace(row, "r-b684", "another-run", 1),
	} {
		if got := b1162CloseGolden(wrap(r)); got != wrap(r) {
			t.Fatalf("unrelated row changed: %s", got)
		}
	}
}
