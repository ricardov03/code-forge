package mvp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
)

func featureEnv() []string {
	return append(gitx.ChildEnv(), "GIT_AUTHOR_NAME=code-forge", "GIT_AUTHOR_EMAIL=review@code-forge.invalid", "GIT_COMMITTER_NAME=code-forge", "GIT_COMMITTER_EMAIL=review@code-forge.invalid", "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
}

func capturePart(root, base string, block ledger.Object, run string) (string, []string, error) {
	changed, err := gitx.ChangedFiles(root, base)
	if err != nil {
		return "", nil, err
	}
	paths, _ := block.Get("owned_files").([]any)
	kinds := obj(block.Get("owned_kinds"))
	files := []string{}
	for _, f := range changed {
		if owned.OwnsFile(paths, kinds, f) {
			files = append(files, f)
		}
	}
	scratch := filepath.Join(root, ".code-forge", "mvp-features", run)
	if err := os.MkdirAll(scratch, 0700); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(scratch, "capture-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(dir)
	env := append(featureEnv(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	git := func(args ...string) (string, error) {
		out, e := gitx.WithEnv(root, env, args...)
		return strings.TrimSpace(out), e
	}
	if _, err := git("read-tree", base); err != nil {
		return "", nil, err
	}
	for _, f := range files {
		if _, err := git("add", "-A", "--", ":(literal)"+f); err != nil {
			return "", nil, err
		}
	}
	tree, err := git("write-tree")
	if err != nil {
		return "", nil, err
	}
	commit, err := git("commit-tree", tree, "-p", base, "-m", "code-forge delivered feature part")
	return commit, files, err
}

// assembleFeature merges the part snapshots with git's real three-way merge.
// A conflict refuses the final close; no ref or live index is written.
func assembleFeature(workspace, base, run, id string, commits, files []string) (string, string, error) {
	git := func(args ...string) (string, error) {
		out, e := gitx.WithEnv(workspace, featureEnv(), args...)
		return strings.TrimSpace(out), e
	}
	merged := commits[0]
	for _, commit := range commits[1:] {
		out, err := git("merge-tree", "--write-tree", merged, commit)
		if err != nil {
			return "", "", fmt.Errorf("feature parts conflict; reconcile the part diffs before final close: %w", err)
		}
		tree := strings.Split(out, "\n")[0]
		merged, err = git("commit-tree", tree, "-p", merged, "-p", commit, "-m", "code-forge complete feature diff")
		if err != nil {
			return "", "", err
		}
	}
	dir := filepath.Join(workspace, ".code-forge", "mvp-features", run, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", "", err
	}
	root, err := os.MkdirTemp(dir, "tree-")
	if err != nil {
		return "", "", err
	}
	fail := func(e error) (string, string, error) { os.RemoveAll(root); return "", "", e }
	if _, err := gitx.Run(root, "init", "-q", "--initial-branch=cf-feature"); err != nil {
		return fail(err)
	}
	objects, err := git("rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git", "objects", "info"), 0700); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "objects", "info", "alternates"), []byte(objects+"\n"), 0600); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte(merged+"\n"), 0600); err != nil {
		return fail(err)
	}
	if _, err := gitx.Run(root, "read-tree", merged); err != nil {
		return fail(err)
	}
	// Materialize the whole tree for ordinary context readers. Only the union
	// of delivered owned files enters the full-review packet.
	if _, err := gitx.Run(root, "checkout-index", "--all"); err != nil {
		return fail(err)
	}
	return root, merged, nil
}
