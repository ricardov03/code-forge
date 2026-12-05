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
	"github.com/ricardov03/code-forge/native/contextpack"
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
	return reviewcache.Fields{Content: tree, Hunks: config.Hash([]string{head, tree}), Lens: config.Hash(lenses), Reviewer: config.Hash(cfg), Context: config.Hash([]string{"staged-v2", head, tree, stagedContextHash(root, head, cfg)}), Acceptance: config.Hash([]string{intent, acceptance})}, nil
}

// stagedRelOK is the path boundary of a context file name: relative, one
// line, never above the repository.
func stagedRelOK(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsAny(rel, "\x00\n\r") {
		return false
	}
	for _, segment := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		if segment == ".." {
			return false
		}
	}
	return true
}

// stagedTreeBlob returns rel's bytes in treeish (a commit or tree) when it is
// a regular file there (B1209). A symlink, submodule or folder is not, and
// nothing is when treeish is empty (no HEAD yet).
func stagedTreeBlob(root, treeish, rel string) ([]byte, bool) {
	if treeish == "" || !stagedRelOK(rel) {
		return nil, false
	}
	rel = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
	env := append(gitx.ChildEnv(), "GIT_LITERAL_PATHSPECS=1")
	out, err := gitx.WithEnv(root, env, "ls-tree", "-z", "--full-tree", treeish, "--", rel)
	if err != nil {
		return nil, false
	}
	for _, record := range strings.Split(out, "\x00") {
		meta, path, found := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !found || path != rel || len(fields) != 3 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		data, err := gitx.Run(root, "cat-file", "blob", fields[2])
		if err != nil {
			return nil, false
		}
		return []byte(data), true
	}
	return nil, false
}

// stagedContextBytes is the copy of one context file that judges a staged
// commit (B1209): HEAD's when HEAD tracks it, so a commit cannot relax the
// rules that review it; else the main tree's (B1196: git-ignored or untracked
// rules files, and every file before the first commit).
func stagedContextBytes(root, head, rel string) ([]byte, bool) {
	if data, ok := stagedTreeBlob(root, head, rel); ok {
		return data, true
	}
	return stagedContextSource(root, rel)
}

// stagedConfig loads the configuration that judges a staged commit (B1209):
// HEAD's committed .code-forge.yml, so staged or unstaged edits cannot relax
// the review of the commit that holds them. With no HEAD yet, no committed
// copy, or a committed copy that does not load, the working tree's copy is
// used; each case returns a note, as does any config or context file that
// differs from HEAD.
func stagedConfig(root, head, tree string) (map[string]any, []string, error) {
	if head == "" {
		cfg, err := config.Load(root)
		return cfg, []string{"note: no HEAD yet (first commit); .code-forge.yml and context files are read from the working tree"}, err
	}
	committed, ok := stagedTreeBlob(root, head, config.Filename)
	if !ok {
		cfg, err := config.Load(root)
		return cfg, []string{"note: .code-forge.yml is not in HEAD; this commit is judged by the working-tree copy. Commit it: from then on a config edit takes effect after it is committed"}, err
	}
	cfg, err := config.LoadText(string(committed), filepath.Join(root, config.Filename))
	if err != nil {
		cfg, err = config.Load(root)
		return cfg, []string{"note: HEAD's .code-forge.yml does not load; this commit is judged by the working-tree copy"}, err
	}
	notes := []string{}
	staged, inIndex := stagedTreeBlob(root, tree, config.Filename)
	working, readErr := os.ReadFile(filepath.Join(root, config.Filename))
	if !inIndex || !bytes.Equal(staged, committed) || readErr != nil || !bytes.Equal(working, committed) {
		notes = append(notes, "note: .code-forge.yml differs from HEAD; this commit is judged by HEAD's copy, the change takes effect after it is committed")
	}
	for _, rel := range stagedContextFiles(root, cfg) {
		headCopy, ok := stagedTreeBlob(root, head, rel)
		if !ok {
			continue
		}
		staged, inIndex := stagedTreeBlob(root, tree, rel)
		working, inTree := stagedContextSource(root, rel)
		if !inIndex || !bytes.Equal(staged, headCopy) || !inTree || !bytes.Equal(working, headCopy) {
			notes = append(notes, "note: "+rel+" differs from HEAD; this commit is judged by HEAD's copy, the change takes effect after it is committed")
		}
	}
	return cfg, notes, nil
}

// stagedContextSource reads one context.rules / context.lessons file from the
// main tree (B1196): a regular file inside the repository, never a final
// symlink, never through a folder that leads outside (B1221: the same
// boundary the block worktree's fallback keeps).
func stagedContextSource(root, rel string) ([]byte, bool) {
	if !stagedRelOK(rel) {
		return nil, false
	}
	data, problem := contextpack.WorkingTreeFile(root, rel)
	return data, problem == ""
}

// stagedContextProblem is the first context file HEAD does not track whose
// working-tree copy cannot be used for a reason other than a missing file
// (B1221: a `.claude` symlink to a folder outside the repository): the
// refusal and its fix line. A missing file is left to the review, which
// names it.
func stagedContextProblem(root, head string, cfg map[string]any) (string, string) {
	sources, err := contextpack.ReviewSources(root, cfg)
	if err != nil {
		return "", ""
	}
	for _, s := range sources {
		if _, tracked := stagedTreeBlob(root, head, s.Rel); tracked {
			continue
		}
		if _, problem := contextpack.WorkingTreeFile(root, s.Rel); problem != "" && problem != contextpack.ProblemMissing {
			return contextpack.SourceRefusal(s.Key, s.Rel, problem), contextpack.SourceFix(problem)
		}
	}
	return "", ""
}

// stagedContextFiles is the context file list; a bad context value lists
// nothing here and is refused by the review itself.
func stagedContextFiles(root string, cfg map[string]any) []string {
	files, err := contextpack.ReviewSourceFiles(root, cfg)
	if err != nil {
		return nil
	}
	return files
}

// stagedContextHash is the cache identity of the context files that judge
// the commit (B1196, B1209): a rules or lessons edit, even of a git-ignored
// file, invalidates a cached staged approval.
func stagedContextHash(root, head string, cfg map[string]any) string {
	parts := []string{}
	for _, rel := range stagedContextFiles(root, cfg) {
		if data, ok := stagedContextBytes(root, head, rel); ok {
			parts = append(parts, rel, config.Hash(string(data)))
		} else {
			parts = append(parts, rel, "absent")
		}
	}
	return config.Hash(parts)
}

// stagedCopyContext puts the context files that judge the commit where the
// review reads them. HEAD's copy of a tracked file goes to the snapshot's
// contextpack.JudgeDir (B1209, B1228): the digest is HEAD's rules, so a
// commit cannot edit or delete the rules that review it, while the snapshot
// keeps the staged copy and the file's own change is reviewed like any
// other staged file. A file HEAD does not track comes from the main tree
// when the index does not hold it (git-ignored or untracked, B1196); a
// staged new file is read as staged. A staged non-directory on the path is
// never followed.
func stagedCopyContext(root, snapshot, head string, cfg map[string]any) error {
	for _, rel := range stagedContextFiles(root, cfg) {
		if data, fromHead := stagedTreeBlob(root, head, rel); fromHead {
			// .code-forge/ was removed from the snapshot: nothing staged is on this path.
			judge := filepath.Join(snapshot, filepath.FromSlash(contextpack.JudgeDir), filepath.FromSlash(filepath.Clean(rel)))
			if err := os.MkdirAll(filepath.Dir(judge), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(judge, data, 0644); err != nil {
				return err
			}
			continue
		}
		data, ok := stagedContextSource(root, rel)
		if !ok {
			continue
		}
		dest := filepath.Join(snapshot, filepath.FromSlash(rel))
		if _, err := os.Lstat(dest); err == nil || !os.IsNotExist(err) {
			continue
		}
		parts := strings.Split(filepath.ToSlash(filepath.Dir(filepath.Clean(rel))), "/")
		cur, safe := snapshot, true
		for _, part := range parts {
			if part == "." || part == "" {
				continue
			}
			cur = filepath.Join(cur, part)
			st, err := os.Lstat(cur)
			if os.IsNotExist(err) {
				if err = os.Mkdir(cur, 0755); err != nil {
					return err
				}
				continue
			}
			if err != nil || !st.IsDir() {
				safe = false
				break
			}
		}
		if !safe {
			continue
		}
		if err := os.WriteFile(dest, data, 0644); err != nil {
			return err
		}
	}
	return nil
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
	// B1209: HEAD's config and rules judge the commit, never staged or
	// unstaged edits of them.
	cfg, notes, err := stagedConfig(root, head, tree)
	for _, note := range notes {
		fmt.Fprintln(safeStderr, "review --staged: "+note)
	}
	if err != nil {
		return fail(2, err.Error())
	}
	if why, fix := stagedContextProblem(root, head, cfg); why != "" {
		fail(2, why)
		if fix != "" {
			fail(2, fix)
		}
		return fail(2, "commit refused")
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
	if err = stagedCopyContext(root, snapshot, head, cfg); err != nil {
		return fail(1, "cannot copy context files: "+err.Error())
	}
	// Review-only mode uses the reviewer, lens and budget config that judges
	// the commit: HEAD's committed copy (B1209), never staged or unstaged edits.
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
