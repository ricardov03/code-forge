package main

// B1238: deferred review in linked worktrees. The installed pre-commit runs
// `hook pre-commit --max <s>`. In the main checkout that is `review --staged`
// as before (the commit waits for its review). In a linked worktree (git-dir
// differs from git-common-dir, the only signal) the hook does the same
// config, context, cache, generator and proof checks; when files remain
// unproven it starts `hook deferred-review` detached, with its own log and
// state under <git common dir>/code-forge-hook/deferred/, and the commit
// returns at once. The background review reviews the commit's parent and
// index tree in a throwaway snapshot (hookPushReview) and a pass writes the
// signed receipt (B1240). The push gate (B1237) waits for an unfinished
// background review of an outgoing commit, bounded by its --max; a finding,
// a timeout or a dead background review refuses the push. Any doubt in the
// pre-commit falls back to the blocking review.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/reviewcache"
)

// hookDeferredState is the background review of one parent/tree pair.
type hookDeferredState struct {
	Parent   string   `json:"parent"`
	Tree     string   `json:"tree"`
	Files    []string `json:"files"`
	State    string   `json:"state"` // running, passed, refused
	PID      int      `json:"pid"`
	Started  string   `json:"started"`
	Finished string   `json:"finished,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Log      string   `json:"log"`
}

// hookLinkedWorktree is true when root is a linked worktree: its git dir is
// not the common git dir.
func hookLinkedWorktree(root string) bool {
	dir, err := hookGitPath(root, "--git-dir")
	if err != nil {
		return false
	}
	common, err := hookGitPath(root, "--git-common-dir")
	if err != nil {
		return false
	}
	if d, e := filepath.EvalSymlinks(dir); e == nil {
		dir = d
	}
	if c, e := filepath.EvalSymlinks(common); e == nil {
		common = c
	}
	return dir != common
}

// hookDeferredPaths are the state, log and lock files of parent with tree.
func hookDeferredPaths(root, parent, tree string) (state, log, lock string, err error) {
	dir, err := hookAuditDir(root)
	if err != nil {
		return "", "", "", err
	}
	base := filepath.Join(dir, "deferred", config.Hash([]string{parent, tree}))
	return base + ".json", base + ".log", base + ".lock", nil
}

func hookDeferredRead(path string) (hookDeferredState, bool) {
	var s hookDeferredState
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &s) != nil {
		return s, false
	}
	return s, true
}

func hookDeferredWrite(path string, s hookDeferredState) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".deferred-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

// hookDeferPending runs the staged review's skips (whole-index cache,
// generator, signed proof, per-file cache) and names the files that still
// need a model review. ok is false on any doubt: the caller then runs the
// blocking review, which refuses or passes as before.
func hookDeferPending(root, head, tree string, max int) ([]string, bool) {
	headTree, err := gitx.Run(root, "rev-parse", "HEAD^{tree}")
	if err != nil || strings.TrimSpace(headTree) == tree {
		return nil, false
	}
	cfg, _, err := stagedConfig(root, head, tree)
	if err != nil {
		return nil, false
	}
	if why, _ := stagedContextProblem(root, head, cfg); why != "" {
		return nil, false
	}
	p := cliParsed{values: map[string]string{}}
	fields, err := stagedCacheFields(root, head, tree, cfg, p)
	if err != nil {
		return nil, false
	}
	cacheEnabled := true
	if r, ok := cfg["review"].(map[string]any); ok {
		cacheEnabled = r["cache"] != false
	}
	skipsOff := stagedSkipsOff(root, cfg)
	if skipsOff {
		cacheEnabled = false
	}
	if cacheEnabled {
		if _, hit := (reviewcache.Store{Root: root}).Get(fields); hit {
			return nil, false
		}
	}
	changed, err := gitx.Run(root, "diff", "--name-only", "-z", head, tree)
	if err != nil {
		return nil, false
	}
	files := []string{}
	for _, file := range reviewSplitNul(changed) {
		if strings.HasPrefix(file, "-") {
			return nil, false
		}
		if file != config.Filename && file != ".code-forge" && !strings.HasPrefix(file, ".code-forge/") {
			files = append(files, file)
		}
	}
	if skipsOff {
		return files, len(files) > 0
	}
	if files, err = stagedGenerated(root, tree, cfg, files, max); err != nil {
		return nil, false
	}
	if files, _, err = stagedProven(root, head, tree, cfg, fields, files); err != nil {
		return nil, false
	}
	_, files = stagedFileCacheSkip(root, head, tree, cfg, p, cacheEnabled, files)
	return files, len(files) > 0
}

// hookDeferStart starts the detached background review of head with tree.
// The lock file is taken here and handed to the child, so it is held from
// before this hook returns until the background review ends or dies.
func hookDeferStart(root, head, tree string, files []string, max int) (string, error) {
	statePath, logPath, lockPath, err := hookDeferredPaths(root, head, tree)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(statePath), 0700); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		// The same parent and tree are under review already.
		return logPath, nil
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", err
	}
	defer logFile.Close()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return "", err
	}
	defer devnull.Close()
	self, err := rvfSelf()
	if err != nil {
		return "", err
	}
	state := hookDeferredState{Parent: head, Tree: tree, Files: files, State: "running", Started: time.Now().UTC().Format(time.RFC3339), Log: logPath}
	if err = hookDeferredWrite(statePath, state); err != nil {
		return "", err
	}
	cmd := exec.Command(self, "hook", "deferred-review", "--parent", head, "--tree", tree, "--max", strconv.Itoa(max))
	cmd.Dir = root
	env := []string{}
	for _, kv := range gitx.ChildEnv() {
		if !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, logFile, logFile
	cmd.ExtraFiles = []*os.File{lock} // fd 3: the lock
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = cmd.Start(); err != nil {
		_ = os.Remove(statePath)
		return "", err
	}
	_ = cmd.Process.Release() // the child records its own pid: only it writes after start
	return logPath, nil
}

// runHookPreCommit is `hook pre-commit [--max <seconds>]`, run by the
// installed pre-commit hook.
func runHookPreCommit(args []string) int {
	p, bad := cliParseFlags(args, cliSpec{values: []string{"max"}})
	if bad != "" || len(p.positionals) > 0 {
		fmt.Fprintln(safeStderr, "hook pre-commit: usage: code-forge hook pre-commit [--max <seconds>]")
		return 2
	}
	maxText := hookDefaultMaxSeconds
	if value, ok := p.values["max"]; ok {
		maxText = value
	}
	max, err := strconv.Atoi(strings.TrimSuffix(maxText, "s"))
	if err != nil || max <= 0 || !reviewMaxRe.MatchString(maxText) {
		fmt.Fprintln(safeStderr, "hook pre-commit: --max must be whole seconds")
		return 2
	}
	blocking := []string{"--staged", "--max", strconv.Itoa(max)}
	cwd, err := os.Getwd()
	if err != nil {
		return runReviewVerb(blocking)
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil || !hookLinkedWorktree(root) || hookBlockWorktree(root) {
		return runReviewVerb(blocking) // the main checkout never defers
	}
	head := reviewCommitOf("HEAD", root)
	if head == "" {
		return runReviewVerb(blocking)
	}
	tree, err := stagedIndexTree(root)
	if err != nil {
		return runReviewVerb(blocking)
	}
	start := time.Now()
	files, ok := hookDeferPending(root, head, tree, max)
	if !ok {
		return runReviewVerb(blocking) // nothing for a model to review, or any doubt
	}
	log, err := hookDeferStart(root, head, tree, files, max)
	if err != nil {
		fmt.Fprintln(safeStderr, "code-forge pre-commit: cannot start the background review ("+err.Error()+"); reviewing now")
		return runReviewVerb(blocking)
	}
	fmt.Fprintf(safeStderr, "code-forge pre-commit: linked worktree: review of %s runs in the background (log %s); the push gate waits for it (%s)\n", strings.Join(files, ", "), log, time.Since(start).Round(time.Millisecond))
	return 0
}

// runHookDeferredReview is `hook deferred-review --parent <sha> --tree <sha>
// --max <seconds>`, the detached background review. fd 3 is the lock its
// starter took; it is held until this process ends.
func runHookDeferredReview(args []string) int {
	p, bad := cliParseFlags(args, cliSpec{values: []string{"parent", "tree", "max"}})
	parent, tree := p.values["parent"], p.values["tree"]
	max, err := strconv.Atoi(p.values["max"])
	if bad != "" || parent == "" || tree == "" || err != nil || max <= 0 {
		fmt.Fprintln(safeStderr, "hook deferred-review: usage: code-forge hook deferred-review --parent <sha> --tree <sha> --max <seconds>")
		return 2
	}
	// The push gate waits for this review: lower CPU priority without
	// Darwin background I/O throttling, which can stall progress under load.
	processLower(safeStderr)
	deadline := time.Now().Add(time.Duration(max) * time.Second)
	syscall.CloseOnExec(3) // the review's children must not hold the lock
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(safeStderr, "hook deferred-review: "+err.Error())
		return 1
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil {
		fmt.Fprintln(safeStderr, "hook deferred-review: not inside a git repository")
		return 1
	}
	statePath, _, _, err := hookDeferredPaths(root, parent, tree)
	if err != nil {
		fmt.Fprintln(safeStderr, "hook deferred-review: "+err.Error())
		return 1
	}
	state, _ := hookDeferredRead(statePath)
	state.Parent, state.Tree, state.State, state.PID = parent, tree, "running", os.Getpid()
	if err = hookDeferredWrite(statePath, state); err != nil {
		fmt.Fprintln(safeStderr, "hook deferred-review: "+err.Error())
		return 1
	}
	fmt.Fprintf(safeStdout, "hook deferred-review: parent %s tree %s files %s\n", parent, tree, strings.Join(state.Files, ", "))
	release, err := hookDeferredSlot(deadline, safeStdout)
	out := ""
	if err == nil {
		defer release()
		remaining := int(math.Ceil(time.Until(deadline).Seconds()))
		if remaining <= 0 {
			err = fmt.Errorf("timeout waiting for a deferred-review slot")
		} else {
			out, err = hookPushReview(root, hookPushCommit{parent: parent, tree: tree}, remaining)
		}
	}
	fmt.Fprint(safeStdout, out)
	state.Finished = time.Now().UTC().Format(time.RFC3339)
	state.State = "passed"
	if err == nil && !hookReceiptValid(root, parent, tree) {
		err = fmt.Errorf("review passed but wrote no valid signed receipt")
	}
	if err != nil {
		state.State, state.Detail = "refused", err.Error()
	}
	fmt.Fprintln(safeStdout, "hook deferred-review: "+state.State+" "+state.Detail)
	if werr := hookDeferredWrite(statePath, state); werr != nil {
		fmt.Fprintln(safeStderr, "hook deferred-review: "+werr.Error())
		return 1
	}
	if err != nil {
		return 1
	}
	return 0
}

// hookDeferredClear removes the state of parent with tree so the next push
// reviews the commit itself.
func hookDeferredClear(root, parent, tree string) {
	if statePath, _, _, err := hookDeferredPaths(root, parent, tree); err == nil {
		_ = os.Remove(statePath)
	}
}

// hookDeferredWait waits, until deadline, for the background review of c.
// found is false when none was started for c. On return with found, err is
// nil only for a pass; out is the background review's log.
func hookDeferredWait(root string, c hookPushCommit, deadline time.Time) (found bool, out string, err error) {
	statePath, logPath, lockPath, perr := hookDeferredPaths(root, c.parent, c.tree)
	if perr != nil {
		return false, "", nil
	}
	if _, ok := hookDeferredRead(statePath); !ok {
		return false, "", nil
	}
	said := false
	for {
		state, ok := hookDeferredRead(statePath)
		if !ok {
			return true, "", fmt.Errorf("background review state unreadable")
		}
		if state.State != "running" {
			data, _ := os.ReadFile(logPath)
			hookDeferredClear(root, c.parent, c.tree)
			if state.State == "passed" {
				return true, string(data), nil
			}
			return true, string(data), fmt.Errorf("background review refused: %s", state.Detail)
		}
		if !hookDeferredAlive(lockPath) {
			if again, ok := hookDeferredRead(statePath); ok && again.State != "running" {
				continue
			}
			data, _ := os.ReadFile(logPath)
			hookDeferredClear(root, c.parent, c.tree)
			return true, string(data), fmt.Errorf("background review died before it finished (pid %d); the next push reviews the commit", state.PID)
		}
		if !time.Now().Before(deadline) {
			return true, "", fmt.Errorf("timeout waiting for the background review (log %s)", logPath)
		}
		if !said {
			fmt.Fprintln(safeStderr, "hook pre-push: waiting for the background review of commit "+c.sha+" (log "+logPath+")")
			said = true
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// hookDeferredAlive is true while some process holds the review's lock.
func hookDeferredAlive(lockPath string) bool {
	f, err := os.OpenFile(lockPath, os.O_RDWR, 0600)
	if err != nil {
		return false
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return true
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}
