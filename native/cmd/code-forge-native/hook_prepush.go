package main

// B1237: the push gate. pre-commit never runs on cherry-pick, rebase, merge
// or revert, so `hook install --pre-push` installs a pre-push hook that
// checks every outgoing commit, oldest first: a valid signed receipt (B1240)
// or every changed file proven or generated-equal (hookCommitProven) lets it
// go with no model call; any other commit is reviewed now by `review
// --staged` in a throwaway linked worktree whose HEAD is the commit's parent
// and whose index is the commit's tree. A finding, a timeout, a reviewer
// that is down or a root commit refuses the push and names the full sha and
// the files. Fail closed.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/review"
)

const hookPushTag = "# code-forge push gate (B1237)"
const hookPrePushUsage = "usage: code-forge hook pre-push [--max <seconds>] <remote> [<url>]\n"

// hookPushScript is the installed pre-push hook: git's stdin and arguments
// go straight to `hook pre-push`.
func hookPushScript(binary, max string) string {
	resolve := strings.ReplaceAll(hookResolve(binary), "code-forge pre-commit:", "code-forge pre-push:")
	return "#!/bin/sh\n" + hookPushTag + "\nunset CODE_FORGE_RUN_ID\n" + resolve + `exec "$cf" hook pre-push --max ` + max + ` "$@"` + "\n"
}

// hookPushCommit is one outgoing commit with its tree and first parent.
type hookPushCommit struct{ sha, tree, parent string }

// hookPushCommits lists the commits git's pre-push stdin would send, oldest
// first, each once. A delete sends nothing; a new ref or a remote sha this
// repository does not have is measured against every remote-tracking ref
// (a commit already on any remote has left the machine; `git push <url>`
// passes the URL as remote, which names no tracking ref). B1411: a push by
// URL moves no tracking ref either, so when that list is not empty the
// remote at url is asked, once per push, for its default branch, and what
// that branch holds is not listed. Without an answer the wide list stays.
func hookPushCommits(root, url string, in io.Reader) ([]hookPushCommit, error) {
	asked, remoteHead := false, ""
	seen := map[string]bool{}
	list := []hookPushCommit{}
	scan := bufio.NewScanner(in)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 4 {
			return nil, fmt.Errorf("unexpected pre-push line %q", scan.Text())
		}
		local, remoteSha := fields[1], fields[3]
		if strings.Trim(local, "0") == "" {
			continue // a delete pushes no commit
		}
		args := []string{"rev-list", "--reverse", "--format=%H %T %P", local, "--not"}
		wide := strings.Trim(remoteSha, "0") == "" || reviewCommitOf(remoteSha, root) == ""
		if wide {
			args = append(args, "--remotes")
		} else {
			args = append(args, remoteSha)
		}
		out, err := gitx.Run(root, args...)
		if err != nil {
			return nil, err
		}
		if wide && strings.TrimSpace(out) != "" {
			if !asked {
				asked, remoteHead = true, hookPushRemoteHead(root, url)
			}
			if remoteHead != "" {
				if narrow, err := gitx.Run(root, append(args, remoteHead)...); err == nil {
					out = narrow
				}
			}
		}
		for _, line := range strings.Split(out, "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || f[0] == "commit" || seen[f[0]] {
				continue
			}
			seen[f[0]] = true
			c := hookPushCommit{sha: f[0], tree: f[1]}
			if len(f) > 2 {
				c.parent = f[2]
			}
			list = append(list, c)
		}
	}
	return list, scan.Err()
}

// hookPushLookupLimit is how long a push waits for the remote's default branch.
const hookPushLookupLimit = 5 * time.Second

// hookPushRemoteHead asks the remote at url for the commit of its default
// branch (HEAD) and returns its sha when this repository has that commit,
// else "" (B1411). It never fails a push and prints nothing: git's error
// text can hold the URL with its login. It keeps the environment git gave
// the hook, not gitx.ChildEnv, which drops the user's credential helper and
// ssh command, and turns every password prompt off. The new session leaves
// ssh no terminal to ask on and is the process group killed at the limit.
func hookPushRemoteHead(root, url string) string {
	ctx, cancel := context.WithTimeout(context.Background(), hookPushLookupLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--", url, "HEAD")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // a child that outlived git
		}
		return ""
	}
	head := ""
	for _, line := range strings.Split(out.String(), "\n") {
		// The pattern HEAD also matches refs that only end in /HEAD.
		sha, ref, _ := strings.Cut(line, "\t")
		if ref != "HEAD" {
			continue
		}
		if head != "" || !reviewShaRe.MatchString(sha) || (len(sha) != 40 && len(sha) != 64) {
			return ""
		}
		head = sha
	}
	if head == "" || reviewCommitOf(head, root) != head {
		return ""
	}
	return head
}

// hookPushPending names the files of c that neither a generator nor a
// signed proof covers, for the refusal; on any error every changed file.
func hookPushPending(root string, c hookPushCommit) []string {
	out, err := gitx.Run(root, "diff", "--name-only", "-z", "--no-renames", c.parent, c.sha)
	if err != nil {
		return []string{"(files unknown: " + strings.TrimSpace(err.Error()) + ")"}
	}
	files := []string{}
	for _, file := range reviewSplitNul(out) {
		if file != config.Filename && file != ".code-forge" && !strings.HasPrefix(file, ".code-forge/") {
			files = append(files, file)
		}
	}
	cfg, _, err := review.ProofConfig(root, c.parent)
	if err != nil {
		return files
	}
	fields, err := stagedCacheFields(root, c.parent, c.tree, cfg, cliParsed{values: map[string]string{}})
	if err != nil {
		return files
	}
	rest, err := stagedGenerated(root, c.tree, cfg, files, 60)
	if err != nil {
		return files
	}
	if pending, _, err := stagedProven(root, c.parent, c.tree, cfg, fields, rest); err == nil && len(pending) > 0 {
		return pending
	}
	return files
}

// hookPushReview runs `review --staged` on a snapshot of c: a detached
// linked worktree at c's parent with c's tree as its index. The worktree
// shares the git common dir, so a pass writes c's signed receipt.
func hookPushReview(root string, c hookPushCommit, max int) (string, error) {
	self, err := rvfSelf()
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "code-forge-push-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	wt := filepath.Join(tmp, "commit")
	if _, err = gitx.Run(root, "worktree", "add", "--detach", "--no-checkout", "--quiet", wt, c.parent); err != nil {
		return "", err
	}
	defer func() {
		_, _ = gitx.Run(root, "worktree", "remove", "--force", wt)
		_, _ = gitx.Run(root, "worktree", "prune")
	}()
	if _, err = gitx.Run(wt, "read-tree", "--reset", "-u", c.tree); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max)*time.Second+30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "review", "--staged", "--json", "--max", strconv.Itoa(max))
	cmd.Dir = wt
	env := []string{}
	for _, kv := range gitx.ChildEnv() {
		if !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") && !strings.HasPrefix(kv, stagedContextRootEnv+"=") {
			env = append(env, kv)
		}
	}
	// B1379: the snapshot never holds a git-ignored context file; the child
	// reads such a file from root, the folder of the commit or push.
	cmd.Env = append(env, stagedContextRootEnv+"="+root)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	if ctx.Err() != nil {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return out.String(), fmt.Errorf("timeout")
	}
	if err != nil {
		return out.String(), fmt.Errorf("review did not pass")
	}
	if !strings.Contains(out.String(), `"ok":true`) {
		return out.String(), fmt.Errorf("review returned no approval")
	}
	return out.String(), nil
}

// runHookPrePush is `hook pre-push [--max <seconds>] <remote> [<url>]`, the
// command the installed pre-push hook runs with git's stdin.
func runHookPrePush(args []string) int {
	fail := func(code int, message string) int {
		fmt.Fprintln(safeStderr, "hook pre-push: "+message)
		return code
	}
	p, bad := cliParseFlags(args, cliSpec{values: []string{"max"}, booleans: []string{"help"}})
	if bad != "" {
		return fail(2, bad)
	}
	if p.booleans["help"] {
		fmt.Fprint(safeStdout, hookPrePushUsage)
		return 0
	}
	if len(p.positionals) < 1 || len(p.positionals) > 2 {
		fmt.Fprint(safeStderr, hookPrePushUsage)
		return fail(2, "expected <remote> [<url>] as git passes them")
	}
	max := 300
	if value, ok := p.values["max"]; ok {
		n, err := strconv.Atoi(strings.TrimSuffix(value, "s"))
		if err != nil || n <= 0 || !reviewMaxRe.MatchString(value) {
			return fail(2, "--max must be whole seconds")
		}
		max = n
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(1, err.Error())
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil {
		return fail(2, "not inside a git repository")
	}
	// Blocks have their own review gate. Only the guard marker that block
	// open installs counts, never a forge/* branch name: a push of main
	// from a checkout on such a branch is still checked.
	if marker, err := hookGitPath(root, "--git-path", refguard.MarkerName); err == nil {
		if _, err = os.Stat(marker); err == nil {
			return 0
		}
	}
	start := time.Now()
	// The last positional is the URL git pushes to, or the only name given.
	commits, err := hookPushCommits(root, p.positionals[len(p.positionals)-1], os.Stdin)
	if err != nil {
		return fail(1, "cannot list outgoing commits: "+err.Error()+"; push refused")
	}
	reviewed := 0
	for _, c := range commits {
		if c.parent == "" {
			return fail(1, "commit "+c.sha+" is a root commit (no parent to review it against; a first push of this history); push refused")
		}
		if hookReceiptValid(root, c.parent, c.tree) || hookCommitProven(root, c.parent, c.sha, c.tree) {
			hookDeferredClear(root, c.parent, c.tree) // B1238: a finished background review
			continue
		}
		files := hookPushPending(root, c)
		// B1238: a linked worktree's pre-commit started this commit's review
		// in the background; wait for it within --max. Fail closed.
		if found, out, err := hookDeferredWait(root, c, start.Add(time.Duration(max)*time.Second)); found {
			if err == nil && !hookReceiptValid(root, c.parent, c.tree) {
				err = fmt.Errorf("background review passed but left no valid signed receipt")
			}
			if err != nil {
				fmt.Fprint(safeStderr, out)
				return fail(1, "commit "+c.sha+" file(s) "+strings.Join(files, ", ")+": "+err.Error()+"; push refused")
			}
			hookIgnoredNotes(out)
			reviewed++
			continue
		}
		fmt.Fprintln(safeStderr, "hook pre-push: reviewing commit "+c.sha+": "+strings.Join(files, ", "))
		out, err := hookPushReview(root, c, max)
		if err != nil {
			fmt.Fprint(safeStderr, out)
			return fail(1, "commit "+c.sha+" file(s) "+strings.Join(files, ", ")+": "+err.Error()+"; push refused")
		}
		hookIgnoredNotes(out)
		reviewed++
	}
	fmt.Fprintf(safeStderr, "hook pre-push: %d commit(s) checked, %d reviewed, %s\n", len(commits), reviewed, time.Since(start).Round(time.Millisecond))
	return 0
}

// hookIgnoredNotes repeats a passed review's B1380 notes, one line per
// git-ignored file it read as context, so a push names them like
// `review --staged` does; the rest of a passed review's output stays quiet.
func hookIgnoredNotes(out string) {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, rvfIgnoredNote) {
			fmt.Fprintln(safeStderr, "hook pre-push: "+strings.TrimSpace(line))
		}
	}
}
