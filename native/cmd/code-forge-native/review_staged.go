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
	"sync"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/cpuguard"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/worker"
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
func stagedReceipt(root, head, tree string, proven ...string) error {
	dir, err := hookAuditDir(root)
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "passed")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, config.Hash([]string{head, tree})), []byte(strings.Join(append([]string{"reviewed"}, proven...), "\n")+"\n"), 0600) // B1235: one line per proven skip
}

// stagedSignedReceipt writes the signed receipt (B1240) that the run start
// audit trusts. A failure is a note: the review passed, and the audit lists a
// commit without a signed receipt.
func stagedSignedReceipt(root, head, tree string, via map[string]string, fallback string) {
	if err := hookReceiptWrite(root, head, tree, via, fallback); err != nil {
		fmt.Fprintln(safeStderr, "review --staged: note: signed receipt not written: "+err.Error())
	}
}
func stagedCacheFields(root, head, tree string, cfg map[string]any, p cliParsed) (reviewcache.Fields, error) {
	lens, err := review.ProofLensHash() // B1235: one lens hash with the block review's approval context
	if err != nil {
		return reviewcache.Fields{}, err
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
	return reviewcache.Fields{Content: tree, Hunks: config.Hash([]string{head, tree}), Lens: lens, Reviewer: config.Hash(cfg), Context: config.Hash([]string{"staged-v2", head, tree, stagedContextHash(root, head, cfg)}), Acceptance: review.ProofAcceptance(intent, acceptance)}, nil
}

// stagedRelOK is the path boundary of a context file name: relative, one
// line, never above the repository.
func stagedRelOK(rel string) bool { return review.RelOK(rel) } // B1235: shared with the block review

// stagedTreeBlob returns rel's bytes in treeish (a commit or tree) when it is
// a regular file there (B1209). A symlink, submodule or folder is not, and
// nothing is when treeish is empty (no HEAD yet).
func stagedTreeBlob(root, treeish, rel string) ([]byte, bool) {
	return review.TreeBlob(root, treeish, rel) // B1235: shared with the block review
}

// stagedContextBytes is the copy of one context file that judges a staged
// commit (B1209): HEAD's when HEAD tracks it, so a commit cannot relax the
// rules that review it; else the main tree's (B1196: git-ignored or untracked
// rules files, and every file before the first commit).
func stagedContextBytes(root, head, rel string) ([]byte, bool) {
	return review.ContextFileBytes(root, head, rel) // B1235: shared with the block review
}

// stagedConfig loads the configuration that judges a staged commit (B1209):
// HEAD's committed .code-forge.yml, so staged or unstaged edits cannot relax
// the review of the commit that holds them. With no HEAD yet, no committed
// copy, or a committed copy that does not load, the working tree's copy is
// used; each case returns a note, as does any config or context file that
// differs from HEAD.
func stagedConfig(root, head, tree string) (map[string]any, []string, error) {
	cfg, source, err := review.ProofConfig(root, head) // B1235: the block review loads the same copy
	if err == nil {
		cpuguard.Apply(cfg)
	} // this is the staged review's active config
	switch source {
	case review.ConfigNoHead:
		return cfg, []string{"note: no HEAD yet (first commit); .code-forge.yml and context files are read from the working tree"}, err
	case review.ConfigNotInHead:
		return cfg, []string{"note: .code-forge.yml is not in HEAD; this commit is judged by the working-tree copy. Commit it: from then on a config edit takes effect after it is committed"}, err
	case review.ConfigHeadNotLoaded:
		return cfg, []string{"note: HEAD's .code-forge.yml does not load; this commit is judged by the working-tree copy"}, err
	}
	committed, _ := stagedTreeBlob(root, head, config.Filename)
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
		working, inTree := review.WorkingContextFile(root, rel) // a tracked file: this tree's copy, never the B1379 folder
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
	return review.WorkingContextFile(stagedContextRoot(root), rel) // B1235: shared with the block review
}

// stagedContextRootEnv names the user's folder to a `review --staged` that
// hookPushReview runs in a throwaway worktree (B1379): the pre-push review
// and the background commit review of a linked worktree. A context file
// HEAD does not track (git-ignored or untracked) is read from that folder's
// working copy, as `review --staged` run there reads it.
const stagedContextRootEnv = "CODE_FORGE_STAGED_CONTEXT_ROOT"

var stagedContextRoots sync.Map // root + "\x00" + env value -> folder

// stagedContextRoot is the folder whose working copy holds the context files
// HEAD does not track: the folder stagedContextRootEnv names when it is the
// top of a worktree of root's repository (the same git common dir), else
// root. Any other value is ignored, so it never reads outside the
// repository's own worktrees; WorkingTreeFile keeps the file boundary there.
func stagedContextRoot(root string) string {
	want := os.Getenv(stagedContextRootEnv)
	if want == "" {
		return root
	}
	key := root + "\x00" + want
	if got, ok := stagedContextRoots.Load(key); ok {
		return got.(string)
	}
	got := root
	if dir, ok := stagedSameRepoWorktree(root, want); ok {
		got = dir
	}
	stagedContextRoots.Store(key, got)
	return got
}

// stagedSameRepoWorktree is want's physical path when want is an absolute
// path naming the top of a worktree whose git common dir is root's.
func stagedSameRepoWorktree(root, want string) (string, bool) {
	if !filepath.IsAbs(want) {
		return "", false
	}
	dir, err := filepath.EvalSymlinks(want)
	if err != nil {
		return "", false
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", false
	}
	if top, err := gitx.RepoTop(dir); err != nil || top != dir {
		return "", false
	}
	mine, errMine := refguard.CommonDir(root)
	theirs, errTheirs := refguard.CommonDir(dir)
	if errMine != nil || errTheirs != nil {
		return "", false
	}
	mine, errMine = filepath.EvalSymlinks(mine)
	theirs, errTheirs = filepath.EvalSymlinks(theirs)
	if errMine != nil || errTheirs != nil || mine != theirs {
		return "", false
	}
	return dir, true
}

// stagedContextProblem is the first context file HEAD does not track whose
// working-tree copy cannot be used for a reason other than a missing file
// (B1221: a `.claude` symlink to a folder outside the repository): the
// refusal and its fix line. A missing file is left to the review, which
// names it.
func stagedContextProblem(root, head string, cfg map[string]any) (string, string) {
	source := stagedContextRoot(root) // B1379: the user's folder in a hookPushReview child
	sources, err := contextpack.ReviewSources(root, cfg)
	if err != nil {
		return "", ""
	}
	for _, s := range sources {
		if _, tracked := stagedTreeBlob(root, head, s.Rel); tracked {
			continue
		}
		if _, problem := contextpack.WorkingTreeFile(source, s.Rel); problem != "" && problem != contextpack.ProblemMissing {
			return contextpack.SourceRefusal(s.Key, s.Rel, problem), contextpack.SourceFix(problem)
		}
	}
	return "", ""
}

// stagedContextFiles is the context file list; a bad context value lists
// nothing here and is refused by the review itself.
func stagedContextFiles(root string, cfg map[string]any) []string {
	return review.ContextFiles(root, cfg) // B1235: shared with the block review
}

// stagedContextHash is the cache identity of the context files that judge
// the commit (B1196, B1209): a rules or lessons edit, even of a git-ignored
// file, invalidates a cached staged approval.
func stagedContextHash(root, head string, cfg map[string]any) string {
	return review.ProofRules(stagedContextRoot(root), head, cfg) // B1235: shared with the block review; B1379: same key in a hookPushReview child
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
		if _, err := stagedPlace(snapshot, rel, data); err != nil {
			return err
		}
	}
	return nil
}

// stagedPlace writes data at rel inside snapshot when nothing is there yet,
// creating missing folders but never following a symlink or a non-directory
// the snapshot holds. placed false: rel was skipped.
func stagedPlace(snapshot, rel string, data []byte) (bool, error) {
	dest := filepath.Join(snapshot, filepath.FromSlash(rel))
	if _, err := os.Lstat(dest); err == nil || !os.IsNotExist(err) {
		return false, nil
	}
	parts := strings.Split(filepath.ToSlash(filepath.Dir(filepath.Clean(rel))), "/")
	cur := snapshot
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			if err = os.Mkdir(cur, 0755); err != nil {
				return false, err
			}
			continue
		}
		if err != nil || !st.IsDir() {
			return false, nil
		}
	}
	if err := os.WriteFile(dest, data, 0644); err != nil {
		return false, err
	}
	return true, nil
}

// stagedCopyReadableIgnored copies the git-ignored files that match HEAD's
// context.readable_ignored (B1380) from the user's folder (stagedContextRoot,
// B1379) into snapshot, so the review child can attach them when the
// reviewer asks. Secret-like paths, symlinks and paths leading outside the
// repository are never copied (contextpack.ReadableIgnoredFiles). The
// returned exclude text keeps each copied file ignored in the snapshot.
func stagedCopyReadableIgnored(root, snapshot string, cfg map[string]any) (string, error) {
	globs := contextpack.ReadableIgnoredGlobs(cfg)
	if len(globs) == 0 {
		return "", nil
	}
	var exclude strings.Builder
	for _, f := range contextpack.ReadableIgnoredFiles(globs, stagedContextRoot(root)) {
		placed, err := stagedPlace(snapshot, f.Rel, f.Data)
		if err != nil {
			return "", err
		}
		if placed {
			exclude.WriteString(stagedExcludeLine(f.Rel) + "\n")
		}
	}
	return exclude.String(), nil
}

// stagedExcludeLine is an info/exclude pattern that matches rel only.
func stagedExcludeLine(rel string) string {
	var b strings.Builder
	b.WriteByte('/')
	for _, r := range rel {
		if strings.ContainsRune("\\*?[ !#", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func stagedSnapshot(ctx context.Context, root, snapshot, tree string) error {
	if _, err := gitx.RunContext(ctx, root, "clone", "--shared", "--no-checkout", "--quiet", "--", root, snapshot); err != nil {
		return err
	}
	_, err := gitx.RunContext(ctx, snapshot, "read-tree", "--reset", "-u", tree)
	return err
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
	max := 60
	if text := p.values["max"]; text != "" {
		var parseErr error
		max, parseErr = strconv.Atoi(strings.TrimSuffix(text, "s"))
		if parseErr != nil || max <= 0 {
			return fail(2, "invalid --max")
		}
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
		stagedSignedReceipt(root, head, tree, nil, "reviewed") // B1240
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
	// B1239/B1381: after a skip audit escape the files it turned off (all
	// for a critical escape) are reviewed: no per-file cache, no generator
	// or proven-file skip; no whole-index cache while one of them is staged.
	proofLedger := stagedLoadProofLedger(root, cfg)
	skipsOff := stagedSkipSwitchWithLedger(root, proofLedger)
	if skipsOff.All {
		cacheEnabled = false
	}
	wholeIndex := cacheEnabled
	if wholeIndex && len(skipsOff.Files) > 0 {
		staged, err := gitx.Run(root, "diff", "--name-only", "-z", head, tree)
		wholeIndex = err == nil && !skipsOff.touches(reviewSplitNul(staged))
	}
	var proven []stagedProofSkip // B1235: files skipped by a signed ledger proof
	var result struct {
		OK      bool                `json:"ok"`
		Files   json.RawMessage     `json:"files"`
		Skipped []map[string]string `json:"skipped"`
		Totals  json.RawMessage     `json:"totals"`
	}
	emit := func(cached bool) {
		if p.booleans["json"] {
			source := "review"
			if cached {
				source = "cache"
			}
			text := stagedProofJSON(source, proven)
			if !cached && len(result.Skipped) > 0 {
				// Keep the staged/proven summary and expose exclusions from
				// the completed review, outside its files and totals.
				var summary map[string]any
				_ = json.Unmarshal([]byte(text), &summary)
				summary["files"], summary["skipped"], summary["totals"] = result.Files, result.Skipped, result.Totals
				data, _ := json.Marshal(summary)
				text = string(data)
			}
			fmt.Fprintln(safeStdout, text)
		} else if cached {
			fmt.Fprintln(safeStdout, "staged review approved (cache; no model calls)")
		} else {
			fmt.Fprintln(safeStdout, "staged review approved")
		}
		if note := stagedProofNote(proven); note != "" && !p.booleans["json"] {
			fmt.Fprintln(safeStdout, note)
		}
	}
	if wholeIndex {
		if _, ok := cache.Get(fields); ok {
			if err = stagedReceipt(root, head, tree); err != nil {
				return fail(1, err.Error())
			}
			stagedSignedReceipt(root, head, tree, nil, "cache") // B1240: the whole index passed before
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
	if err = worker.MarkTemp(tmp); err != nil {
		return fail(1, err.Error())
	}
	snapshot := filepath.Join(tmp, "repo")
	snapshotCtx, snapshotCancel := context.WithTimeout(context.Background(), time.Duration(max)*time.Second)
	err = stagedSnapshot(snapshotCtx, root, snapshot, tree)
	snapshotCancel()
	if err != nil {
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
	if err = stagedCopyContext(root, snapshot, head, cfg); err != nil {
		return fail(1, "cannot copy context files: "+err.Error())
	}
	readable, err := stagedCopyReadableIgnored(root, snapshot, cfg)
	if err != nil {
		return fail(1, "cannot copy context files: "+err.Error())
	}
	if err = os.WriteFile(filepath.Join(snapshot, ".git/info/exclude"), []byte(".code-forge/\n"+readable), 0600); err != nil {
		return fail(1, err.Error())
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
	listed := files
	if files, err = stagedGenerated(root, tree, cfg, files, max); err != nil { // B1236: generator check
		return fail(1, err.Error())
	}
	files = skipsOff.restore(listed, files) // B1239: a hand edit is still refused, an equal file whose skips are off is reviewed
	via := map[string]string{}              // B1240: how each skipped file passed, for the signed receipt
	stagedViaDropped(via, listed, files, "generated")
	// Like ordinary discovered review, runtime config/state are never reviewed.
	// Their staged bytes still participate in the cache identity (the index tree).
	if files, proven, err = stagedProvenWithLedger(root, head, tree, cfg, fields, files, proofLedger); err != nil { // B1235: signed proof for these bytes in this review context
		fail(1, err.Error()) // C2: an unreadable ledger refuses before any reviewer runs
		return fail(1, "commit refused")
	}
	// B1234: drop files whose per-file pass is cached in the git common dir.
	for file, how := range hookReceiptVia(proven) {
		via[file] = how
	}
	listed = files
	fileCache, rest := stagedFileCacheSkip(root, head, tree, cfg, p, cacheEnabled, skipsOff.on(files))
	files = skipsOff.restore(listed, rest) // B1381: no per-file cache for a file whose skips are off
	stagedViaDropped(via, listed, files, "cache")
	if len(files) == 0 {
		if err := stagedReceipt(root, head, tree, stagedProofReceipt(proven)...); err != nil {
			return fail(1, err.Error())
		}
		stagedSignedReceipt(root, head, tree, via, "reviewed")
		emit(fileCache.hits > 0)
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
		if !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") && !strings.HasPrefix(kv, stagedContextRootEnv+"=") { // B1379: only this review reads it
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
	// B1369: review prints its final file outcomes before cleanup. Preserve
	// explicit approvals before any failure/timeout return, including SIGTERM
	// during cleanup. These keys cover the captured snapshot, never a newer
	// index; a malformed or missing summary proves nothing.
	resultErr := json.Unmarshal(out.Bytes(), &result)
	if resultErr == nil {
		fileCache.storeApproved(result.Files, files)
	}
	if ctx.Err() != nil {
		rvfReapWorkers(os.Getenv("HOME"), snapshot, reviewRun)
		return fail(1, "timeout; commit refused")
	}
	if err != nil {
		fmt.Fprint(safeStdout, out.String())
		return fail(1, "review did not pass; commit refused")
	}
	if resultErr != nil || !result.OK {
		return fail(1, "review returned no approval; commit refused")
	}
	// Recheck before issuing a receipt: a user/IDE can stage more bytes while
	// the model is running. An approval never covers that newer index.
	current, e := stagedIndexTree(root)
	if e != nil || current != tree || reviewCommitOf("HEAD", root) != head {
		return fail(1, "index or HEAD changed during review; retry")
	}
	if cacheEnabled && len(proven) == 0 { // B1235: a cache hit would drop the receipt's proof lines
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
	if err = stagedReceipt(root, head, tree, stagedProofReceipt(proven)...); err != nil {
		return fail(1, err.Error())
	}
	stagedSignedReceipt(root, head, tree, via, "reviewed")
	emit(false)
	return 0
}

// stagedViaDropped names how the files in before but not in after passed.
func stagedViaDropped(via map[string]string, before, after []string, how string) {
	kept := map[string]bool{}
	for _, file := range after {
		kept[file] = true
	}
	for _, file := range before {
		if !kept[file] {
			via[file] = how
		}
	}
}
