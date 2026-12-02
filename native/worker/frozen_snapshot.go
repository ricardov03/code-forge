package worker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
)

type frozenSnapshot struct{ root, sha string }

// freezeBlock uses a private index, writes no ref and materializes only the
// block's changed files in a detached scratch repository. Git objects remain
// in the source store so signed approvals can cite the snapshot later.
func freezeBlock(source, base, workDir string, hashes []watchHash) (frozenSnapshot, error) {
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return frozenSnapshot{}, err
	}
	dir, err := os.MkdirTemp(workDir, "frozen-")
	if err != nil {
		return frozenSnapshot{}, err
	}
	fail := func(err error) (frozenSnapshot, error) { os.RemoveAll(dir); return frozenSnapshot{}, err }
	env := append(gitx.ChildEnv(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"), "GIT_AUTHOR_NAME=code-forge", "GIT_AUTHOR_EMAIL=review@code-forge.invalid", "GIT_COMMITTER_NAME=code-forge", "GIT_COMMITTER_EMAIL=review@code-forge.invalid", "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	git := func(args ...string) (string, error) {
		out, err := gitx.WithEnv(source, env, args...)
		return strings.TrimSpace(out), err
	}
	if _, err := git("read-tree", base); err != nil {
		return fail(err)
	}
	for _, h := range hashes {
		if _, err := git("add", "-A", "--", ":(literal)"+h.file); err != nil {
			return fail(err)
		}
	}
	tree, err := git("write-tree")
	if err != nil {
		return fail(err)
	}
	commit, err := git("commit-tree", tree, "-p", base, "-m", "code-forge frozen block diff")
	if err != nil {
		return fail(err)
	}
	objects, err := gitx.Run(source, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return fail(err)
	}
	root := filepath.Join(dir, "tree")
	if err := os.Mkdir(root, 0o700); err != nil {
		return fail(err)
	}
	if _, err := gitx.Run(root, "init", "-q", "--initial-branch=cf-frozen"); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git", "objects", "info"), 0o700); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "objects", "info", "alternates"), []byte(strings.TrimSpace(objects)+"\n"), 0o600); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte(commit+"\n"), 0o600); err != nil {
		return fail(err)
	}
	if _, err := gitx.Run(root, "read-tree", commit); err != nil {
		return fail(err)
	}
	for _, h := range hashes {
		if h.hash != gitx.DeletedHash {
			if _, err := gitx.Run(root, "checkout-index", "--", h.file); err != nil {
				return fail(err)
			}
		}
		frozen, err := gitx.ContentHash(root, h.file)
		if err != nil || frozen != h.hash {
			return fail(fmt.Errorf("frozen content differs: %s", h.file))
		}
	}
	return frozenSnapshot{root: root, sha: commit}, nil
}
