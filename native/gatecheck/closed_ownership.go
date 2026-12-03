package gatecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

var ownershipCommit = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
var ownershipRun = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var ownershipBlock = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var ownershipRelease = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?(?:\+[A-Za-z0-9.-]+)?$`)

// ClosedChanges returns committed foreign changes accounted for by a closed
// block or an imported tagged release. It never accounts for index/worktree
// edits. Callers share this result for scope, orphan and claim decisions.
func ClosedChanges(home, top, base, run string, record ledger.Object, files []string) map[string]bool {
	accounted := map[string]bool{}
	if len(files) == 0 || !ownershipCommit.MatchString(base) {
		return accounted
	}
	common := ownershipCommon(top)
	if common == "" {
		return accounted
	}
	values, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), Text(record.Get("project")))
	if err != nil {
		return accounted
	}
	rows := []Row{}
	for _, v := range values {
		if r, ok := v.(map[string]any); ok {
			rows = append(rows, r)
		}
	}
	type evidence struct {
		record ledger.Object
		key    []byte
	}
	runs := map[string]evidence{}
	for _, row := range rows {
		other, id := Text(row["run"]), Text(row["block"])
		if row["event"] != "block.close" || !ownershipRun.MatchString(other) || other == run || !ownershipBlock.MatchString(id) {
			continue
		}
		e, loaded := runs[other]
		if !loaded {
			r, err := state.ReadRun(home, other)
			keyPath := filepath.Join(home, ".code-forge", "runs", other+".key")
			st, statErr := os.Lstat(keyPath)
			if err == nil && statErr == nil && st.Mode().IsRegular() && st.Mode().Perm()&0077 == 0 && ownershipCommon(Text(r.Get("workspace"))) == common && r.Get("project") == record.Get("project") {
				key, _ := os.ReadFile(keyPath)
				if len(key) == 32 {
					e = evidence{r, key}
				}
			}
			runs[other] = e
		}
		if e.record == nil || !Verified(row, e.key) {
			continue
		}
		block := Object(Object(e.record.Get("blocks")).Get(id))
		if block.Get("status") != "closed" {
			continue
		}
		originBase := Text(row["base_sha"])
		commit := Text(row["commit"])
		legacy := commit == ""
		if legacy {
			// Old closes signed approvals but stored their commit in the done
			// file. Treat it only as a locator: its file bytes must independently
			// match a signed approval and its ownership a signed dispatch/claim.
			data, _ := os.ReadFile(filepath.Join(home, ".code-forge", "runs", other, "blocks", id+".done.json"))
			var done map[string]any
			if json.Unmarshal(data, &done) == nil {
				commit = Text(done["commit"])
			}
		}
		if originBase == "" {
			for _, r := range rows {
				if r["run"] == other && r["block"] == id && r["event"] == "dispatch" && Verified(r, e.key) {
					originBase = Text(r["base_sha"])
				}
			}
		}
		if !ownershipCommit.MatchString(originBase) {
			continue
		}
		if !ownershipCommit.MatchString(commit) {
			continue
		}
		if _, err := gitx.Run(top, "merge-base", "--is-ancestor", commit, "HEAD"); err != nil {
			continue
		}
		if _, err := gitx.Run(top, "merge-base", "--is-ancestor", commit, base); err == nil {
			continue
		}
		prefix := Prefix(top, Text(e.record.Get("workspace")))
		// A linked worktree has its own root, not a subdirectory of top.
		if otherTop, err := gitx.RepoTop(Text(e.record.Get("workspace"))); err == nil {
			prefix = Prefix(otherTop, Text(e.record.Get("workspace")))
		}
		ownedDelta, err := gitx.Run(top, "diff", "--name-only", "-z", originBase, commit, "--")
		if err != nil {
			continue
		}
		for _, file := range files {
			if !slices.Contains(strings.Split(ownedDelta, "\x00"), file) {
				continue
			}
			if accounted[file] || !ownershipUnchanged(top, commit, file) {
				continue
			}
			owned, approved := false, !legacy
			if row["owned_files"] != nil {
				owned = Owns(prefix, ledger.Object{{Key: "owned_files", Value: row["owned_files"]}, {Key: "owned_kinds", Value: row["owned_kinds"]}}, file)
			}
			for _, r := range rows {
				if r["run"] != other || r["block"] != id || !Verified(r, e.key) {
					continue
				}
				if r["event"] == "dispatch" && row["owned_files"] == nil {
					owned = owned || Owns(prefix, ownershipDeclaration(top, commit, r["owned_files"]), file)
				}
				if r["event"] == "block.claim" {
					owned = owned || Owns(prefix, ownershipDeclaration(top, commit, []any{r["path"]}), file)
				}
				if r["event"] == "review.approved" && r["file"] == file {
					hash, err := gitx.ContentHash(top, file)
					approved = approved || err == nil && r["content_hash"] == hash
				}
			}
			if owned && approved {
				accounted[file] = true
			}
		}
	}
	// A merge imports the union of its parent histories. Only the tagged
	// release portion of a side parent is trusted; untagged additions and
	// merge resolutions that differ from the release remain unowned.
	merges, _ := gitx.Run(top, "rev-list", "--merges", "--parents", base+"..HEAD")
	tags, _ := gitx.Run(top, "tag", "--list")
	releaseRoots := ownershipReleaseRoots(top)
	for _, tag := range strings.Fields(tags) {
		// Release refs need independent integration-branch provenance. A tag
		// created only on this block's branch cannot excuse its own files.
		if !ownershipRelease.MatchString(tag) {
			continue
		}
		out, err := gitx.Run(top, "rev-parse", "--verify", "refs/tags/"+tag+"^{commit}")
		commit := strings.TrimSpace(out)
		if err != nil || !ownershipCommit.MatchString(commit) {
			continue
		}
		trusted := false
		for _, root := range releaseRoots {
			if _, err := gitx.Run(top, "merge-base", "--is-ancestor", commit, root); err == nil {
				trusted = true
				break
			}
		}
		if !trusted {
			continue
		}
		for _, merge := range strings.Split(strings.TrimSpace(merges), "\n") {
			parents := strings.Fields(merge)
			if len(parents) < 3 {
				continue
			}
			if _, err := gitx.Run(top, "merge-base", "--is-ancestor", commit, parents[1]); err == nil {
				continue
			}
			for _, side := range parents[2:] {
				if _, err := gitx.Run(top, "merge-base", "--is-ancestor", commit, side); err != nil {
					continue
				}
				ancestor, err := gitx.Run(top, "merge-base", parents[1], commit)
				if err != nil {
					continue
				}
				delta, err := gitx.Run(top, "diff", "--name-only", "-z", strings.TrimSpace(ancestor), commit, "--")
				if err != nil {
					continue
				}
				for _, file := range files {
					if !accounted[file] && slices.Contains(strings.Split(delta, "\x00"), file) && ownershipUnchanged(top, commit, file) {
						accounted[file] = true
					}
				}
			}
		}
	}
	return accounted
}

func ownershipCommon(top string) string {
	if top == "" {
		return ""
	}
	out, err := gitx.Run(top, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(strings.TrimSpace(out))
	if err != nil {
		return ""
	}
	return real
}

func ownershipUnchanged(top, commit, file string) bool {
	if ReviewPath(file) != file || file == "" {
		return false
	}
	// Diff includes executable modes, deletions, symlinks and index changes;
	// an untracked replacement must also be rejected.
	status, err := gitx.Run(top, "status", "--porcelain", "--untracked-files=all", "--", file)
	if err != nil || status != "" {
		return false
	}
	_, err = gitx.Run(top, "diff", "--quiet", commit, "--", file)
	return err == nil
}

// Infer directory entries from the bound Git tree, never unsigned run kinds.
func ownershipDeclaration(top, commit string, entries any) ledger.Object {
	kinds := ledger.Object{}
	for _, value := range array(entries) {
		entry := Text(value)
		if ReviewPath(entry) != entry || entry == "" {
			continue
		}
		if kind, err := gitx.Run(top, "cat-file", "-t", commit+":"+entry); err == nil && strings.TrimSpace(kind) == "tree" {
			kinds.Set(entry, "dir")
		}
	}
	return ledger.Object{{Key: "owned_files", Value: entries}, {Key: "owned_kinds", Value: kinds}}
}

// Prefer the fetched default branch; local default branches are useful in
// offline repositories, but the active block branch is never its own authority.
func ownershipReleaseRoots(top string) []string {
	current, _ := gitx.Run(top, "symbolic-ref", "--quiet", "HEAD")
	remote, _ := gitx.Run(top, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	if ref := strings.TrimSpace(remote); ref != "" {
		if _, err := gitx.Run(top, "rev-parse", "--verify", ref+"^{commit}"); err == nil {
			return []string{ref}
		}
	}
	configured, _ := gitx.Run(top, "config", "--get", "init.defaultBranch")
	candidates := []string{strings.TrimSpace(remote), "refs/heads/" + strings.TrimSpace(configured), "refs/heads/main", "refs/heads/master"}
	roots := []string{}
	for _, ref := range candidates {
		if ref == "" || ref == "refs/heads/" || ref == strings.TrimSpace(current) || slices.Contains(roots, ref) {
			continue
		}
		if _, err := gitx.Run(top, "rev-parse", "--verify", ref+"^{commit}"); err == nil {
			roots = append(roots, ref)
		}
	}
	return roots
}
