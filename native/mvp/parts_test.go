package mvp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB841ThreePartsQueueOnce(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = root
		cmd.Env = gitx.ChildEnv()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-qb", "fixture")
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("old\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".code-forge/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("-c", "user.name=Fixture", "-c", "user.email=f@example.invalid", "commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	record := ledger.Object{{Key: "run_id", Value: "parts"}, {Key: "project", Value: "parts"}, {Key: "workspace", Value: root}, {Key: "status", Value: "active"}, {Key: "blocks", Value: ledger.Object{}}, {Key: "orphans", Value: []any{}}, {Key: "mode", Value: "mvp"}, {Key: "mvp_profile", Value: mvp.Freeze(ledger.Object{})}}
	ids := []string{"P1", "P2", "P3"}
	files := []string{"a.txt", "b.txt", "c.txt"}
	// Each part has an independent linked worktree from the same base. This
	// catches an implementation that reviews only the final part's checkout.
	roots := []string{}
	for i, id := range ids {
		dir := filepath.Join(t.TempDir(), id)
		git("worktree", "add", "-qb", id, dir, base)
		roots = append(roots, dir)
		if err := os.WriteFile(filepath.Join(dir, files[i]), []byte(id+" delivered\n"), 0600); err != nil {
			t.Fatal(err)
		}
		block := ledger.Object{{Key: "block", Value: id}, {Key: "base_sha", Value: base}, {Key: "status", Value: "open"}, {Key: "kind", Value: "light"}, {Key: "level", Value: "L1"}, {Key: "owned_files", Value: []any{files[i]}}, {Key: "owned_kinds", Value: ledger.Object{}}, {Key: "acceptance", Value: []any{}}, {Key: "worktree", Value: ledger.Object{{Key: "path", Value: dir}, {Key: "branch", Value: id}, {Key: "base_sha", Value: base}}}}
		declared := []string(nil)
		if i == 0 {
			declared = ids
		}
		if err := mvp.RegisterParts(&record, &block, "F1", declared); err != nil {
			t.Fatal(err)
		}
		blocks := obj(record.Get("blocks"))
		blocks.Set(id, block)
		record.Set("blocks", blocks)
	}
	if err := state.SaveRun(home, record); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	if err := os.WriteFile(filepath.Join(home, ".code-forge", "runs", "parts.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		result, err := blockclose.Close(home, "parts", id, nil)
		if err != nil || !result.OK {
			t.Fatalf("close %s: %v %v", id, result, err)
		}
		entries, err := os.ReadDir(filepath.Join(root, ".code-forge", "queue"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		count := 0
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				count++
			}
		}
		want := 0
		if i == 2 {
			want = 1
		}
		if count != want {
			t.Fatalf("after part %d: %d queued, want %d", i+1, count, want)
		}
		current, err := state.ReadRun(home, "parts")
		if err != nil {
			t.Fatal(err)
		}
		part := obj(obj(current.Get("blocks")).Get(id))
		if part.Get("kind") != "light" || part.Get("level") != "L1" || part.Get("part_of") != "F1" {
			t.Fatalf("part profile changed: %v", part)
		}
		// The paired worker test exercises a real per-part review before the
		// final full session; grouping must preserve this part's review policy.
		if err := mvp.FeatureReady(current, "P1", nil, key); err == nil {
			t.Fatal("land passed before feature review")
		}
	}
	for i := 0; i < 2; i++ {
		if err := mvp.PublishFeatures(home, "parts"); err != nil {
			t.Fatal(err)
		}
	}
	current, err := state.ReadRun(home, "parts")
	if err != nil {
		t.Fatal(err)
	}
	group := obj(obj(current.Get("mvp_features")).Get("F1"))
	reviewID := group.Get("review_block").(string)
	reviewBlock := obj(obj(current.Get("blocks")).Get(reviewID))
	reviewRoot := obj(reviewBlock.Get("worktree")).Get("path").(string)
	rows := []ledger.Object{}
	outcomes := ledger.Object{}
	signed := func(row ledger.Object) ledger.Object {
		t.Helper()
		row.Set("run", "parts")
		row.Set("block", reviewID)
		r, err := sign.SignRow(row.Map(), key)
		if err != nil {
			t.Fatal(err)
		}
		data, err := ledger.Stringify(r, false)
		if err != nil {
			t.Fatal(err)
		}
		o, err := ledger.DecodeObject(data)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	for i, f := range files {
		data, err := os.ReadFile(filepath.Join(reviewRoot, f))
		if err != nil || string(data) != ids[i]+" delivered\n" {
			t.Fatalf("full feature missing %s: %s %v", f, data, err)
		}
		hash, err := gitx.ContentHash(reviewRoot, f)
		if err != nil {
			t.Fatal(err)
		}
		outcomes.Set(f, ledger.Object{{Key: "approved", Value: true}, {Key: "review_scope", Value: "block_diff"}})
		rows = append(rows, signed(ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "file", Value: f}, {Key: "content_hash", Value: hash}, {Key: "tree_sha", Value: "frozen-tree"}}))
	}
	rows = append(rows, signed(ledger.Object{{Key: "event", Value: "review.frozen_result"}, {Key: "tree_sha", Value: "frozen-tree"}, {Key: "outcomes", Value: outcomes}}))
	if err := mvp.FeatureReady(current, "P1", rows, key); err != nil {
		t.Fatal(err)
	}
	if err := mvp.FeatureReady(current, "P1", rows, []byte("wrong key")); err == nil {
		t.Fatal("unsigned feature review accepted")
	}
	if err := os.WriteFile(filepath.Join(roots[0], files[0]), []byte("changed after review\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mvp.FeatureReady(current, "P1", rows, key); err == nil {
		t.Fatal("changed part passed feature guard")
	}
	entries, err := os.ReadDir(filepath.Join(root, ".code-forge", "queue"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("duplicate queue publication: %d", len(entries))
	}
	raw, err := ledger.ReadAllOrdered(filepath.Join(home, ".code-forge", "ledger"), "parts")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, r := range raw {
		if obj(r).Get("event") == "mvp.feature_review_queued" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("feature review signed %d times", count)
	}
}

func obj(v any) ledger.Object { o, _ := v.(ledger.Object); return o }
