package mvp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

// RegisterParts freezes the complete membership on the first open. Declaring
// all IDs up front prevents an early "last part" when later parts are unopened.
// Called under the run lock by block open; there is no hand state mutation.
func RegisterParts(record *ledger.Object, block *ledger.Object, feature string, parts []string) error {
	if feature == "" && len(parts) == 0 {
		return nil
	}
	if _, ok := Config(*record); !ok {
		return fmt.Errorf("feature parts require an MVP run")
	}
	valid := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)
	if !valid.MatchString(feature) {
		return fmt.Errorf("--part-of must be a feature identifier (1..32 characters)")
	}
	features := obj(record.Get("mvp_features"))
	group := obj(features.Get(feature))
	if group.Get("review_block") != nil {
		return fmt.Errorf("feature %s already reached its final review; membership is frozen", feature)
	}
	expected, _ := group.Get("parts").([]any)
	if len(expected) == 0 {
		if len(parts) < 2 {
			return fmt.Errorf("first part requires --feature-parts with every part ID")
		}
		seen := map[string]bool{}
		for _, id := range parts {
			if !valid.MatchString(id) || seen[id] {
				return fmt.Errorf("feature part IDs must be valid and unique")
			}
			seen[id] = true
			expected = append(expected, id)
		}
		group = ledger.Object{{Key: "parts", Value: expected}, {Key: "base_sha", Value: block.Get("base_sha")}}
	} else if len(parts) > 0 {
		proposed := []any{}
		for _, id := range parts {
			proposed = append(proposed, id)
		}
		if !reflect.DeepEqual(expected, proposed) {
			return fmt.Errorf("feature %s membership is frozen", feature)
		}
	}
	included := false
	for _, id := range expected {
		if id == block.Get("block") {
			included = true
		}
		other := obj(obj(record.Get("blocks")).Get(text(id)))
		if owner := text(other.Get("part_of")); owner != "" && owner != feature {
			return fmt.Errorf("part %s belongs to another feature", text(id))
		}
	}
	if !included {
		return fmt.Errorf("block is not a declared part of feature %s", feature)
	}
	// A part waiting on a human is not complete; use ordinary blocks for these
	// owner checkpoints, ahead of the feature's build parts.
	clauses, _ := block.Get("acceptance").([]any)
	for _, raw := range clauses {
		if obj(raw).Get("kind") == "human_check" {
			return fmt.Errorf("feature build parts require automated acceptance; keep human checkpoints in preceding blocks")
		}
	}
	block.Set("part_of", feature)
	features.Set(feature, group)
	record.Set("mvp_features", features)
	return nil
}

// ClosePart captures each delivered owned diff in an immutable git commit,
// then builds a review-only entry exactly once, after all declared parts close.
// It is called inside CloseDeferring's run transaction.
func ClosePart(record *ledger.Object, block *ledger.Object) ([]ledger.Object, error) {
	feature := text(block.Get("part_of"))
	if feature == "" || block.Get("status") != "closed" {
		return nil, nil
	}
	group := obj(obj(record.Get("mvp_features")).Get(feature))
	if len(group) == 0 {
		return nil, fmt.Errorf("feature %s has no frozen membership", feature)
	}
	if group.Get("review_block") != nil {
		return nil, nil
	}
	source := partRoot(*record, *block)
	commit, files, err := capturePart(source, text(block.Get("base_sha")), *block, text(record.Get("run_id")))
	if err != nil {
		return nil, err
	}
	block.Set("mvp_part_commit", commit)
	hashes := ledger.Object{}
	for _, file := range files {
		hashes.Set(file, gitx.TreeStamp(source, file))
	}
	block.Set("mvp_part_stamps", hashes)
	blocks := obj(record.Get("blocks"))
	blocks.Set(text(block.Get("block")), *block)
	record.Set("blocks", blocks)
	parts, _ := group.Get("parts").([]any)
	commits := []string{}
	owned := map[string]bool{}
	clauses := []any{}
	for _, id := range parts {
		part := obj(blocks.Get(text(id)))
		if part.Get("status") != "closed" || part.Get("mvp_part_commit") == nil {
			return nil, nil
		}
		if part.Get("part_of") != feature {
			return nil, fmt.Errorf("feature %s part %s has different membership", feature, text(id))
		}
		commits = append(commits, text(part.Get("mvp_part_commit")))
		for _, stamp := range obj(part.Get("mvp_part_stamps")) {
			owned[stamp.Key] = true
		}
		a, _ := part.Get("acceptance").([]any)
		clauses = append(clauses, a...)
	}
	files = nil
	for f := range owned {
		files = append(files, f)
	}
	gitx.SortStrings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("feature %s has no delivered diff", feature)
	}
	sum := sha256.Sum256([]byte(feature))
	id := "feature-" + hex.EncodeToString(sum[:8])
	if blocks.Get(id) != nil {
		return nil, fmt.Errorf("feature review block ID %s is already in use", id)
	}
	base := text(group.Get("base_sha"))
	workspace := text(record.Get("workspace"))
	root, merged, err := assembleFeature(workspace, base, text(record.Get("run_id")), id, commits, files)
	if err != nil {
		return nil, err
	}
	paths := []any{}
	for _, f := range files {
		paths = append(paths, f)
	}
	entry := ledger.Object{{Key: "block", Value: id}, {Key: "base_sha", Value: base}, {Key: "owned_files", Value: paths}, {Key: "owned_kinds", Value: ledger.Object{}}, {Key: "level", Value: "L2"}, {Key: "kind", Value: "code"}, {Key: "feature_review", Value: true}, {Key: "status", Value: "closed"}, {Key: "acceptance", Value: clauses}, {Key: "worktree", Value: ledger.Object{{Key: "path", Value: root}, {Key: "branch", Value: id}, {Key: "base_sha", Value: base}}}}
	blocks.Set(id, entry)
	record.Set("blocks", blocks)
	group.Set("review_block", id)
	group.Set("tree_sha", merged)
	hash, err := gitx.ContentHash(root, files[0])
	if err != nil {
		return nil, err
	}
	p := ticket.Parts{Run: text(record.Get("run_id")), Block: id, File: files[0], ContentHash: hash, Tree: &root}
	group.Set("ticket", ticket.ReviewID(p))
	group.Set("file", files[0])
	group.Set("content_hash", hash)
	features := obj(record.Get("mvp_features"))
	features.Set(feature, group)
	record.Set("mvp_features", features)
	return []ledger.Object{{{Key: "event", Value: "mvp.feature_review_queued"}, {Key: "feature", Value: feature}, {Key: "review_block", Value: id}, {Key: "ticket", Value: group.Get("ticket")}, {Key: "tree_sha", Value: merged}}}, nil
}

func partRoot(record, block ledger.Object) string {
	if root := text(obj(block.Get("worktree")).Get("path")); root != "" {
		return root
	}
	return text(record.Get("workspace"))
}

// PublishFeatures is idempotent and runs after the saved run makes the
// review-only entries visible to the worker. Land repeats it to recover a
// crash between the close transaction and queue publication.
func PublishFeatures(home, run string) error {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return err
	}
	for _, f := range obj(record.Get("mvp_features")) {
		group := obj(f.Value)
		id := text(group.Get("review_block"))
		if id == "" {
			continue
		}
		root := partRoot(record, obj(obj(record.Get("blocks")).Get(id)))
		p := ticket.Parts{Run: run, Block: id, File: text(group.Get("file")), ContentHash: text(group.Get("content_hash")), Tree: &root}
		if err := queue.Publish(filepath.Join(text(record.Get("workspace")), ".code-forge", "queue"), p, ticket.ReviewID(p), time.Now()); err != nil {
			return err
		}
	}
	return nil
}

// FeatureReady requires a signed full-session outcome for every delivered
// file. Per-part reviews or per-file fallback approvals cannot satisfy it.
func FeatureReady(record ledger.Object, id string, rows []ledger.Object, key []byte) error {
	block := obj(obj(record.Get("blocks")).Get(id))
	feature := text(block.Get("part_of"))
	if feature == "" {
		return nil
	}
	group := obj(obj(record.Get("mvp_features")).Get(feature))
	reviewBlock := text(group.Get("review_block"))
	if reviewBlock == "" {
		return fmt.Errorf("feature %s waits for all declared parts to close", feature)
	}
	parts, _ := group.Get("parts").([]any)
	for _, p := range parts {
		part := obj(obj(record.Get("blocks")).Get(text(p)))
		for _, s := range obj(part.Get("mvp_part_stamps")) {
			if gitx.TreeStamp(partRoot(record, part), s.Key) != s.Value {
				return fmt.Errorf("feature %s part %s changed after delivery", feature, text(p))
			}
		}
	}
	entry := obj(obj(record.Get("blocks")).Get(reviewBlock))
	files, _ := entry.Get("owned_files").([]any)
	root := partRoot(record, entry)
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row.Get("run") != record.Get("run_id") || row.Get("block") != reviewBlock || row.Get("event") != "review.frozen_result" {
			continue
		}
		verified, err := sign.VerifyRow(row.Map(), key)
		if err != nil || !verified.OK {
			continue
		}
		outcomes := obj(row.Get("outcomes"))
		for _, raw := range files {
			file := text(raw)
			out := obj(outcomes.Get(file))
			if out.Get("approved") != true || out.Get("review_scope") != "block_diff" || out.Get("per_file") == true {
				return fmt.Errorf("feature %s full review has unresolved files", feature)
			}
			// Bind the full outcome to a signed approval of these exact frozen bytes.
			hash, err := gitx.ContentHash(root, file)
			if err != nil {
				return err
			}
			approved := false
			for _, a := range rows {
				if a.Get("run") == record.Get("run_id") && a.Get("block") == reviewBlock && a.Get("event") == "review.approved" && a.Get("file") == file && a.Get("content_hash") == hash && a.Get("tree_sha") == row.Get("tree_sha") {
					v, e := sign.VerifyRow(a.Map(), key)
					approved = e == nil && v.OK
					if approved {
						break
					}
				}
			}
			if !approved {
				return fmt.Errorf("feature %s full review is stale", feature)
			}
		}
		return nil
	}
	return fmt.Errorf("feature %s full review pending (%s)", feature, reviewBlock)
}
