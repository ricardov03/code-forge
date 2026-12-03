package main

import (
	"bytes"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestB841LandWaitsForFeature(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newRunFixture(t)
	f.record(t, "feature-land", "active", `,"blocks":{"P1":{"status":"closed","part_of":"F1"},"P2":{"status":"open","part_of":"F1"}},"mvp_features":{"F1":{"parts":["P1","P2"]}}`)
	if err := os.MkdirAll(filepath.Join(f.home, ".code-forge", "ledger"), 0700); err != nil {
		t.Fatal(err)
	}
	old := safeStderr
	output := new(bytes.Buffer)
	safeStderr = output
	defer func() { safeStderr = old }()
	code := runBlockLand([]string{"P1", "P2", "--run", "feature-land"})
	if code != 1 || !strings.Contains(output.String(), "feature F1 waits for all declared parts to close") {
		t.Fatalf("land=%d %s", code, output.String())
	}
	// Once all parts close, a queued full review still holds land.
	if err := os.WriteFile(filepath.Join(f.workspace, "a.txt"), []byte("delivered\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hash, err := gitx.ContentHash(f.workspace, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	record, err := state.ReadRun(f.home, "feature-land")
	if err != nil {
		t.Fatal(err)
	}
	blocks := blockObject(record.Get("blocks"))
	p2 := blockObject(blocks.Get("P2"))
	p2.Set("status", "closed")
	blocks.Set("P2", p2)
	reviewID := "feature-F1"
	blocks.Set(reviewID, ledger.Object{{Key: "owned_files", Value: []any{"a.txt"}}, {Key: "worktree", Value: ledger.Object{{Key: "path", Value: f.workspace}}}})
	record.Set("blocks", blocks)
	features := blockObject(record.Get("mvp_features"))
	group := blockObject(features.Get("F1"))
	group.Set("review_block", reviewID)
	group.Set("file", "a.txt")
	group.Set("content_hash", hash)
	features.Set("F1", group)
	record.Set("mvp_features", features)
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	code = runBlockLand([]string{"P1", "P2", "--run", "feature-land"})
	if code != 1 || !strings.Contains(output.String(), "feature F1 full review pending") {
		t.Fatalf("pending land=%d %s", code, output.String())
	}
	for _, row := range []ledger.Object{
		{{Key: "event", Value: "review.approved"}, {Key: "block", Value: reviewID}, {Key: "file", Value: "a.txt"}, {Key: "content_hash", Value: hash}, {Key: "tree_sha", Value: "feature-tree"}},
		{{Key: "event", Value: "review.frozen_result"}, {Key: "block", Value: reviewID}, {Key: "tree_sha", Value: "feature-tree"}, {Key: "outcomes", Value: ledger.Object{{Key: "a.txt", Value: ledger.Object{{Key: "approved", Value: true}, {Key: "review_scope", Value: "block_diff"}}}}}},
	} {
		if _, err := state.WriteSigned(f.home, "feature-land", row); err != nil {
			t.Fatal(err)
		}
	}
	output.Reset()
	code = runBlockLand([]string{"P1", "P2", "--run", "feature-land"})
	// This is intentionally not a git checkout, so the ordinary land preflight
	// refuses. The signed full review must first release the feature guard.
	if code == 0 || strings.Contains(output.String(), "feature F1") {
		t.Fatalf("approved feature stayed blocked: %d %s", code, output.String())
	}

}

func TestB841PartFlags(t *testing.T) {
	flags, pos, msg := blockOpenFlags([]string{"P1", "--part-of", "F1", "--feature-parts", "P1", "P2", "P3", "--run", "parts"})
	if msg != "" || !reflect.DeepEqual(pos, []string{"P1"}) || flags["part-of"] != "F1" || !reflect.DeepEqual(flags["feature-parts"], []string{"P1", "P2", "P3"}) {
		t.Fatalf("flags=%v pos=%v msg=%s", flags, pos, msg)
	}
}
