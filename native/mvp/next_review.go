package mvp

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

func nextSnapshot(record, block ledger.Object, source string) (NextDebt, ledger.Object, error) {
	sum := sha256.Sum256([]byte(source))
	id := fmt.Sprintf("next-review-%x", sum[:8])
	base := text(block.Get("base_sha"))
	commit, files, err := capturePart(partRoot(record, block), base, block, text(record.Get("run_id")))
	if err != nil {
		return NextDebt{}, nil, err
	}
	if len(files) == 0 {
		return NextDebt{}, nil, fmt.Errorf("hardening debt %s has no delivered diff", source)
	}
	root, tree, err := assembleFeature(text(record.Get("workspace")), base, text(record.Get("run_id")), id, []string{commit}, files)
	if err != nil {
		return NextDebt{}, nil, err
	}
	paths := []any{}
	for _, file := range files {
		paths = append(paths, file)
	}
	entry := ledger.Object{{Key: "block", Value: id}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: paths}, {Key: "owned_kinds", Value: ledger.Object{}}, {Key: "level", Value: "L2"}, {Key: "kind", Value: "code"}, {Key: "feature_review", Value: true}, {Key: "status", Value: "closed"}, {Key: "acceptance", Value: block.Get("acceptance")}, {Key: "worktree", Value: ledger.Object{{Key: "path", Value: root}, {Key: "branch", Value: id}, {Key: "base_sha", Value: base}}}}
	blocks := obj(record.Get("blocks"))
	blocks.Set(id, entry)
	record.Set("blocks", blocks)
	debt, err := nextDebt(record, source, id)
	debt.TreeSHA = tree
	return debt, entry, err
}
func nextDebt(record ledger.Object, source, id string) (NextDebt, error) {
	entry := obj(obj(record.Get("blocks")).Get(id))
	if entry.Get("level") != "L2" || entry.Get("feature_review") != true {
		return NextDebt{}, fmt.Errorf("feature %s lacks a full L2 review entry", source)
	}
	hashes := map[string]string{}
	files, _ := entry.Get("owned_files").([]any)
	for _, raw := range files {
		file := text(raw)
		hash, err := gitx.ContentHash(partRoot(record, entry), file)
		if err != nil {
			return NextDebt{}, err
		}
		hashes[file] = hash
	}
	if len(hashes) == 0 {
		return NextDebt{}, fmt.Errorf("review %s has no delivered files", id)
	}
	return NextDebt{Source: source, ReviewBlock: id, Hashes: hashes}, nil
}

// The latest signed full outcome and its matching exact-byte approvals close
// debt. Per-file fallback, an unsigned status or an earlier pass cannot do so.
func nextDebtReviewed(record ledger.Object, debt NextDebt, rows []map[string]any) bool {
	entry := obj(obj(record.Get("blocks")).Get(debt.ReviewBlock))
	for file, expected := range debt.Hashes {
		hash, err := gitx.ContentHash(partRoot(record, entry), file)
		if err != nil || hash != expected {
			return false
		}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row["block"] != debt.ReviewBlock || row["event"] != "review.frozen_result" {
			continue
		}
		outcomes, _ := row["outcomes"].(map[string]any)
		for file, expected := range debt.Hashes {
			out, _ := outcomes[file].(map[string]any)
			if out["approved"] != true || out["review_scope"] != "block_diff" || out["per_file"] == true {
				return false
			}
			approved := false
			for j := i; j >= 0; j-- {
				a := rows[j]
				if a["block"] == debt.ReviewBlock && a["file"] == file && a["event"] == "review.approved" && a["tree_sha"] == row["tree_sha"] && a["content_hash"] == expected {
					approved = true
					break
				}
			}
			if !approved {
				return false
			}
		}
		return true
	}
	return false
}
func signedNext(record ledger.Object, rows []map[string]any) (NextResult, bool, error) {
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i]["event"] == "mvp.next" {
			var result NextResult
			err := nextObject(rows[i]["next"], &result)
			return result, true, err
		}
	}
	if record.Get("mvp_next") != nil {
		return NextResult{}, false, fmt.Errorf("phase 2 has no signed promotion")
	}
	return NextResult{}, false, nil
}

// PublishNext retries queue publication after the signed run state is visible.
func PublishNext(home, run string) error {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return err
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return err
	}
	result, active, err := signedNext(record, rows)
	if err != nil || !active {
		return err
	}
	for _, debt := range result.Debt {
		if nextDebtReviewed(record, debt, rows) {
			continue
		}
		entry := obj(obj(record.Get("blocks")).Get(debt.ReviewBlock))
		root := partRoot(record, entry)
		files := []string{}
		for file := range debt.Hashes {
			files = append(files, file)
		}
		sort.Strings(files)
		if len(files) == 0 {
			return fmt.Errorf("review %s has no delivered files", debt.ReviewBlock)
		}
		file := files[0]
		hash := debt.Hashes[file]
		p := ticket.Parts{Run: run, Block: debt.ReviewBlock, File: file, ContentHash: hash, Tree: &root}
		if err := queue.Publish(filepath.Join(text(record.Get("workspace")), ".code-forge/queue"), p, ticket.ReviewID(p), time.Now()); err != nil {
			return err
		}
	}
	return nil
}

// NextReady is the phase 2 land barrier, including batches. Ordinary MVP and
// unrelated blocks retain their existing land checks.
func NextReady(home, run string, record ledger.Object, ids []string) error {
	if record.Get("mvp_next") == nil && record.Get("mvp_approval") == nil {
		return nil
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return err
	}
	result, active, err := signedNext(record, rows)
	if err != nil || !active {
		return err
	}
	phase2 := false
	for _, id := range ids {
		for _, b := range result.Pipeline {
			phase2 = phase2 || id == b.ID
		}
	}
	if !phase2 {
		return nil
	}
	pending := []string{}
	for _, debt := range result.Debt {
		if !nextDebtReviewed(record, debt, rows) {
			pending = append(pending, debt.Source+" ("+debt.ReviewBlock+")")
		}
	}
	if len(pending) > 0 {
		return fmt.Errorf("phase 2 land waits for full L2 hardening debt: %s", strings.Join(pending, ", "))
	}
	return nil
}
