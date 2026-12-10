package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/state"
)

type laneVerifiedBlock struct {
	id, last string
	files    []string
	entry    ledger.Object
}
type laneVerified struct {
	run, workspace, base, head, branch string
	blocks                             []*laneVerifiedBlock
}

var laneCommitID = regexp.MustCompile(`^(B[0-9]+[a-z]?)[: ]`)

// Verify committed bytes, not the current review queue or an unsigned report.
// The signed close supplies the ordinary acceptance/gate checks; the lane
// checks additionally bind every commit to its block and latest review.
// Coders close before committing (the normal block workflow), so close time
// is not an upper bound on commit time. Committed content must still match
// its approved review hash, even when the commit follows the signed close.
func laneVerify(home, run string) (*laneVerified, error) {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return nil, err
	}
	policy := blockObject(record.Get("lane"))
	lane := &laneVerified{run: run, workspace: blockString(record.Get("workspace")), base: blockString(policy.Get("base")), branch: blockString(policy.Get("branch"))}
	if lane.base == "" || lane.branch == "" {
		return nil, fmt.Errorf("run %s is not a pinned lane", run)
	}
	top, err := gitx.RepoTop(lane.workspace)
	if err != nil {
		return nil, err
	}
	if proof.Real(top) != proof.Real(lane.workspace) {
		return nil, fmt.Errorf("lane workspace must be the repository root")
	}
	branch, err := gitx.Run(top, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || strings.TrimSpace(branch) != lane.branch {
		return nil, fmt.Errorf("lane branch changed")
	}
	status, err := gitx.Run(top, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(status) != "" {
		return nil, fmt.Errorf("lane worktree is dirty")
	}
	head, err := gitx.Run(top, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	lane.head = strings.TrimSpace(head)
	if _, err := gitx.Run(top, "merge-base", "--is-ancestor", lane.base, lane.head); err != nil {
		return nil, fmt.Errorf("lane no longer descends from its pinned base")
	}
	big, err := landBigFiles(top, landBigFileDefaultMB*1000000, lane.head, lane.base)
	if err != nil {
		return nil, err
	}
	if len(big) > 0 {
		return nil, fmt.Errorf("lane size exceeds %d MB: %s", landBigFileDefaultMB, big[0].path)
	}
	blocks := blockObject(record.Get("blocks"))
	limit, err := laneBlockLimit(policy.Get("max_blocks"))
	if err != nil {
		return nil, err
	}
	if len(blocks) < 1 || len(blocks) > limit {
		return nil, fmt.Errorf("lane must contain 1 to %d closed blocks", limit)
	}
	values, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), blockString(record.Get("project")))
	if err != nil {
		return nil, err
	}
	key, err := blockclose.ReadKey(home, run)
	if err != nil {
		return nil, err
	}
	rows := []gatecheck.Row{}
	for _, value := range values {
		r, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid lane ledger row")
		}
		if r["run"] == run {
			rows = append(rows, r)
		}
	}
	commits, err := gitx.Run(top, "log", "--reverse", "--format=%H%x09%cI%x09%s", lane.base+".."+lane.head)
	if err != nil {
		return nil, err
	}
	// Use the same signed foreign ownership evidence as close/dry-run/settle.
	changed, err := gitx.Run(top, "log", "--format=", "--name-only", "-z", lane.base+".."+lane.head)
	if err != nil {
		return nil, err
	}
	foreignFiles := []string{}
	for _, file := range strings.Split(changed, "\x00") {
		if file = strings.TrimSpace(file); file != "" && !gates.Has(foreignFiles, file) {
			foreignFiles = append(foreignFiles, file)
		}
	}
	// Include this run's signed closes too: a block can be reviewed and
	// closed at a merge snapshot after its last block-labelled commit.
	accounted := gatecheck.ClosedChanges(home, top, lane.base, "", record, foreignFiles)
	byID := map[string]*laneVerifiedBlock{}
	type foreignCommit struct{ sha, subject, changed string }
	foreign := []foreignCommit{}
	for _, line := range strings.Split(strings.TrimSpace(commits), "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("lane has no block commits")
		}
		changed, err := gitx.Run(top, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", fields[0]+"^1", fields[0])
		if err != nil {
			return nil, err
		}
		match := laneCommitID.FindStringSubmatch(fields[2])
		// Only this run's block list defines its blocks. Validate imported
		// paths after collecting the run's own committed work, since a shared
		// file may have a later reviewed update here (as at block close).
		if match == nil || blocks.Get(match[1]) == nil {
			foreign = append(foreign, foreignCommit{fields[0], fields[2], changed})
			continue
		}
		id := match[1]
		entry := blockObject(blocks.Get(id))
		if entry.Get("status") != "closed" {
			return nil, fmt.Errorf("block %s must be closed", id)
		}
		opened, e1 := time.Parse(time.RFC3339Nano, blockString(entry.Get("opened_at")))
		committed, e2 := time.Parse(time.RFC3339, fields[1])
		// Git commit dates have second precision; accept the open in that second.
		if e1 != nil || e2 != nil || opened.Unix() > committed.Unix() {
			return nil, fmt.Errorf("block %s must open before its first commit", id)
		}
		b := byID[id]
		if b == nil {
			b = &laneVerifiedBlock{id: id, entry: entry}
			byID[id] = b
			lane.blocks = append(lane.blocks, b)
		}
		b.last = fields[0]
		parents, err := gitx.Run(top, "rev-list", "--parents", "-n", "1", b.last)
		if err != nil {
			return nil, err
		}
		if len(strings.Fields(parents)) != 2 {
			return nil, fmt.Errorf("lane block commits cannot be merges")
		}
		for _, file := range strings.Split(changed, "\x00") {
			if file == "" {
				continue
			}
			if !gatecheck.Owns("", entry, file) {
				return nil, fmt.Errorf("block %s changed %s which is not owned", id, file)
			}
			if !gates.Has(b.files, file) {
				b.files = append(b.files, file)
			}
		}
	}
	if len(byID) != len(blocks) {
		return nil, fmt.Errorf("every lane block must have a commit")
	}
	// Match close's net-diff file set. The clean checkout above makes this
	// base-to-HEAD; keep historical paths for commit ownership checks below.
	netFiles, err := gitx.ChangedFiles(top, lane.base)
	if err != nil {
		return nil, err
	}
	// A path actually changed by an own block is checked by that block's
	// signed reviews below. Bind it to the final tree too: a foreign edit
	// after the last own commit must not hide behind earlier own work.
	ownFiles := map[string]bool{}
	for _, b := range lane.blocks {
		for _, file := range b.files {
			_, err := gitx.Run(top, "diff", "--quiet", b.last, lane.head, "--", ":(literal)"+file)
			if err == nil {
				ownFiles[file] = true
			}
		}
	}
	for _, commit := range foreign {
		if commit.changed == "" {
			parents, err := gitx.Run(top, "rev-list", "--parents", "-n", "1", commit.sha)
			if err == nil && len(strings.Fields(parents)) > 2 {
				continue // A merge with no first-parent delta imports no paths.
			}
			return nil, fmt.Errorf("commit %s has no block changes", commit.sha)
		}
		for _, file := range strings.Split(strings.TrimSuffix(commit.changed, "\x00"), "\x00") {
			if accounted[file] || ownFiles[file] {
				continue
			}
			if laneCommitID.FindStringSubmatch(commit.subject) == nil {
				return nil, fmt.Errorf("commit %s has no block id", commit.sha)
			}
			return nil, fmt.Errorf("foreign commit %s has unowned change %s", commit.sha, file)
		}
	}
	for _, b := range lane.blocks {
		dispatched, closed := false, false
		for _, row := range rows {
			if row["block"] != b.id {
				continue
			}
			if row["event"] == "dispatch" && gatecheck.Verified(row, key) {
				dispatched = true
			}
			if row["event"] == "block.close" && gatecheck.Verified(row, key) {
				closed = true
				if commit := blockString(row["commit"]); commit != "" {
					_, after := gitx.Run(top, "merge-base", "--is-ancestor", b.last, commit)
					_, before := gitx.Run(top, "merge-base", "--is-ancestor", commit, lane.head)
					if after == nil && before == nil {
						b.last = commit
					}
				}
			}
		}
		if !dispatched || !closed {
			return nil, fmt.Errorf("block %s needs signed dispatch and close evidence", b.id)
		}
		files := []gatecheck.File{}
		for _, file := range b.files {
			if !gates.Has(netFiles, file) {
				continue
			}
			exists, err := gitx.Run(top, "ls-tree", "--name-only", b.last, "--", file)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(exists) == "" {
				continue
			}
			body, err := gitx.Run(top, "show", b.last+":"+file)
			if err != nil {
				return nil, err
			}
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
			files = append(files, gatecheck.File{File: file, Hash: hash})
		}
		// B1140: close rules need the whole committed block. A late finding
		// in another file can be resolved by its repaired, approved content;
		// answers likewise need both the reviewed and answering file hashes.
		// Use close's base-aware proof rules against the clean committed tree,
		// including fixture proofs bound to this block's effective base.
		base := blockString(b.entry.Get("base_sha"))
		if tree := blockObject(b.entry.Get("worktree")); tree.Get("base_sha") != nil {
			base = blockString(tree.Get("base_sha"))
		}
		checked := gatecheck.EvaluateTree(top, base, gatecheck.Input{Run: run, Block: b.id, Files: files, ProofFiles: files, Rows: rows, Key: key, ResultFiles: gatecheck.LoadResultFiles(top, run, b.id, rows, key)})
		if checked.Unknown {
			return nil, fmt.Errorf("block %s: committed-content review evidence could not be evaluated", b.id)
		}
		if len(checked.Blockers) > 0 {
			return nil, fmt.Errorf("block %s: %s", b.id, gatecheck.Reason(checked.Blockers))
		}
	}
	return lane, nil
}

func runLaneIntegration(args []string) int {
	sub := args[0]
	usage := laneReadyUsage
	if sub == "combine" {
		usage = laneCombineUsage
	}
	fail := func(err error, code int) int {
		fmt.Fprintf(safeStderr, "lane %s: %v\n", sub, err)
		if code == 2 {
			fmt.Fprint(safeStderr, usage)
		}
		return code
	}
	run, json, finish, ids := "", false, false, []string{}
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			fmt.Fprint(safeStdout, usage)
			return 0
		case "--run":
			if run != "" || i+1 == len(args) {
				return fail(fmt.Errorf("--run needs one value and may only be given once"), 2)
			}
			i++
			run = args[i]
		case "--finish":
			if sub != "combine" || finish {
				return fail(fmt.Errorf("--finish is supported once by lane combine only"), 2)
			}
			finish = true
		case "--json":
			if sub != "ready" || json {
				return fail(fmt.Errorf("--json is supported once by lane ready only"), 2)
			}
			json = true
		default:
			if strings.HasPrefix(args[i], "-") || sub != "combine" {
				return fail(fmt.Errorf("unknown argument %s", args[i]), 2)
			}
			ids = append(ids, args[i])
		}
	}
	if run == "" || sub == "combine" && !finish && len(ids) == 0 || finish && len(ids) > 0 {
		return fail(fmt.Errorf("needs --run <id> and lane combine also needs lane runs"), 2)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err, 1)
	}
	if sub == "combine" {
		var err error
		if finish {
			err = laneFinish(home, run)
		} else {
			err = laneCombine(home, run, ids)
		}
		if err != nil {
			return fail(err, 1)
		}
		return 0
	}
	lane, err := laneVerify(home, run)
	if json {
		row := ledger.Object{{Key: "run", Value: run}, {Key: "ready", Value: err == nil}}
		if err == nil {
			row.Set("head", lane.head)
			row.Set("base", lane.base)
		} else {
			row.Set("reason", err.Error())
		}
		data, _ := ledger.Stringify(row, false)
		fmt.Fprintln(safeStdout, string(data))
	}
	if err != nil {
		return fail(err, 1)
	}
	if !json {
		fmt.Fprintf(safeStdout, "lane %s ready at %s (%d blocks)\n", run, lane.head, len(lane.blocks))
	}
	return 0
}
