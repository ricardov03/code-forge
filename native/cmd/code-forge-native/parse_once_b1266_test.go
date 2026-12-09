package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1266BigRecordWarning(t *testing.T) {
	home, ws := b452StatusFixture(t)
	for _, mb := range []int{7, 8, 9} {
		b452Record(t, home, "r-big", map[string]any{"run_id": "r-big", "workspace": ws, "project": "proj", "status": "active", "padding": strings.Repeat("x", mb*1024*1024-256)})
		var wantOut, wantErr string
		for _, mode := range []string{"0", "1"} {
			t.Setenv("CODE_FORGE_RECORD_CACHE", mode)
			code, out, errText := runCaptured(t, "status", "--run", "r-big")
			if code != 0 {
				t.Fatalf("status code=%d %s", code, errText)
			}
			if mb <= 8 && errText != "" {
				t.Fatalf("%d MB warned: %q", mb, errText)
			}
			if mb == 9 && (strings.Count(errText, "\n") != 1 || !strings.Contains(errText, "run r-big record is 9.0 MB") || !strings.Contains(errText, "run end --run r-big and start a new run")) {
				t.Fatalf("large record warning=%q", errText)
			}
			if mode == "0" {
				wantOut, wantErr = out, errText
			} else if out != wantOut || errText != wantErr {
				t.Fatalf("cache changed status output\non=%q %q\noff=%q %q", out, errText, wantOut, wantErr)
			}
		}
	}
}

func TestB1266StagedLedgerOnce(t *testing.T) {
	b1266StagedLedgerOnce(t, false)
}

func TestB1266SpeedCheckStagedLedger(t *testing.T) {
	if os.Getenv("CODE_FORGE_SPEED_CHECK") != "1" {
		t.Skip("staged-ledger timing requires a quiet machine; set CODE_FORGE_SPEED_CHECK=1")
	}
	b1266StagedLedgerOnce(t, true)
}

func b1266StagedLedgerOnce(t *testing.T, speed bool) {
	f := b1235Setup(t)
	t.Setenv("HOME", f.home)
	key := f.key(t, b1235Run)
	files := []string{}
	for i := 0; i < 200; i++ {
		file := fmt.Sprintf("src/b1266-%03d.txt", i)
		b460Write(t, filepath.Join(f.repo, file), "new content\n")
		files = append(files, file)
	}
	f.mustGit(t, f.repo, append([]string{"add", "--"}, files...)...)
	head := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	tree, err := stagedIndexTree(f.repo)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := stagedConfig(f.repo, head, tree)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := stagedCacheFields(f.repo, head, tree, cfg, cliParsed{})
	if err != nil {
		t.Fatal(err)
	}
	rules := stagedContextHash(f.repo, head, cfg)
	review.PrefetchTreeBlobs(f.repo, []string{tree, head}, files)
	rows := make([]map[string]any, 0, 20000)
	for i, file := range files {
		context := stagedProofContext(f.repo, head, file, rules, fields)
		for j := 0; j < 100; j++ {
			event := "review.approved"
			if i == 2 {
				event = "session"
			} // unproven
			row, e := sign.SignRow(map[string]any{"run": b1235Run, "event": event, "file": file, "content_hash": b1235Sha("new content\n"), "review_context": context, "n": j}, key)
			if e != nil {
				t.Fatal(e)
			}
			if i == 1 {
				row["n"] = "tampered"
			}
			rows = append(rows, row)
		}
	}
	b1266WriteProofLedger(t, f, rows)
	previous := stagedReadProofLedger
	reads := 0
	stagedReadProofLedger = func(dir, slug string) ([]ledger.Row, error) { reads++; return previous(dir, slug) }
	t.Cleanup(func() { stagedReadProofLedger = previous })
	start := time.Now()
	view := stagedLoadProofLedger(f.repo, cfg)
	if stagedSkipsOffWithLedger(f.repo, view) {
		t.Fatal("valid ledger disabled proof skips")
	}
	pending, skips, err := stagedProvenWithLedger(f.repo, head, tree, cfg, fields, files, view)
	wall := time.Since(start)
	t.Logf("files=200 rows=20000 indexed_wall=%s bound=%s", wall, b1266StagedLedgerWallBound)
	if err != nil || !reflect.DeepEqual(pending, files[1:3]) || len(skips) != 198 {
		t.Fatalf("mixed proof decisions pending=%v skips=%d err=%v", pending, len(skips), err)
	}
	if reads != 1 {
		t.Fatalf("proof ledger reads=%d want 1", reads)
	}
	// The wall bound is measured only by the opt-in speed check.
	if speed && wall > b1266StagedLedgerWallBound {
		t.Fatalf("200 files/20000 rows wall=%s exceeds %s bound", wall, b1266StagedLedgerWallBound)
	}
	// The old per-file scan is the outcome oracle and a measured baseline.
	oldStart := time.Now()
	oldSkips := []stagedProofSkip{}
	oldPending := []string{}
	for _, file := range files {
		context := stagedProofContext(f.repo, head, file, rules, fields)
		if p := stagedProofRow(rows, "rvb553", file, b1235Sha("new content\n"), context, func(string) []byte { return key }); p != nil {
			oldSkips = append(oldSkips, *p)
		} else {
			oldPending = append(oldPending, file)
		}
	}
	oldWall := time.Since(oldStart)
	if !reflect.DeepEqual(skips, oldSkips) || !reflect.DeepEqual(pending, oldPending) {
		t.Fatal("indexed proof decisions differ from old per-file scan")
	}
	// Exercise command wiring too, stopping at the all-proven fast path. The
	// mixed helper scenario above checks failures without starting a worker.
	for _, i := range []int{1, 2} {
		row, e := sign.SignRow(map[string]any{"run": b1235Run, "event": "review.approved", "file": files[i], "content_hash": b1235Sha("new content\n"), "review_context": stagedProofContext(f.repo, head, files[i], rules, fields)}, key)
		if e != nil {
			t.Fatal(e)
		}
		rows = append(rows, row)
	}
	b1266WriteProofLedger(t, f, rows)
	for _, env := range f.env {
		k, v, ok := strings.Cut(env, "=")
		if ok {
			t.Setenv(k, v)
		}
	}
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(f.repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
	reads = 0
	code, out, errText := runCaptured(t, "review", "--staged", "--json", "--max", "120")
	if code != 0 {
		t.Fatalf("review --staged code=%d out=%s stderr=%s", code, out, errText)
	}
	var result struct {
		OK    bool              `json:"ok"`
		Skips []stagedProofSkip `json:"proven_skipped"`
	}
	if err = json.Unmarshal([]byte(out), &result); err != nil || !result.OK || len(result.Skips) != 200 {
		t.Fatalf("all-proven command result=%s err=%v", out, err)
	}
	if reads != 1 {
		t.Fatalf("review --staged command read ledger %d times, want 1", reads)
	}
	t.Logf("files=200 rows=20000 ledger_reads=1 indexed_wall=%s bound=%s old_file_row_scan_wall=%s old_ledger_reads=2 old_row_visits=4000000 new_row_visits=20000", wall, b1266StagedLedgerWallBound, oldWall)
}

func b1266WriteProofLedger(t *testing.T, f b1235Fix, rows []map[string]any) {
	t.Helper()
	var b strings.Builder
	for _, row := range rows {
		data, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	path := f.ledgerPath("rvb553")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
}
