package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	reviewbench "github.com/ricardov03/code-forge/native/bench/review"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1076RawSpawnAnswerFeedsRecall(t *testing.T) {
	prompt := filepath.Join(t.TempDir(), "packet.md")
	if err := os.WriteFile(prompt, []byte("@@ -1 +1 @@\n-old\n+new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bug := ledger.Object{{Key: "id", Value: "F1"}, {Key: "file", Value: "a.go"}, {Key: "line_start", Value: 1.0}, {Key: "line_end", Value: 1.0}, {Key: "severity", Value: "warning"}, {Key: "category", Value: "logic"}, {Key: "claim", Value: "missed bug"}, {Key: "evidence", Value: "a.go:1"}, {Key: "fix", Value: "fix it"}}
	watch := newRouteWatch()
	for _, role := range []string{"reviewer", "judge"} {
		findings := []any{}
		if role == "judge" {
			findings = append(findings, bug)
		}
		answer := ledger.Object{{Key: "passed", Value: role == "reviewer"}, {Key: "summary", Value: "review complete"}, {Key: "reviewed_hunks", Value: []any{"@@ -1 +1 @@"}}, {Key: "findings", Value: findings}}
		spawn := watch.spawn(nil, func(review.SpawnOpts) (ledger.Object, error) {
			return ledger.Object{{Key: "status", Value: "ok"}, {Key: "model", Value: role}, {Key: "provider", Value: "anthropic"}, {Key: "exit_code", Value: 0.0}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: 300.0}}}}, nil
		})
		if _, err := spawn(review.SpawnOpts{Role: role, Level: "L2", PromptPath: prompt, RowExtra: ledger.Object{{Key: "file", Value: "a.go"}}}); err != nil {
			t.Fatal(err)
		}
	}
	rows := watch.recallRows("ticket")
	if len(rows) != 1 || rows[0].Get("missed") != 1.0 {
		t.Fatalf("raw answer not observed: %v", rows)
	}
	// Invalid raw output must never become confirmed recall evidence.
	invalid := newRouteWatch()
	invalid.observeRecall(review.SpawnOpts{Role: "judge", PromptPath: prompt}, ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: ledger.Object{{Key: "findings", Value: []any{bug}}}}})
	if len(invalid.recall) != 0 {
		t.Fatal("schema-invalid answer observed")
	}
}
func TestB1076LegacyRevertUsesCommitTime(t *testing.T) {
	rows := []any{
		map[string]any{"event": "session", "role": "reviewer", "model": "before", "file": "a.go", "block": "B1", "run": "r", "status": "ok", "content_hash": "old", "ts": "2026-11-11T09:00:00.000Z"},
		map[string]any{"event": "session", "role": "reviewer", "model": "after", "file": "a.go", "block": "B1", "run": "r", "status": "ok", "content_hash": "new", "ts": "2026-11-11T11:00:00.000Z"},
		map[string]any{"event": "outcome", "outcome": "reverted", "outcome_source": "git", "file": "a.go", "block": "B1", "commit": "sha", "committed_at": "2026-11-11T10:00:00.000Z", "ts": "2026-11-11T12:00:00.000Z"},
	}
	stats, err := modelStats(rows, 14, fixedNow.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if recallMetrics(stats["before"])["reverted"] != 1 || recallMetrics(stats["after"])["reverted"] != 0 {
		t.Fatalf("wrong revert attribution: before=%v after=%v", recallMetrics(stats["before"]), recallMetrics(stats["after"]))
	}
}
func TestB1076WorkerRefreshCapturesAuthenticatedDrafts(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	root := t.TempDir()
	var rows []any
	for _, r := range []map[string]any{
		{"event": "review.approved", "run": "r", "block": "B1", "file": "a.go", "content_hash": "hash", "ts": "2026-11-11T09:00:00Z"},
		{"event": "gate.red", "run": "r", "block": "B1", "gate": "test", "ts": "2026-11-11T10:00:00Z"},
	} {
		signed, err := sign.SignRow(r, key)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, signed)
	}
	forged := map[string]any{"event": "review.approved", "run": "r", "block": "B1", "file": "forged.go", "content_hash": "bad", "ts": "2026-11-11T09:00:00Z"}
	rows = append(rows, forged)
	w := &TicketRunner{RepoRoot: root, RunID: "r", Key: key, ReadRows: func() ([]any, error) { return rows, nil }}
	cfg := map[string]any{}
	w.routeBenched(cfg)
	entries, err := os.ReadDir(filepath.Join(root, ".code-forge", "bench", "review", "drafts", "r"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("worker draft capture: files=%d err=%v", len(entries), err)
	}
	raw, err := os.ReadFile(filepath.Join(root, ".code-forge", "bench", "review", "drafts", "r", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	var draft reviewbench.Draft
	if err = json.Unmarshal(raw, &draft); err != nil {
		t.Fatal(err)
	}
	if draft.File != "a.go" || draft.ContentHash != "hash" || draft.Source != "gate.red" || draft.Evidence["gate"] != "test" {
		t.Fatalf("wrong authenticated draft: %+v", draft)
	}
	w.routeBenched(cfg)
	again, err := os.ReadDir(filepath.Join(root, ".code-forge", "bench", "review", "drafts", "r"))
	if err != nil || len(again) != 1 || again[0].Name() != entries[0].Name() {
		t.Fatalf("duplicate refresh: %v %v", again, err)
	}
}
