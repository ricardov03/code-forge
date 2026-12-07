package review

// B1246: the git reads a staged review repeats per file or per ticket, read
// once per process. Two kinds are shared:
//
//   - Object reads: a folder listing of a tree (`ls-tree <full sha> --
//     <dir>/`), a blob's bytes by object id (`cat-file`), a full commit id's
//     check (`rev-parse --verify <full sha>^{commit}`) and a root's common git
//     dir. An object id names fixed content, so these are shared freely, keyed
//     by the repository root and the id. A ref name (HEAD, a branch) is never
//     shared, nor is any read in a repository whose objects a replace ref can
//     change.
//   - The change listing of an immutable `review --staged` snapshot (the
//     `clone --shared` + `read-tree -u` copy under the temp folder), keyed by
//     the snapshot's path, its git dir and its HEAD. A live working tree (a
//     block review) is never shared: its status and diff run every time.
//
// CODE_FORGE_GIT_SHARE=off turns all of it off. Only successful reads are
// stored; a store over its size bound starts over.

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
)

// objectIDText is a full hex object id (SHA-1 or SHA-256).
var objectIDText = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// objShareLimit bounds the stored bytes of the object store.
const objShareLimit = 64 << 20

// TreeEntry is one ls-tree record: mode, kind and object id.
type TreeEntry struct{ Mode, Kind, OID string }

type objStore struct {
	mu    sync.Mutex
	bytes int
	dirs  map[string]map[string]TreeEntry
	blobs map[string][]byte
	text  map[string]string
}

var objShare = newObjStore()

func newObjStore() *objStore {
	return &objStore{dirs: map[string]map[string]TreeEntry{}, blobs: map[string][]byte{}, text: map[string]string{}}
}

// grow accounts n more stored bytes; the caller holds mu. Over the bound the
// store starts over.
func (s *objStore) grow(n int) bool {
	if n > objShareLimit {
		return false
	}
	if s.bytes+n > objShareLimit {
		s.dirs, s.blobs, s.text, s.bytes = map[string]map[string]TreeEntry{}, map[string][]byte{}, map[string]string{}, 0
	}
	s.bytes += n
	return true
}

// flights serialises the first read of one key, so tickets that start
// together run it once and the rest find the stored result.
var flights sync.Map // key -> *sync.Mutex

func flight(key string) func() {
	m, _ := flights.LoadOrStore(key, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// ShareOff is the off switch (CODE_FORGE_GIT_SHARE=off).
func ShareOff() bool { return os.Getenv("CODE_FORGE_GIT_SHARE") == "off" }

func shareKey(parts ...string) string { return strings.Join(parts, "\x00") }

// objectRoot is root's absolute path when its object reads can be shared:
// sharing on, a git dir found without git, and no replace refs.
func objectRoot(root string) (string, bool) {
	if ShareOff() {
		return "", false
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	gitDir, ok := shareGitDir(abs)
	if !ok {
		return "", false
	}
	common := gitDir
	if data, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		c := strings.TrimSpace(string(data))
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitDir, c)
		}
		common = filepath.Clean(c)
	} else if !os.IsNotExist(err) {
		return "", false
	}
	if _, err := os.Lstat(filepath.Join(common, "reftable")); !os.IsNotExist(err) {
		return "", false
	}
	if names, err := os.ReadDir(filepath.Join(common, "refs", "replace")); err == nil && len(names) > 0 || err != nil && !os.IsNotExist(err) {
		return "", false
	}
	if data, err := os.ReadFile(filepath.Join(common, "packed-refs")); err == nil && bytes.Contains(data, []byte("refs/replace/")) || err != nil && !os.IsNotExist(err) {
		return "", false
	}
	return abs, true
}

// shareGitDir is <root>/.git, a folder or a gitdir: file.
func shareGitDir(root string) (string, bool) {
	dot := filepath.Join(root, ".git")
	st, err := os.Lstat(dot)
	if err != nil {
		return "", false
	}
	if st.IsDir() {
		return dot, true
	}
	if !st.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(dot)
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(data))
	dir, found := strings.CutPrefix(line, "gitdir: ")
	if !found || strings.Contains(dir, "\n") {
		return "", false
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", false
	}
	return filepath.Clean(dir), true
}

// treeDir is the listing of dir ("" for the top) in treeish, keyed by full
// path; ok false when the read is not shared or git failed.
func treeDir(root, treeish, dir string) (map[string]TreeEntry, bool) {
	if !objectIDText.MatchString(treeish) {
		return nil, false
	}
	abs, ok := objectRoot(root)
	if !ok {
		return nil, false
	}
	key := shareKey("dir", abs, treeish, dir)
	defer flight(key)()
	objShare.mu.Lock()
	entries, hit := objShare.dirs[key]
	objShare.mu.Unlock()
	if hit {
		return entries, true
	}
	args := []string{"ls-tree", "-z", "--full-tree", treeish}
	if dir != "" {
		args = append(args, "--", dir+"/")
	}
	out, err := gitx.WithEnv(root, append(gitx.ChildEnv(), "GIT_LITERAL_PATHSPECS=1"), args...)
	if err != nil {
		return nil, false
	}
	entries = map[string]TreeEntry{}
	for _, record := range strings.Split(out, "\x00") {
		meta, p, found := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if found && len(fields) == 3 {
			entries[p] = TreeEntry{fields[0], fields[1], fields[2]}
		}
	}
	objShare.mu.Lock()
	if objShare.grow(len(key) + len(out)) {
		objShare.dirs[key] = entries
	}
	objShare.mu.Unlock()
	return entries, true
}

// sharedTreeEntry is rel's entry in treeish read from its folder's shared
// listing; shared false when the listing is not shared (the caller reads
// git itself).
func sharedTreeEntry(root, treeish, rel string) (entry TreeEntry, found, shared bool) {
	dir := path.Dir(rel)
	if dir == "." {
		dir = ""
	}
	entries, ok := treeDir(root, treeish, dir)
	if !ok {
		return TreeEntry{}, false, false
	}
	entry, found = entries[rel]
	return entry, found, true
}

// BlobBytes is `git cat-file blob <oid>` in root, shared by object id.
func BlobBytes(root, oid string) ([]byte, bool) {
	abs, ok := objectRoot(root)
	if !ok || !objectIDText.MatchString(oid) {
		data, err := gitx.Run(root, "cat-file", "blob", oid)
		return []byte(data), err == nil
	}
	key := shareKey("blob", abs, oid)
	defer flight(key)()
	objShare.mu.Lock()
	data, hit := objShare.blobs[key]
	objShare.mu.Unlock()
	if hit {
		return data, true
	}
	text, err := gitx.Run(root, "cat-file", "blob", oid)
	if err != nil {
		return nil, false
	}
	data = []byte(text)
	objShare.mu.Lock()
	if objShare.grow(len(key) + len(data)) {
		objShare.blobs[key] = data
	}
	objShare.mu.Unlock()
	return data, true
}

// PrefetchBlobs reads every blob oid not yet stored with one
// `git cat-file --batch`. Best effort: a blob it cannot read is read alone
// later by BlobBytes.
func PrefetchBlobs(root string, oids []string) {
	abs, ok := objectRoot(root)
	if !ok {
		return
	}
	want := []string{}
	seen := map[string]bool{}
	objShare.mu.Lock()
	for _, oid := range oids {
		if !objectIDText.MatchString(oid) || seen[oid] {
			continue
		}
		seen[oid] = true
		if _, hit := objShare.blobs[shareKey("blob", abs, oid)]; !hit {
			want = append(want, oid)
		}
	}
	objShare.mu.Unlock()
	if len(want) < 2 {
		return // one blob costs one call either way
	}
	out, err := gitx.WithInput(root, gitx.ChildEnv(), []byte(strings.Join(want, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return
	}
	rest := out
	for range want {
		header, body, found := strings.Cut(rest, "\n")
		if !found {
			return
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			rest = body // "<oid> missing" and the like: no body follows
			continue
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 || len(body) < size+1 || body[size] != '\n' {
			return
		}
		if fields[1] == "blob" && objectIDText.MatchString(fields[0]) {
			key := shareKey("blob", abs, fields[0])
			data := []byte(body[:size])
			objShare.mu.Lock()
			if objShare.grow(len(key) + size) {
				objShare.blobs[key] = data
			}
			objShare.mu.Unlock()
		}
		rest = body[size+1:]
	}
}

// PrefetchTreeBlobs lists the folders of rels in each treeish (one ls-tree
// per folder) and reads the regular-file blobs among them with one
// `cat-file --batch`, so TreeBlob answers them from the store.
func PrefetchTreeBlobs(root string, treeishes, rels []string) {
	oids := []string{}
	for _, treeish := range treeishes {
		for _, rel := range rels {
			if !RelOK(rel) {
				continue
			}
			rel = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
			if e, found, shared := sharedTreeEntry(root, treeish, rel); shared && found && regularBlob(e) {
				oids = append(oids, e.OID)
			}
		}
	}
	PrefetchBlobs(root, oids)
}

func regularBlob(e TreeEntry) bool {
	return e.Kind == "blob" && (e.Mode == "100644" || e.Mode == "100755")
}

// sharedText runs read once per key while the store holds it; only ok
// results are stored.
func sharedText(key string, read func() (string, bool)) (string, bool) {
	defer flight(key)()
	objShare.mu.Lock()
	out, hit := objShare.text[key]
	objShare.mu.Unlock()
	if hit {
		return out, true
	}
	out, ok := read()
	if !ok {
		return out, false
	}
	objShare.mu.Lock()
	if objShare.grow(len(key) + len(out)) {
		objShare.text[key] = out
	}
	objShare.mu.Unlock()
	return out, true
}

// verifyCommit is `git rev-parse --verify -q <base>^{commit}`, shared when
// base is a full object id.
func verifyCommit(root, base string) (string, error) {
	run := func() (string, error) { return gitx.Run(root, "rev-parse", "--verify", "-q", base+"^{commit}") }
	abs, ok := objectRoot(root)
	if !ok || !objectIDText.MatchString(base) {
		return run()
	}
	var runErr error
	out, good := sharedText(shareKey("verify", abs, base), func() (string, bool) {
		out, err := run()
		runErr = err
		return out, err == nil
	})
	if !good {
		return out, runErr
	}
	return out, nil
}

// commonDir is `git rev-parse --path-format=absolute --git-common-dir`,
// shared per root while root's .git entry (and a gitdir file's commondir)
// is unchanged.
func commonDir(root string) (string, error) {
	run := func() (string, error) {
		return gitx.Run(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	}
	abs, ok := objectRoot(root)
	if !ok {
		return run()
	}
	id, ok := gitEntryIdentity(abs)
	if !ok {
		return run()
	}
	var runErr error
	out, good := sharedText(shareKey("common", abs, id), func() (string, bool) {
		out, err := run()
		runErr = err
		return out, err == nil
	})
	if !good {
		return out, runErr
	}
	return out, nil
}

// gitEntryIdentity is root's .git entry: for a folder, a generation that
// changes whenever the folder is no longer the same file (os.SameFile: the
// device and inode on unix, the file index on Windows, never the times, which
// git changes all the time); for a gitdir file, its text plus its git dir's
// commondir text.
func gitEntryIdentity(root string) (string, bool) {
	dot := filepath.Join(root, ".git")
	st, err := os.Lstat(dot)
	if err != nil {
		return "", false
	}
	if st.IsDir() {
		return "dir:" + strconv.FormatUint(dirGeneration(dot, st), 10), true
	}
	data, err := os.ReadFile(dot)
	if err != nil {
		return "", false
	}
	gitDir, ok := shareGitDir(root)
	if !ok {
		return "", false
	}
	common, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil && !os.IsNotExist(err) {
		return "", false
	}
	return "file:" + string(data) + "\x00" + string(common), true
}

type dirSeen struct {
	info os.FileInfo
	gen  uint64
}

var (
	dirsSeenMu sync.Mutex
	dirsSeen   = map[string]dirSeen{}
	dirGenNext uint64
)

// dirGeneration is the generation of the folder at path: the same number
// while it stays the same file, a new one when it was replaced.
func dirGeneration(path string, info os.FileInfo) uint64 {
	dirsSeenMu.Lock()
	defer dirsSeenMu.Unlock()
	if seen, ok := dirsSeen[path]; ok && os.SameFile(seen.info, info) {
		return seen.gen
	}
	dirGenNext++
	dirsSeen[path] = dirSeen{info, dirGenNext}
	return dirGenNext
}

// StagedSnapshotKey is the identity of an immutable `review --staged`
// snapshot at root (a code-forge-staged-*/repo folder in the temp folder,
// made by `clone --shared` with the staged review's exclude file): its real
// path, its git dir's generation and its HEAD. ok false for any other tree and
// when sharing is off.
func StagedSnapshotKey(root string) (string, bool) {
	if ShareOff() {
		return "", false
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", false
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return "", false
	}
	parent := filepath.Dir(real)
	if filepath.Base(real) != "repo" || !strings.HasPrefix(filepath.Base(parent), "code-forge-staged-") || filepath.Dir(parent) != tmp {
		return "", false
	}
	dot := filepath.Join(real, ".git")
	if st, err := os.Lstat(dot); err != nil || !st.IsDir() {
		return "", false
	}
	if exclude, err := os.ReadFile(filepath.Join(dot, "info", "exclude")); err != nil || string(exclude) != ".code-forge/\n" {
		return "", false
	}
	if st, err := os.Lstat(filepath.Join(dot, "objects", "info", "alternates")); err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	id, ok := gitEntryIdentity(real)
	if !ok {
		return "", false
	}
	head, err := os.ReadFile(filepath.Join(dot, "HEAD"))
	if err != nil {
		return "", false
	}
	return shareKey("snapshot", real, id, string(head)), true
}

// SnapshotRead is read run once per staged snapshot and key; outside a
// staged snapshot it always runs. Only ok results are stored.
func SnapshotRead(root, key string, read func() (string, bool)) (string, bool) {
	snap, ok := StagedSnapshotKey(root)
	if !ok {
		return read()
	}
	return sharedText(shareKey(snap, key), read)
}

// KnownLooseBlob is the object id `git hash-object -w --no-filters --stdin`
// would give text, when root is a staged snapshot of a SHA-1 repository and
// that blob is already a loose object in its object folder or one of its
// alternates. The found file's times are set to now, as git does when it
// finds an object it was asked to write (freshen); ok false means the caller
// runs git.
func KnownLooseBlob(root, text string) (string, bool) {
	if _, ok := StagedSnapshotKey(root); !ok {
		return "", false
	}
	abs, _ := filepath.Abs(root)
	gitDir, ok := shareGitDir(abs)
	if !ok {
		return "", false
	}
	if config, err := os.ReadFile(filepath.Join(gitDir, "config")); err != nil || bytes.Contains(bytes.ToLower(config), []byte("objectformat")) {
		return "", false
	}
	h := sha1.New()
	h.Write([]byte("blob " + strconv.Itoa(len(text)) + "\x00"))
	h.Write([]byte(text))
	id := hex.EncodeToString(h.Sum(nil))
	objects := filepath.Join(gitDir, "objects")
	dirs := []string{objects}
	if data, err := os.ReadFile(filepath.Join(objects, "info", "alternates")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "\"") {
				continue
			}
			if !filepath.IsAbs(line) {
				line = filepath.Join(objects, line)
			}
			dirs = append(dirs, line)
		}
	}
	for _, dir := range dirs {
		file := filepath.Join(dir, id[:2], id[2:])
		st, err := os.Lstat(file)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			continue
		}
		now := time.Now()
		if os.Chtimes(file, now, now) != nil {
			return "", false
		}
		return id, true
	}
	return "", false
}
