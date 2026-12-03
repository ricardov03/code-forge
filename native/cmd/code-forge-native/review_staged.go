package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
	"github.com/ricardov03/code-forge/native/sign"
)

// Keep Git's hook-provided index selection for write-tree (partial commits
// use a temporary index). Every child that operates on the snapshot gets a
// GIT_*-free environment instead.
func stagedIndexTree(root string) (string, error) {
	env := gitx.ChildEnv()
	if index := os.Getenv("GIT_INDEX_FILE"); index != "" {
		if !filepath.IsAbs(index) {
			index = filepath.Join(root, index)
		}
		env = append(env, "GIT_INDEX_FILE="+index)
	}
	out, err := gitx.WithEnv(root, env, "write-tree")
	return strings.TrimSpace(out), err
}
func stagedReceipt(root, head, tree string) error {
	dir, err := hookAuditDir(root)
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "passed")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, config.Hash([]string{head, tree})), []byte("reviewed\n"), 0600)
}
func stagedCacheFields(root, head, tree string, cfg map[string]any, p cliParsed) (reviewcache.Fields, error) {
	lenses := map[string]string{}
	for _, name := range review.Lenses {
		text, err := review.LoadLens(name)
		if err != nil {
			return reviewcache.Fields{}, err
		}
		lenses[name] = text
	}
	// --max bounds waiting, not model spend or review content. A completed
	// signed pass remains valid with a shorter wait; cfg includes USD budgets.
	intent := p.values["intent"]
	acceptance := ""
	if path := p.values["acceptance"]; path != "" {
		data, err := os.ReadFile(runResolve(root, path))
		if err != nil {
			return reviewcache.Fields{}, err
		}
		acceptance = string(data)
	}
	return reviewcache.Fields{Content: tree, Hunks: config.Hash([]string{head, tree}), Lens: config.Hash(lenses), Reviewer: config.Hash(cfg), Context: config.Hash([]string{"staged-v1", head, tree}), Acceptance: config.Hash([]string{intent, acceptance})}, nil
}
func runReviewStaged(p cliParsed) int {
	fail := func(code int, message string) int { fmt.Fprintln(safeStderr, "review --staged: "+message); return code }
	for _, name := range []string{"base", "run"} {
		if _, ok := p.values[name]; ok {
			return fail(2, "cannot combine --staged with --"+name)
		}
	}
	if _, ok := p.multi["files"]; ok {
		return fail(2, "cannot combine --staged with --files")
	}
	if p.booleans["keep-run"] {
		return fail(2, "cannot combine --staged with --keep-run")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(1, err.Error())
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil {
		return fail(2, "not inside a git repository")
	}
	if hookBlockWorktree(root) {
		if p.booleans["json"] {
			fmt.Fprintln(safeStdout, `{"ok":true,"staged":true,"skipped":"block_worktree"}`)
		} else {
			fmt.Fprintln(safeStdout, "review --staged: skipped block worktree")
		}
		return 0
	}
	head := reviewCommitOf("HEAD", root)
	if head == "" {
		return fail(2, "the repository has no commit yet; commit once before installing the hook")
	}
	tree, err := stagedIndexTree(root)
	if err != nil {
		return fail(1, "cannot read index: "+err.Error())
	}
	headTree, err := gitx.Run(root, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return fail(1, err.Error())
	}
	if strings.TrimSpace(headTree) == tree {
		if err := stagedReceipt(root, head, tree); err != nil {
			return fail(1, err.Error())
		}
		if p.booleans["json"] {
			fmt.Fprintln(safeStdout, `{"ok":true,"staged":true,"nothing_to_review":true}`)
		} else {
			fmt.Fprintln(safeStdout, "nothing staged to review")
		}
		return 0
	}
	cfg, err := config.Load(root)
	if err != nil {
		return fail(2, err.Error())
	}
	if path, ok := p.values["acceptance"]; ok {
		p.values["acceptance"] = runResolve(cwd, path)
	}
	fields, err := stagedCacheFields(root, head, tree, cfg, p)
	if err != nil {
		return fail(2, err.Error())
	}
	cache := reviewcache.Store{Root: root}
	cacheEnabled := true
	if r, ok := cfg["review"].(map[string]any); ok {
		cacheEnabled = r["cache"] != false
	}
	emit := func(cached bool) {
		if p.booleans["json"] {
			source := "review"
			if cached {
				source = "cache"
			}
			fmt.Fprintf(safeStdout, "{\"ok\":true,\"staged\":true,\"source\":%q}\n", source)
		} else if cached {
			fmt.Fprintln(safeStdout, "staged review approved (cache; no model calls)")
		} else {
			fmt.Fprintln(safeStdout, "staged review approved")
		}
	}
	if cacheEnabled {
		if _, ok := cache.Get(fields); ok {
			if err = stagedReceipt(root, head, tree); err != nil {
				return fail(1, err.Error())
			}
			emit(true)
			return 0
		}
	}
	// A local shared clone supplies real HEAD history while keeping index and
	// unstaged bytes untouched. It has no remote operation and no installed hook.
	tmp, err := os.MkdirTemp("", "code-forge-staged-")
	if err != nil {
		return fail(1, err.Error())
	}
	defer os.RemoveAll(tmp)
	snapshot := filepath.Join(tmp, "repo")
	if _, err = gitx.Run(root, "clone", "--shared", "--no-checkout", "--quiet", "--", root, snapshot); err != nil {
		return fail(1, err.Error())
	}
	if _, err = gitx.Run(snapshot, "read-tree", "--reset", "-u", tree); err != nil {
		return fail(1, err.Error())
	}
	// Index entries can be symlinks. Never follow staged config/state links
	// when preparing the isolated runtime configuration or review state.
	if err = os.RemoveAll(filepath.Join(snapshot, ".code-forge")); err != nil {
		return fail(1, err.Error())
	}
	if err = os.Remove(filepath.Join(snapshot, ".code-forge.yml")); err != nil && !os.IsNotExist(err) {
		return fail(1, err.Error())
	}
	if err = os.WriteFile(filepath.Join(snapshot, ".git/info/exclude"), []byte(".code-forge/\n"), 0600); err != nil {
		return fail(1, err.Error())
	}
	// Review-only mode must use the caller's reviewer, lens and budget config,
	// including unstaged config edits, exactly like ordinary review.
	data, err := json.Marshal(cfg)
	if err != nil {
		return fail(1, err.Error())
	}
	if err = os.WriteFile(filepath.Join(snapshot, ".code-forge.yml"), data, 0600); err != nil {
		return fail(1, err.Error())
	}
	self, err := rvfSelf()
	if err != nil {
		return fail(1, err.Error())
	}
	max := 60
	if text := p.values["max"]; text != "" {
		var parseErr error
		max, parseErr = strconv.Atoi(strings.TrimSuffix(text, "s"))
		if parseErr != nil || max <= 0 {
			return fail(2, "invalid --max")
		}
	}
	changed, err := gitx.Run(root, "diff", "--name-only", "-z", head, tree)
	if err != nil {
		return fail(1, err.Error())
	}
	files := []string{}
	for _, file := range reviewSplitNul(changed) {
		if strings.HasPrefix(file, "-") {
			return fail(2, "unsupported staged path: "+reviewQuote(file))
		}
		if file != ".code-forge.yml" && file != ".code-forge" && !strings.HasPrefix(file, ".code-forge/") {
			files = append(files, file)
		}
	}
	// Like ordinary discovered review, runtime config/state are never reviewed.
	// Their staged bytes still participate in the cache identity (the index tree).
	if len(files) == 0 {
		if err := stagedReceipt(root, head, tree); err != nil {
			return fail(1, err.Error())
		}
		emit(false)
		return 0
	}
	reviewRun := drunNewRunID()
	args := []string{"review", "--base", head, "--json", "--max", strconv.Itoa(max), "--run", reviewRun}
	args = append(append(args, "--files"), files...)
	if text, ok := p.values["intent"]; ok {
		args = append(args, "--intent", text)
	}
	if path, ok := p.values["acceptance"]; ok {
		args = append(args, "--acceptance", runResolve(cwd, path))
	}
	// The normal review manages its worker and cleanup. A second, outer bound
	// also fails closed if setup or cleanup hangs before/after its review clock.
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max)*time.Second+10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Dir = snapshot
	env := []string{}
	for _, kv := range gitx.ChildEnv() {
		if !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err = cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if stderr.Len() > 0 {
		fmt.Fprint(safeStderr, stderr.String())
	}
	if ctx.Err() != nil {
		rvfReapWorkers(os.Getenv("HOME"), snapshot, reviewRun)
		return fail(1, "timeout; commit refused")
	}
	if err != nil {
		fmt.Fprint(safeStdout, out.String())
		return fail(1, "review did not pass; commit refused")
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || !result.OK {
		return fail(1, "review returned no approval; commit refused")
	}
	// Recheck before issuing a receipt: a user/IDE can stage more bytes while
	// the model is running. An approval never covers that newer index.
	current, e := stagedIndexTree(root)
	if e != nil || current != tree || reviewCommitOf("HEAD", root) != head {
		return fail(1, "index or HEAD changed during review; retry")
	}
	if cacheEnabled {
		key := make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return fail(1, err.Error())
		}
		row, err := sign.SignRow(map[string]any{"event": "review.approved", "content_hash": tree, "source": "staged", "base": head}, key)
		if err == nil {
			err = cache.Put(fields, row, key)
		}
		if err != nil {
			return fail(1, "cannot store approved review: "+err.Error())
		}
	}
	if err = stagedReceipt(root, head, tree); err != nil {
		return fail(1, err.Error())
	}
	emit(false)
	return 0
}
