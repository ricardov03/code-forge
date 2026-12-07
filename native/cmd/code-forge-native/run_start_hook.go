package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/state"
)

// hookRunStartAudit is called only after run creation succeeds. Signed
// receipts (B1240) are local evidence that this parent/index pair passed
// review; git does not record whether --no-verify was used, so report missing
// receipts without guessing. A commit without one whose every changed file is
// proven (a cherry-pick of a reviewed block, B1235) or generated (B1236) is
// accepted; every other commit is listed by its full sha. B1239: 1 in 10
// signed receipts with skipped files is queued for a background full review
// (hook_audit.go).
func hookRunStartAudit(home, runID, root string, o *runOut) {
	dir, err := hookAuditDir(root)
	if err != nil {
		return
	}
	checkpoint := filepath.Join(dir, "last-run")
	if _, err = os.Stat(checkpoint); os.IsNotExist(err) {
		return
	}
	err = filelock.WithLock(filepath.Join(dir, "audit.lock"), func() error {
		old, err := os.ReadFile(checkpoint)
		if err != nil {
			return err
		}
		head := reviewCommitOf("HEAD", root)
		if head == "" {
			return nil
		}
		args := []string{"rev-list", "--reverse", "HEAD", "--not"}
		if previous := strings.TrimSpace(string(old)); previous != "" {
			if reviewCommitOf(previous, root) != "" {
				args = append(args, previous)
			} else {
				o.err("run start: hook audit checkpoint no longer resolves; auditing available history\n")
			}
		}
		// Exempt only commits made on block refs, never their human ancestors.
		blockCommits, err := hookBlockCommits(root)
		if err != nil {
			return err
		}
		out, err := gitx.Run(root, args...)
		if err != nil {
			return err
		}
		missing := []string{}
		for _, sha := range strings.Fields(out) {
			if blockCommits[sha] {
				continue
			}
			tree, e := gitx.Run(root, "rev-parse", sha+"^{tree}")
			if e != nil {
				return e
			}
			parents, e := gitx.Run(root, "rev-list", "--parents", "-n", "1", sha)
			if e != nil {
				return e
			}
			fields := strings.Fields(parents)
			parent := ""
			if len(fields) > 1 {
				parent = fields[1]
			}
			// B1240: only a signed receipt counts; else every changed file must be proven.
			tree = strings.TrimSpace(tree)
			if skipped, signed := hookAuditReceipt(root, parent, tree); signed {
				// B1239: 1 in 10 receipts with skipped files gets a full review.
				if e = hookAuditQueue(dir, sha, parent, tree, skipped); e != nil {
					return e
				}
			} else if !hookCommitProven(root, parent, sha, tree) {
				missing = append(missing, sha)
			}
		}
		if len(missing) > 0 {
			err = state.WithRunLock(home, runID, func() error {
				rec, e := state.ReadRun(home, runID)
				if e != nil {
					return e
				}
				found, _ := rec.Get("found").([]any)
				for _, sha := range missing {
					title := "Commit " + sha + " has no pre-commit review receipt (--no-verify or hook not run)"
					entry := ledger.Object{{Key: "finding", Value: fmt.Sprintf("F%d", len(found)+1)}, {Key: "fingerprint", Value: config.Hash([]string{"hook-bypass", sha})}, {Key: "source", Value: "gate"}, {Key: "title", Value: title}, {Key: "evidence", Value: sha}, {Key: "state", Value: apfStateOwner}, {Key: "reason", Value: "Review this commit with code-forge review --base " + sha + "^"}, {Key: "seen", Value: float64(1)}, {Key: "found_at", Value: autopilotStamp(time.Now())}}
					found = append(found, entry)
					if _, e = state.WriteSigned(home, runID, ledger.Object{{Key: "event", Value: "hook.bypassed"}, {Key: "commit", Value: sha}}); e != nil {
						return e
					}
				}
				rec.Set("found", found)
				return state.SaveRun(home, rec)
			})
			if err != nil {
				return err
			}
			if _, _, err = bnRefresh(home, runID, time.Now()); err != nil {
				return err
			}
			o.out(fmt.Sprintf("hook audit: %d commit(s) without review receipts listed in the binnacle\n", len(missing)))
		}
		if err = os.WriteFile(checkpoint, []byte(head+"\n"), 0600); err != nil {
			return err
		}
		// B1239: record finished skip audits, start pending ones in the background.
		return hookAuditRun(home, runID, root, dir, o)
	}, filelock.Options{})
	if err != nil {
		o.err("run start: hook audit failed: " + err.Error() + "\n")
	}
}

// Reflogs identify commits made on block branches without exempting commits
// merely inherited by a branch. Missing/expired reflogs are conservative: the
// audit reports a missing receipt rather than hiding an unreviewed commit.
func hookBlockCommits(root string) (map[string]bool, error) {
	out, err := gitx.Run(root, "for-each-ref", "--format=%(refname)", "refs/heads/forge/")
	if err != nil {
		return nil, err
	}
	refs := map[string]bool{}
	for _, ref := range strings.Fields(out) {
		refs[ref] = true
	}
	common, err := hookGitPath(root, "--git-common-dir")
	if err != nil {
		return nil, err
	}
	markers, err := filepath.Glob(filepath.Join(common, "worktrees", "*", refguard.MarkerName))
	if err != nil {
		return nil, err
	}
	for _, path := range markers {
		data, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		for _, line := range strings.Split(string(data), "\n") {
			if ref, ok := strings.CutPrefix(line, "own "); ok {
				refs[ref] = true
			}
		}
	}
	commits := map[string]bool{}
	for ref := range refs {
		log, e := gitx.Run(root, "reflog", "show", "--format=%H%x00%gs", ref)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(log, "\n") {
			sha, reason, ok := strings.Cut(line, "\x00")
			if ok && (strings.HasPrefix(reason, "commit:") || strings.HasPrefix(reason, "commit (") || strings.HasPrefix(reason, "rebase (") || strings.HasPrefix(reason, "cherry-pick:")) {
				commits[sha] = true
			}
		}
	}
	return commits, nil
}

// hookCommitProven is true when every file commit changes against parent is a
// generated file equal to its generator output (B1236) or holds a signed
// approval for its bytes in this review context (B1235), judged by parent's
// config, rules and lenses with no intent or acceptance, as the block review
// writes it. A root commit, an empty change or any error proves nothing.
func hookCommitProven(root, parent, commit, tree string) bool {
	if parent == "" {
		return false
	}
	out, err := gitx.Run(root, "diff", "--name-only", "-z", "--no-renames", parent, commit)
	if err != nil {
		return false
	}
	files := reviewSplitNul(out)
	if len(files) == 0 {
		return false
	}
	cfg, _, err := review.ProofConfig(root, parent)
	if err != nil {
		return false
	}
	fields, err := stagedCacheFields(root, parent, tree, cfg, cliParsed{values: map[string]string{}})
	if err != nil {
		return false
	}
	if files, err = stagedGenerated(root, tree, cfg, files, 60); err != nil {
		return false
	}
	pending, _, err := stagedProven(root, parent, tree, cfg, fields, files)
	return err == nil && len(pending) == 0
}
