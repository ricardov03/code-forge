package main

// B1234: the per-file pass cache of `review --staged`. It lives in
// <git common dir>/code-forge-hook/review-cache, so the main checkout and
// every linked worktree share it. A staged file whose key matches a stored,
// signed pass is not sent to the reviewer. The key is the file's path, the
// sha256 of its staged bytes, its parent blob in HEAD and both modes (so the
// hunks against HEAD), the lens texts, HEAD's reviewer config, the rules and
// lessons that judge the commit, and the intent and acceptance. Any field
// change misses. Only passes are stored; an unreadable or badly signed entry
// is a miss. `review.cache: false` turns it off.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
	"github.com/ricardov03/code-forge/native/sign"
)

type stagedFileCache struct {
	cache  reviewcache.Store
	head   string
	fields map[string]reviewcache.Fields // keys of the cacheable staged files
	hits   int                           // files skipped as cached passes
}

// stagedFileCacheSkip drops the files whose per-file key hits a stored pass
// and returns the files still to review. Any error leaves a file in the list.
func stagedFileCacheSkip(root, head, tree string, cfg map[string]any, p cliParsed, enabled bool, files []string) (*stagedFileCache, []string) {
	c := &stagedFileCache{head: head}
	if !enabled || len(files) == 0 {
		return c, files
	}
	dir, err := hookAuditDir(root)
	if err != nil {
		return c, files
	}
	base, err := stagedCacheFields(root, head, tree, cfg, p)
	if err != nil {
		return c, files
	}
	c.cache = reviewcache.Store{Dir: filepath.Join(dir, "review-cache")}
	c.fields = map[string]reviewcache.Fields{}
	rules := config.Hash([]string{"staged-file-v1", stagedContextHash(root, head, cfg)})
	before, staged := stagedFileEntries(root, head, files), stagedFileEntries(root, tree, files)
	left := []string{}
	oids := []string{}
	for _, file := range files {
		oids = append(oids, staged[file].oid)
	}
	review.PrefetchBlobs(root, oids) // B1246: one cat-file --batch for the blobs not read yet
	for _, file := range files {
		now, ok := staged[file]
		if !ok || now.kind != "blob" || (now.mode != "100644" && now.mode != "100755" && now.mode != "120000") {
			left = append(left, file) // a deletion, submodule or unreadable entry is always reviewed
			continue
		}
		data, ok := review.BlobBytes(root, now.oid) // B1246: shared by object id
		if !ok {
			left = append(left, file)
			continue
		}
		sum := sha256.Sum256(data)
		parent := before[file]
		f := reviewcache.Fields{
			Content:    hex.EncodeToString(sum[:]),
			Hunks:      config.Hash([]string{"staged-file-v1", file, now.mode, parent.mode, parent.kind, parent.oid}),
			Lens:       base.Lens,
			Reviewer:   base.Reviewer,
			Context:    rules,
			Acceptance: base.Acceptance,
		}
		c.fields[file] = f
		if _, hit := c.cache.Get(f); hit {
			c.hits++
			continue
		}
		left = append(left, file)
	}
	return c, left
}

// storeApproved records only explicit, clean approvals from the completed
// review summary, even if other files failed or cleanup timed out. Missing,
// malformed or duplicate outcomes prove nothing; neither do skipped files.
func (c *stagedFileCache) storeApproved(data json.RawMessage, files []string) {
	var outcomes []struct {
		File     string          `json:"file"`
		Result   string          `json:"result"`
		Reason   json.RawMessage `json:"reason"`
		Findings json.RawMessage `json:"findings"`
	}
	if json.Unmarshal(data, &outcomes) != nil {
		return
	}
	requested, counts := map[string]bool{}, map[string]int{}
	for _, file := range files {
		requested[file] = true
	}
	for _, outcome := range outcomes {
		counts[outcome.File]++
	}
	approved := []string{}
	for _, outcome := range outcomes {
		if !requested[outcome.File] || counts[outcome.File] != 1 || outcome.Result != "approved" || string(outcome.Reason) != "null" {
			continue
		}
		var findings []json.RawMessage
		if json.Unmarshal(outcome.Findings, &findings) != nil || findings == nil || len(findings) != 0 {
			continue
		}
		approved = append(approved, outcome.File)
	}
	c.store(approved)
}

// store records one signed pass per approved file. A cache write failure is
// a note: it cannot grant approval, and the next review simply misses.
func (c *stagedFileCache) store(files []string) {
	for _, file := range files {
		f, ok := c.fields[file]
		if !ok {
			continue
		}
		key := make([]byte, 32)
		_, err := rand.Read(key)
		var row map[string]any
		if err == nil {
			row, err = sign.SignRow(map[string]any{"event": "review.approved", "content_hash": f.Content, "source": "staged-file", "file": file, "base": c.head}, key)
		}
		if err == nil {
			err = c.cache.Put(f, row, key)
		}
		if err != nil {
			fmt.Fprintln(safeStderr, "review --staged: note: per-file pass not cached for "+reviewQuote(file)+": "+err.Error())
		}
	}
}

type stagedFileEntry struct{ mode, kind, oid string }

// stagedFileEntries lists files' entries in treeish (a commit or tree); a
// path absent there is absent from the map.
func stagedFileEntries(root, treeish string, files []string) map[string]stagedFileEntry {
	out := map[string]stagedFileEntry{}
	env := append(gitx.ChildEnv(), "GIT_LITERAL_PATHSPECS=1")
	for start := 0; start < len(files); start += 256 {
		chunk := files[start:min(start+256, len(files))]
		text, err := gitx.WithEnv(root, env, append([]string{"ls-tree", "-z", "--full-tree", treeish, "--"}, chunk...)...)
		if err != nil {
			continue
		}
		for _, record := range strings.Split(text, "\x00") {
			meta, path, found := strings.Cut(record, "\t")
			fields := strings.Fields(meta)
			if found && len(fields) == 3 {
				out[path] = stagedFileEntry{fields[0], fields[1], fields[2]}
			}
		}
	}
	return out
}
