package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/childreg"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/proof"
)

// B462: `proof export` builds the measurement export in Go, as
// src/proof/export.mjs buildExport and src/cli/proof.mjs exportAndRecord:
// git archive + tar, export-ignore restoration from a temporary index, the
// copy_untracked files, the block's owned files at current content and the
// link_dirs (a Composer vendor dir is copied and its main-tree links
// retargeted), then the signed `proof` row (step export).

var proofDefaultLinkDirs = []string{"vendor", "node_modules"}
var proofDefaultCopyUntracked = []string{".env", ".env.testing"}

const proofGitTimeout = 120 * time.Second

// errProofHandover marks a case Go does not word as Node does.
var errProofHandover = errors.New("proof: hand over")

// proofGit runs git with every GIT_* variable stripped plus extra, as
// export.mjs git(). A non-zero exit is Node's `git <verb> failed (exit N)`.
func proofGit(cwd string, extra []string, input string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = cwd, append(gitx.ChildEnv(), extra...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	var stdout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, io.Discard
	timer := time.AfterFunc(proofGitTimeout, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	err := childreg.Run(cmd)
	timer.Stop()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() >= 0 {
			return "", &proofError{"git-failed", fmt.Sprintf("git %s failed (exit %d)", args[0], exit.ExitCode())}
		}
		return "", errProofHandover
	}
	return stdout.String(), nil
}

// proofExportRel is export.mjs assertRelPath.
func proofExportRel(p, key string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return &proofError{"bad-path", key + ": every entry must be a repo-relative POSIX path"}
	}
	for _, s := range strings.Split(p, "/") {
		if s == "" || s == "." || s == ".." {
			return &proofError{"bad-path", key + `: no ".", ".." or empty segments`}
		}
	}
	return nil
}

// proofStrings is a config list of strings; anything else is not ported.
func proofStrings(value any, fallback []string) ([]string, bool) {
	if value == nil {
		return fallback, true
	}
	list, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, len(list))
	for i, item := range list {
		if out[i], ok = item.(string); !ok {
			return nil, false
		}
	}
	return out, true
}

type proofExported struct {
	dir, base                                        string
	restored, untracked, owned, removed, linked, cps []string
	siblings, siblingFiles                           []string // B1242
}

// proofSibling is another open block of the run, without a worktree, whose
// changed files may sit in a file the proving block shares with it (B1242).
type proofSibling struct {
	id    string
	owned []any
	kinds ledger.Object
}

// proofOpenSiblings lists the run's other open blocks that work in the main
// checkout. A block with a worktree, or with an owned list that is not text,
// changes nothing in this checkout and is left out.
func proofOpenSiblings(record ledger.Object, blockID string) []proofSibling {
	var out []proofSibling
	for _, field := range proofBlocks(record) {
		block, ok := field.Value.(ledger.Object)
		if !ok || field.Key == blockID || block.Get("status") != "open" || block.Get("worktree") != nil {
			continue
		}
		list, ok := block.Get("owned_files").([]any)
		if !ok {
			continue
		}
		texts := true
		for _, entry := range list {
			if _, ok := entry.(string); !ok {
				texts = false
			}
		}
		kinds, okKinds := block.Get("owned_kinds").(ledger.Object)
		if !texts || !okKinds && block.Get("owned_kinds") != nil {
			continue
		}
		out = append(out, proofSibling{id: field.Key, owned: list, kinds: kinds})
	}
	return out
}

// proofExportFields adds the B1242 sibling fields to an export row or result
// only when a sibling was carried, so the plain case keeps its bytes.
func proofExportFields(fields ledger.Object, exp *proofExported, files bool) ledger.Object {
	if len(exp.siblings) == 0 {
		return fields
	}
	fields = append(fields, ledger.Field{Key: "siblings", Value: proofList(exp.siblings)})
	if files {
		fields = append(fields, ledger.Field{Key: "sibling_files", Value: proofList(exp.siblingFiles)})
	}
	return fields
}

func proofList(items []string) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

// proofExport serves `proof export <block>` (no --remove) for an open block.
func proofExport(home, runID, blockID string, record ledger.Object) (*proofOutcome, handoverReason) {
	const sub = "export"
	workspace, _ := record.Get("workspace").(string)
	block := proofBlock(record, blockID)
	cfg, refusal, handover := proofConfigAt(workspace)
	if handover != 0 {
		return nil, handover
	}
	if refusal != "" {
		return proofRefuse(sub, refusal, 1), 0
	}
	dir, tree := workspace, ""
	base := block.Get("base_sha")
	wt, err := proof.BlockTree(workspace, block)
	if err != nil {
		var gitErr *gitx.CommandError
		if errors.As(err, &gitErr) {
			return nil, hProofRun
		}
		return proofRefuse(sub, fmt.Sprintf("block %s of run %s: %s; no proof was run", blockID, runID, err.Error()), 1), 0
	}
	if wt != nil {
		dir, tree = wt.Workspace, wt.Path
		base = jsObject(block.Get("worktree"))["base_sha"]
		if object, ok := block.Get("worktree").(ledger.Object); ok {
			base = object.Get("base_sha")
		}
	}
	exportCfg := jsObject(jsObject(cfg["proof"])["export"])
	if tree == "" && jsObject(cfg["proof"])["isolation"] == "lock" {
		return proofRefuse(sub, "proof.isolation is lock — use proof lock instead of an export", 1), 0
	}
	linkDirs, okLink := proofStrings(exportCfg["link_dirs"], proofDefaultLinkDirs)
	copyUntracked, okCopy := proofStrings(exportCfg["copy_untracked"], proofDefaultCopyUntracked)
	if !okLink || !okCopy {
		return nil, hProofRun
	}
	exportRoot := ""
	if tree != "" {
		exportDir, err := proofExportDir(workspace, blockID)
		if err != nil {
			return proofFail(sub, err)
		}
		exportRoot = filepath.Dir(exportDir)
	}
	var siblings []proofSibling
	if tree == "" {
		siblings = proofOpenSiblings(record, blockID)
	}
	exp, err := proofBuildExportWith(dir, blockID, base, block.Get("owned_files"), block.Get("owned_kinds"), linkDirs, copyUntracked, exportRoot, siblings)
	if err != nil {
		return proofFail(sub, err)
	}
	fields := ledger.Object{{Key: "step", Value: "export"}, {Key: "base_sha", Value: exp.base}, {Key: "restored", Value: proofList(exp.restored)}, {Key: "untracked", Value: proofList(exp.untracked)}}
	fields = proofExportFields(fields, exp, true)
	if tree != "" {
		fields = append(fields, ledger.Field{Key: "worktree", Value: tree})
	}
	if err := proofRecord(home, runID, blockID, "export", fields); err != nil {
		return proofFail(sub, err)
	}
	return &proofOutcome{stdout: proofJSON(proofExportFields(ledger.Object{
		{Key: "dir", Value: exp.dir}, {Key: "base", Value: exp.base}, {Key: "restored", Value: proofList(exp.restored)},
		{Key: "untracked", Value: proofList(exp.untracked)}, {Key: "owned", Value: proofList(exp.owned)}, {Key: "removed", Value: proofList(exp.removed)},
		{Key: "linked", Value: proofList(exp.linked)}, {Key: "copied", Value: proofList(exp.cps)},
	}, exp, true))}, 0
}

func proofLstat(p string) fs.FileInfo {
	info, err := os.Lstat(p)
	if err != nil {
		return nil
	}
	return info
}

// proofBuildExport is buildExport. Errors are *proofError (Node's refusal
// text) or anything else, which hands the call over.
func proofBuildExport(cwdGiven, blockID string, baseValue, ownedValue, kindsValue any, linkDirs, copyUntracked []string, exportRoot string) (*proofExported, error) {
	return proofBuildExportWith(cwdGiven, blockID, baseValue, ownedValue, kindsValue, linkDirs, copyUntracked, exportRoot, nil)
}

// proofBuildExportWith is proofBuildExport plus the run's open sibling blocks
// (B1242): a sibling that shares an owned file with the proving block (or
// with a sibling that does) has its changed files copied at current content
// too, so a shared file that calls into a sibling's new or changed file
// builds as it does in the checkout. No git call is added: the sibling files
// are read from the listing step (d) already makes.
func proofBuildExportWith(cwdGiven, blockID string, baseValue, ownedValue, kindsValue any, linkDirs, copyUntracked []string, exportRoot string, siblings []proofSibling) (*proofExported, error) {
	if !filepath.IsAbs(cwdGiven) {
		return nil, &proofError{"bad-path", "buildExport: cwd must be an absolute path"}
	}
	cwd, err := filepath.EvalSymlinks(cwdGiven)
	if err != nil {
		return nil, err
	}
	dir, err := proofExportDir(cwd, blockID)
	if err != nil {
		return nil, err
	}
	if exportRoot != "" {
		dir = filepath.Join(exportRoot, blockID)
	}
	ownedList, ok := ownedValue.([]any)
	if !ok {
		return nil, &proofError{"bad-owned", "buildExport: owned must be an array"}
	}
	for _, entry := range ownedList {
		if _, ok := entry.(string); !ok {
			return nil, errProofHandover
		}
	}
	kinds, ok := kindsValue.(ledger.Object)
	if kindsValue == nil {
		kinds, ok = ledger.Object{}, true
	}
	if !ok {
		return nil, errProofHandover
	}
	for _, p := range linkDirs {
		if err := proofExportRel(p, "proof.export.link_dirs"); err != nil {
			return nil, err
		}
	}
	for _, p := range copyUntracked {
		if err := proofExportRel(p, "proof.export.copy_untracked"); err != nil {
			return nil, err
		}
		if p == ".code-forge" || strings.HasPrefix(p, ".code-forge/") {
			return nil, &proofError{"bad-path", "proof.export.copy_untracked: nothing under .code-forge/ is ever exported"}
		}
	}
	// B828: the export holds copies of .env and the like; it is never
	// built where git would see it.
	if err := proofExportIgnored(dir); err != nil {
		return nil, err
	}
	baseRef := "undefined"
	if baseValue != nil {
		if baseRef, ok = baseValue.(string); !ok {
			return nil, errProofHandover
		}
	}
	if strings.HasPrefix(baseRef, "-") {
		return nil, errProofHandover
	}
	resolved, err := proofGit(cwd, nil, "", "rev-parse", baseRef+"^{commit}")
	if err != nil {
		var pe *proofError
		if errors.As(err, &pe) {
			return nil, &proofError{"bad-ref", "buildExport: the base is not a commit in this repository"}
		}
		return nil, err
	}
	base := strings.TrimSpace(resolved)

	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return nil, err
	}
	scratchBase := os.TempDir()
	if root := os.Getenv("CODE_FORGE_TMP_ROOT"); filepath.IsAbs(root) {
		scratchBase = root
	}
	if err := os.MkdirAll(scratchBase, 0o700); err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp(scratchBase, "export-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)

	listing, err := proofGit(cwd, nil, "", "ls-tree", "-r", "-t", "-z", "--full-tree", base)
	if err != nil {
		return nil, err
	}
	type treeEntry struct{ kind, path string }
	entries := []treeEntry{}
	baseBlobs := map[string]bool{}
	for _, line := range strings.Split(listing, "\x00") {
		if line == "" {
			continue
		}
		tab := strings.IndexByte(line, '\t')
		head := strings.Split(line[:tab], " ")
		entry := treeEntry{kind: head[1], path: line[tab+1:]}
		entries = append(entries, entry)
		if entry.kind == "blob" {
			baseBlobs[entry.path] = true
		}
	}

	// (a) + (c)
	untracked := []string{}
	addArgs := []string{}
	for _, rel := range copyUntracked {
		if baseBlobs[rel] {
			continue
		}
		if info := proofLstat(filepath.Join(cwd, rel)); info == nil || !info.Mode().IsRegular() {
			continue
		}
		parent := path.Dir(rel)
		prefix := ""
		if parent != "." {
			prefix = parent + "/"
		}
		addArgs = append(addArgs, "--prefix="+prefix, "--add-file="+filepath.Join(cwd, rel))
		untracked = append(untracked, rel)
	}
	tar := filepath.Join(scratch, "base.tar")
	archive := append(append([]string{"archive", "--format=tar", "-o", tar}, addArgs...), "--prefix=", base)
	if _, err := proofGit(cwd, nil, "", archive...); err != nil {
		return nil, err
	}
	extract := exec.Command("tar", "-xf", tar, "-C", dir)
	extract.Stdout, extract.Stderr = io.Discard, io.Discard
	if err := childreg.Run(extract); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() >= 0 {
			return nil, &proofError{"tar-failed", fmt.Sprintf("tar -x failed (exit %d)", exit.ExitCode())}
		}
		return nil, err
	}

	// (b) export-ignore restoration.
	restored := []string{}
	relevant := []treeEntry{}
	for _, e := range entries {
		if e.kind == "tree" || e.kind == "blob" {
			relevant = append(relevant, e)
		}
	}
	if len(relevant) > 0 {
		names := make([]string, len(relevant))
		for i, e := range relevant {
			names[i] = e.path
			if e.kind == "tree" {
				names[i] += "/"
			}
		}
		out, err := proofGit(cwd, nil, strings.Join(names, "\x00")+"\x00", "check-attr", "--source="+base, "-z", "--stdin", "export-ignore")
		if err != nil {
			return nil, err
		}
		fields := strings.Split(out, "\x00")
		ignored := map[string]bool{}
		for i := 0; i+2 < len(fields); i += 3 {
			if fields[i+2] == "set" {
				ignored[strings.TrimSuffix(fields[i], "/")] = true
			}
		}
		for _, e := range relevant {
			if e.kind != "blob" {
				continue
			}
			segments := strings.Split(e.path, "/")
			for n := 1; n <= len(segments); n++ {
				if ignored[strings.Join(segments[:n], "/")] {
					restored = append(restored, e.path)
					break
				}
			}
		}
	}
	if len(restored) > 0 {
		env := []string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}
		if _, err := proofGit(cwd, env, "", "read-tree", base); err != nil {
			return nil, err
		}
		if _, err := proofGit(cwd, env, strings.Join(restored, "\x00")+"\x00", "checkout-index", "-f", "-z", "--stdin", "--prefix="+dir+string(filepath.Separator)); err != nil {
			return nil, err
		}
	}

	// (d) owned files at current content.
	listedText, err := proofGit(cwd, nil, "", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	universe := []string{}
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			universe = append(universe, p)
		}
	}
	for _, p := range strings.Split(listedText, "\x00") {
		add(p)
	}
	for _, entry := range ownedList {
		if p := entry.(string); owned.IsExactEntry(p) {
			add(p)
		}
	}
	for _, s := range siblings {
		for _, entry := range s.owned {
			if p := entry.(string); owned.IsExactEntry(p) {
				add(p)
			}
		}
	}
	for _, e := range entries {
		if e.kind == "blob" {
			add(e.path)
		}
	}
	candidates := []string{}
	for _, p := range universe {
		if owned.OwnsFile(ownedList, kinds, p) {
			candidates = append(candidates, p)
		}
	}
	sort.Strings(candidates)
	candidateSet := map[string]bool{}
	for _, c := range candidates {
		candidateSet[c] = true
	}
	siblingIDs, siblingPaths := proofSharingSiblings(universe, candidateSet, siblings)
	ownedCopied := []string{}
	removedSet := map[string]bool{}
	markRemoved := func(rel string) {
		if baseBlobs[rel] {
			removedSet[rel] = true
		}
	}
	clearParents := func(rel string) error {
		segments := strings.Split(rel, "/")
		for n := 1; n < len(segments); n++ {
			parent := strings.Join(segments[:n], "/")
			at := proofLstat(filepath.Join(dir, parent))
			if at == nil {
				return nil
			}
			if !at.IsDir() {
				if err := os.Remove(filepath.Join(dir, parent)); err != nil && !os.IsNotExist(err) {
					return err
				}
				markRemoved(parent)
				return nil
			}
		}
		return nil
	}
	// place puts rel into the export as it is in the checkout: copied when
	// it is a file or link, removed when it is gone. It reports a copy.
	place := func(rel string) (bool, error) {
		if err := proofExportRel(rel, "owned files"); err != nil {
			return false, err
		}
		src, dest := filepath.Join(cwd, rel), filepath.Join(dir, rel)
		st, at := proofLstat(src), proofLstat(dest)
		if st == nil || st.IsDir() {
			if at != nil && !at.IsDir() {
				if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
					return false, err
				}
			}
			markRemoved(rel)
			return false, nil
		}
		if at != nil && at.IsDir() {
			for blob := range baseBlobs {
				if strings.HasPrefix(blob, rel+"/") && !candidateSet[blob] {
					markRemoved(blob)
				}
			}
			if err := os.RemoveAll(dest); err != nil {
				return false, err
			}
		} else if at != nil {
			if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
				return false, err
			}
		}
		isLink := st.Mode()&fs.ModeSymlink != 0
		if !st.Mode().IsRegular() && !isLink {
			return false, nil
		}
		if err := clearParents(rel); err != nil {
			return false, err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
			return false, err
		}
		if isLink {
			target, err := os.Readlink(src)
			if err != nil {
				return false, err
			}
			if err := os.Symlink(target, dest); err != nil {
				return false, err
			}
		} else if err := proofCopyFile(src, dest, st.Mode().Perm()); err != nil {
			return false, err
		}
		return true, nil
	}
	for _, rel := range candidates {
		copiedOwned, err := place(rel)
		if err != nil {
			return nil, err
		}
		if copiedOwned {
			ownedCopied = append(ownedCopied, rel)
		}
	}
	// B1242: the sibling files that differ from the base copy in the export.
	siblingFiles := []string{}
	for _, rel := range siblingPaths {
		if proofSameInExport(filepath.Join(cwd, rel), filepath.Join(dir, rel)) {
			continue
		}
		if _, err := place(rel); err != nil {
			return nil, err
		}
		siblingFiles = append(siblingFiles, rel)
	}
	if len(siblingFiles) == 0 {
		siblingIDs = nil
	}

	// (e) dependency dirs.
	linked, copied := []string{}, []string{}
	for _, rel := range linkDirs {
		src := filepath.Join(cwd, rel)
		if info, err := os.Stat(src); err != nil || !info.IsDir() {
			continue
		}
		dest := filepath.Join(dir, rel)
		if err := os.RemoveAll(dest); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
			return nil, err
		}
		real, err := filepath.EvalSymlinks(src)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(filepath.Join(real, "composer", "autoload_real.php")); err == nil && info.Mode().IsRegular() {
			if err := proofCopyTree(real, dest); err != nil {
				return nil, err
			}
			roots := []string{filepath.Clean(cwdGiven)}
			if cwd != roots[0] {
				roots = append(roots, cwd)
			}
			if err := proofRetargetLinks(dest, roots, dir); err != nil {
				return nil, err
			}
			copied = append(copied, rel)
			continue
		}
		if err := os.Symlink(src, dest); err != nil {
			return nil, err
		}
		linked = append(linked, rel)
	}
	removed := []string{}
	for rel := range removedSet {
		removed = append(removed, rel)
	}
	sort.Strings(restored)
	sort.Strings(untracked)
	sort.Strings(removed)
	sort.Strings(linked)
	sort.Strings(copied)
	return &proofExported{dir: dir, base: base, restored: restored, untracked: untracked, owned: ownedCopied, removed: removed, linked: linked, cps: copied, siblings: siblingIDs, siblingFiles: siblingFiles}, nil
}

// proofSharingSiblings is the B1242 closure: a sibling joins when one of the
// paths it owns is owned by the proving block or by a sibling that already
// joined. It returns the joined ids (in run order) and their owned paths the
// proving block does not own, sorted.
func proofSharingSiblings(universe []string, mine map[string]bool, siblings []proofSibling) ([]string, []string) {
	if len(siblings) == 0 {
		return nil, nil
	}
	ownedBy := make([][]string, len(siblings))
	for i, s := range siblings {
		for _, p := range universe {
			if owned.OwnsFile(s.owned, s.kinds, p) {
				ownedBy[i] = append(ownedBy[i], p)
			}
		}
	}
	group := map[string]bool{}
	for p := range mine {
		group[p] = true
	}
	joined := make([]bool, len(siblings))
	for grew := true; grew; {
		grew = false
		for i := range siblings {
			if joined[i] || !slices.ContainsFunc(ownedBy[i], func(p string) bool { return group[p] }) {
				continue
			}
			joined[i], grew = true, true
			for _, p := range ownedBy[i] {
				group[p] = true
			}
		}
	}
	ids, paths := []string{}, []string{}
	for i, s := range siblings {
		if joined[i] {
			ids = append(ids, s.id)
		}
	}
	for p := range group {
		if !mine[p] {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return ids, paths
}

// proofSameInExport reports whether the export already holds src as it is:
// both absent, the same link target, or regular files with the same bytes
// and executable bits. A sibling file left at base content is not listed.
func proofSameInExport(src, dest string) bool {
	st, at := proofLstat(src), proofLstat(dest)
	if st == nil || at == nil {
		return (st == nil || st.IsDir()) && (at == nil || at.IsDir())
	}
	if st.Mode().Type() != at.Mode().Type() {
		return false
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		a, errA := os.Readlink(src)
		b, errB := os.Readlink(dest)
		return errA == nil && errB == nil && a == b
	}
	if !st.Mode().IsRegular() || st.Size() != at.Size() || st.Mode().Perm()&0o111 != at.Mode().Perm()&0o111 {
		return false
	}
	a, errA := os.ReadFile(src)
	b, errB := os.ReadFile(dest)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// proofCopyFile is fs.copyFile: the bytes, with the source's permissions.
func proofCopyFile(src, dest string, mode fs.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dest, data, mode); err != nil {
		return err
	}
	return os.Chmod(dest, mode)
}

// proofCopyTree is fs.cp(recursive, verbatimSymlinks): directories and files
// keep their permissions, links are copied as they are. Anything else (a
// socket, a fifo) is not ported.
func proofCopyTree(src, dest string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case info.IsDir():
		if err := os.Mkdir(dest, 0o700); err != nil {
			return err
		}
		names, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range names {
			if err := proofCopyTree(filepath.Join(src, entry.Name()), filepath.Join(dest, entry.Name())); err != nil {
				return err
			}
		}
		return os.Chmod(dest, info.Mode().Perm())
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dest)
	case info.Mode().IsRegular():
		return proofCopyFile(src, dest, info.Mode().Perm())
	}
	return errProofHandover
}

// proofRetargetLinks is retargetMainTreeLinks: an absolute link into the
// main tree (not into its .code-forge/) points at the same place in the export.
func proofRetargetLinks(copy string, roots []string, dir string) error {
	pending := []string{copy}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		entries, err := os.ReadDir(current)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			entryPath := filepath.Join(current, entry.Name())
			if entry.IsDir() {
				pending = append(pending, entryPath)
				continue
			}
			if entry.Type()&fs.ModeSymlink == 0 {
				continue
			}
			target, err := os.Readlink(entryPath)
			if err != nil {
				return err
			}
			if !filepath.IsAbs(target) {
				continue
			}
			for _, root := range roots {
				rel, err := filepath.Rel(root, filepath.Clean(target))
				if err != nil || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
					continue
				}
				if rel == "." {
					rel = ""
				}
				if rel == ".code-forge" || strings.HasPrefix(rel, ".code-forge/") {
					break
				}
				if err := os.Remove(entryPath); err != nil && !os.IsNotExist(err) {
					return err
				}
				next := dir
				if rel != "" {
					next = filepath.Join(dir, rel)
				}
				if err := os.Symlink(next, entryPath); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// proofExportIgnored refuses an export dir (<workspace>/.code-forge/export/
// <block>) that git would see (B828): the copied .env files would sit
// unignored in the work tree. Outside a git work tree nothing is refused.
func proofExportIgnored(dir string) error {
	workspace := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
	if visible, known := gitx.StateVisible(workspace); known && visible {
		return &proofError{"state-visible", gitx.StateIgnoreLine + " is not ignored by git, so the export (copies of .env) would be visible to git; nothing was exported. Fix: add the line " + gitx.StateIgnoreLine + " to " + gitx.StateIgnoreFile(workspace) + " (code-forge upgrade adds it), then re-run"}
	}
	return nil
}
