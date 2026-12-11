package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// dryRunHooks uses a detached clone with shared objects, rather than a linked
// worktree: code-forge's pre-commit review then runs in the foreground. The
// installed scripts and repository config still come from the source repo.
// No refs, index entries or release files in that repo are written.
func (a *app) dryRunHooks(root, branch, tag string, plan []planFile) (err error) {
	hooks := map[string]string{}
	for _, name := range []string{"pre-commit", "pre-push"} {
		path, e := a.gitOk(root, "rev-parse", "--git-path", "hooks/"+name)
		if e != nil {
			return e
		}
		path = strings.TrimSpace(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		info, e := os.Stat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			hooks[name] = path
		}
	}
	if len(hooks) == 0 {
		a.out("hooks: skipped (no pre-commit or pre-push hook installed)\n")
		return nil
	}
	tmp, err := os.MkdirTemp("", "code-forge-release-hooks-")
	if err != nil {
		return err
	}
	defer func() {
		if e := os.RemoveAll(tmp); e != nil && err == nil {
			err = fmt.Errorf("clean release hook worktree: %w", e)
		}
	}()
	work := filepath.Join(tmp, "repo")
	head, err := a.gitOk(root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if _, err = a.gitOk(root, "clone", "--shared", "--no-checkout", "--", root, work); err != nil {
		return err
	}
	// Include the original local config (identity, signing and hook settings),
	// overriding its worktree selectors so every git child stays in the clone.
	common, err := a.gitOk(root, "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	common = strings.TrimSpace(common)
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	// Keep overrides in a final include: `git config core.*` would insert
	// them into the clone's first [core] section, before the source include.
	overrides := filepath.Join(tmp, "worktree.config")
	for _, kv := range [][2]string{
		{"core.bare", "false"}, {"core.worktree", work},
		{"core.hooksPath", filepath.Dir(or(hooks["pre-commit"], hooks["pre-push"]))},
	} {
		if _, err = a.gitOk(work, "config", "--file", overrides, kv[0], kv[1]); err != nil {
			return err
		}
	}
	for _, path := range []string{filepath.Join(common, "config"), overrides} {
		if _, err = a.gitOk(work, "config", "--local", "--add", "include.path", path); err != nil {
			return err
		}
	}
	if _, err = a.gitOk(work, "switch", "--detach", strings.TrimSpace(head)); err != nil {
		return err
	}
	files := make([]string, len(plan))
	for i, f := range plan {
		files[i] = f.file
		if err = os.WriteFile(filepath.Join(work, f.file), []byte(f.after), 0o644); err != nil {
			return err
		}
	}
	if _, err = a.gitOk(work, append([]string{"add", "--"}, files...)...); err != nil {
		return err
	}
	// Match the real release's path-limited commit, including its hooks.
	commit := a.git(work, append([]string{"commit", "-m", "Release " + tag, "--"}, files...), 0)
	if commit.code != 0 {
		return &refusal{"hooks: pre-commit/release commit refused: " + jsTrim(or(commit.stderr, commit.stdout, commit.errMsg))}
	}
	preCommit := "skipped (not installed)"
	if hooks["pre-commit"] != "" {
		preCommit = "passed"
	}
	a.out("hooks: pre-commit " + preCommit + "\n")
	if hooks["pre-push"] == "" {
		a.out("hooks: pre-push skipped (not installed)\n")
		return nil
	}
	sha, err := a.gitOk(work, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	url, err := a.gitOk(root, "remote", "get-url", "--push", "origin")
	if err != nil {
		return err
	}
	remote, err := a.gitOk(root, "ls-remote", "--heads", strings.TrimSpace(url), "refs/heads/"+branch)
	if err != nil {
		return err
	}
	old := strings.Repeat("0", len(strings.TrimSpace(sha)))
	if fields := strings.Fields(remote); len(fields) >= 2 {
		old = fields[0]
	}
	ref := "refs/heads/" + branch
	if branch == "HEAD" {
		ref = "HEAD"
	}
	cmd := exec.Command(hooks["pre-push"], "origin", strings.TrimSpace(url))
	cmd.Dir, cmd.Env = work, gitChildEnv()
	cmd.Stdin = strings.NewReader(ref + " " + strings.TrimSpace(sha) + " refs/heads/" + branch + " " + old + "\n")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if e := cmd.Run(); e != nil {
		return &refusal{"hooks: pre-push refused: " + jsTrim(output.String()) + " (" + e.Error() + ")"}
	}
	a.out("hooks: pre-commit " + preCommit + ", pre-push passed\n")
	return nil
}
