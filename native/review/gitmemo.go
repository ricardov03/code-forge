package review

// B1243: the review tickets of one block read the same git data again and
// again: each ticket reads the diff of every peer (moved code, the approval
// cache), the index listing and its own diff. One worker process keeps one
// shared store of these reads so each one runs once per snapshot.
//
// A read is keyed by every input that can change its output: the repository
// root, the runner, the accepted exit codes, the argv, the child env, the
// index, the repository config, the attribute and ignore files git consults
// and, for a file read, the file's own state (mode and bytes, or absent).
// A base is shared only as a full hex commit id; a ref name can move and is
// never shared. A read is stored only when its key is the same before and
// after git ran, so a file that changes during the read is never stored
// under its old state. Repositories whose output depends on inputs this key
// does not see (a config include, a configured attributes or excludes file,
// replace refs, a git dir that is not at <root>/.git) are never shared, and
// neither is a read whose env leaves the global or system config on or
// carries any other GIT_ variable.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// gitMemoLimit bounds the stored output bytes; a full store starts over.
const gitMemoLimit = 64 << 20

// fileMemoLimit bounds the remembered file fingerprints.
const fileMemoLimit = 1 << 16

// racyWindow is how old a file's change time must be, against the moment it
// was hashed, before a matching stat is trusted to mean the same bytes.
const racyWindow = 2 * time.Second

var fullSha = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

type memoResult struct {
	out  string
	code int
	ok   bool
}

type fileMark struct {
	stat     string
	sum      string
	flag     bool
	hashedAt time.Time
}

type sharedGit struct {
	mu      sync.Mutex
	bytes   int
	entries map[string]memoResult
	flight  map[string]chan struct{}
	files   map[string]fileMark
}

var gitMemo = newSharedGit()

func newSharedGit() *sharedGit {
	return &sharedGit{entries: map[string]memoResult{}, flight: map[string]chan struct{}{}, files: map[string]fileMark{}}
}

// gitRead names one git read and the inputs its output depends on.
type gitRead struct {
	root   string
	runner string // the runner and its accepted codes and caps
	env    []string
	args   []string
	// base, when set, is the commit the read compares against: it is shared
	// only as a full hex id.
	base string
	// file, when set, is the worktree path whose state, parent folders and
	// .gitattributes/.gitignore files the output reads.
	file string
	// files are more worktree paths the output reads (each keyed like file).
	files []string
	// stdin is the input git reads; it is part of the key.
	stdin []byte
}

// sharedRead returns run's result, run at most once per key while the store
// holds it. Unkeyable reads always run.
func sharedRead(r gitRead, run func() memoResult) memoResult {
	return gitMemo.read(r, run)
}

func (g *sharedGit) read(r gitRead, run func() memoResult) memoResult {
	key, ok := g.key(r)
	if !ok {
		return run()
	}
	g.mu.Lock()
	if e, hit := g.entries[key]; hit {
		g.mu.Unlock()
		return e
	}
	if wait, busy := g.flight[key]; busy {
		g.mu.Unlock()
		<-wait
		g.mu.Lock()
		e, hit := g.entries[key]
		g.mu.Unlock()
		if hit {
			return e
		}
		return run()
	}
	done := make(chan struct{})
	g.flight[key] = done
	g.mu.Unlock()
	res := memoResult{code: -1}
	store := false
	defer func() {
		g.mu.Lock()
		delete(g.flight, key)
		if store {
			g.put(key, res)
		}
		g.mu.Unlock()
		close(done)
	}()
	res = run()
	if res.ok {
		after, ok := g.key(r)
		store = ok && after == key
	}
	return res
}

// put stores one result; the caller holds mu.
func (g *sharedGit) put(key string, res memoResult) {
	size := len(key) + len(res.out)
	if size > gitMemoLimit {
		return
	}
	if old, seen := g.entries[key]; seen {
		g.bytes -= len(key) + len(old.out)
	}
	if g.bytes+size > gitMemoLimit {
		g.entries = map[string]memoResult{}
		g.bytes = 0
	}
	g.entries[key] = res
	g.bytes += size
}

// key is the read's full input fingerprint; ok false when the read must not
// be shared.
func (g *sharedGit) key(r gitRead) (string, bool) {
	if r.base != "" && !fullSha.MatchString(r.base) {
		return "", false
	}
	if !isolatedEnv(r.env) {
		return "", false
	}
	root, err := filepath.Abs(r.root)
	if err != nil {
		return "", false
	}
	h := sha256.New()
	field := func(s string) {
		h.Write([]byte(strconv.Itoa(len(s))))
		h.Write([]byte{':'})
		h.Write([]byte(s))
	}
	field("b1243/1")
	field(root)
	field(r.runner)
	field(strconv.Itoa(len(r.env)))
	for _, v := range r.env {
		field(v)
	}
	field(strconv.Itoa(len(r.args)))
	for _, a := range r.args {
		field(a)
	}
	field(r.base)
	field(string(r.stdin))
	field(r.file)
	field(strconv.Itoa(len(r.files)))
	for _, file := range r.files {
		field(file)
	}
	// A staged review owns an immutable tree. Reuse its worktree fingerprint,
	// keyed by the same snapshot identity used for change-list sharing, rather
	// than stat every peer and its attribute/ignore parents for every ticket.
	// Git configuration (including external attributes/ignores) and live
	// worktrees still fingerprint their inputs on every read.
	state, ok := g.repoState(root, r.env)
	if !ok {
		return "", false
	}
	field(state)
	finish := func() (string, bool) {
		if r.file != "" {
			fs, ok := g.fileState(root, r.file)
			if !ok {
				return "", false
			}
			field(fs)
		}
		field(strconv.Itoa(len(r.files)))
		for _, f := range r.files {
			fs, ok := g.fileState(root, f)
			if !ok {
				return "", false
			}
			field(fs)
		}
		return hex.EncodeToString(h.Sum(nil)), true
	}
	if filepath.Base(root) == "repo" && strings.HasPrefix(filepath.Base(filepath.Dir(root)), "code-forge-staged-") {
		if snap, ok := StagedSnapshotKey(root); ok {
			return sharedText(shareKey("b1277/git-inputs", snap, hex.EncodeToString(h.Sum(nil))), finish)
		}
	}
	return finish()
}

// repoState fingerprints the git dir files every shared read depends on.
func (g *sharedGit) repoState(root string, env []string) (string, bool) {
	gitDir, ok := gitDirOf(root)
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
	// reftable refs are not files the key can hash
	if _, err := os.Lstat(filepath.Join(common, "reftable")); err == nil || !os.IsNotExist(err) {
		return "", false
	}
	if st, err := os.Lstat(filepath.Join(common, "refs", "replace")); err == nil && st.IsDir() {
		if names, err := os.ReadDir(filepath.Join(common, "refs", "replace")); err != nil || len(names) > 0 {
			return "", false
		}
	} else if err != nil && !os.IsNotExist(err) {
		return "", false
	}
	configFlag := func(data []byte) bool {
		low := bytes.ToLower(data)
		return bytes.Contains(low, []byte("include")) || bytes.Contains(low, []byte("attributesfile")) || bytes.Contains(low, []byte("excludesfile")) || bytes.Contains(low, []byte("refstorage"))
	}
	replaceFlag := func(data []byte) bool { return bytes.Contains(data, []byte("refs/replace/")) }
	parts := []string{}
	add := func(path string, flag func([]byte) bool) bool {
		// git follows a symlinked git-dir or global file, so its link text
		// is not its state: such a repository is never shared
		if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
			return false
		}
		sum, bad, ok := g.fileSum(path, flag)
		if !ok || bad {
			return false
		}
		parts = append(parts, sum)
		return true
	}
	files := []struct {
		path string
		flag func([]byte) bool
	}{
		{filepath.Join(gitDir, "index"), nil},
		{filepath.Join(gitDir, "config"), configFlag},
		{filepath.Join(gitDir, "config.worktree"), configFlag},
		{filepath.Join(common, "config"), configFlag},
		{filepath.Join(common, "info", "attributes"), nil},
		{filepath.Join(common, "info", "exclude"), nil},
		{filepath.Join(common, "packed-refs"), replaceFlag},
		{filepath.Join(common, "shallow"), nil},
	}
	for _, f := range files {
		if !add(f.path, f.flag) {
			return "", false
		}
	}
	// HEAD and the loose ref it names (a packed ref is in packed-refs)
	if !add(filepath.Join(gitDir, "HEAD"), nil) {
		return "", false
	}
	if data, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
		if ref, isRef := strings.CutPrefix(strings.TrimSpace(string(data)), "ref: "); isRef {
			if !strings.HasPrefix(ref, "refs/") || strings.Contains(ref, "..") || !add(filepath.Join(common, filepath.FromSlash(ref)), nil) {
				return "", false
			}
		}
	}
	// the default global attributes and ignore files (core.attributesFile and
	// core.excludesFile left unset)
	cfgHome := envValue(env, "XDG_CONFIG_HOME")
	if cfgHome == "" {
		if home := envValue(env, "HOME"); home != "" {
			cfgHome = filepath.Join(home, ".config")
		}
	}
	if cfgHome != "" {
		if !add(filepath.Join(cfgHome, "git", "attributes"), nil) || !add(filepath.Join(cfgHome, "git", "ignore"), nil) {
			return "", false
		}
	}
	return strings.Join(parts, ","), true
}

// fileState fingerprints a worktree path: every parent folder must be a real
// folder, and each folder's .gitattributes and .gitignore are part of it.
func (g *sharedGit) fileState(root, file string) (string, bool) {
	if file == "" || filepath.IsAbs(file) || strings.Contains(file, "\\") {
		return "", false
	}
	parts := strings.Split(file, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
	}
	out := []string{}
	dir := root
	for i := 0; i <= len(parts)-1; i++ {
		for _, name := range []string{".gitattributes", ".gitignore"} {
			sum, _, ok := g.fileSum(filepath.Join(dir, name), nil)
			if !ok {
				return "", false
			}
			out = append(out, sum)
		}
		if i == len(parts)-1 {
			break
		}
		dir = filepath.Join(dir, parts[i])
		st, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			return strings.Join(append(out, "absent"), ","), true
		}
		if err != nil || !st.IsDir() {
			return "", false
		}
	}
	full := filepath.Join(root, file)
	st, err := os.Lstat(full)
	if os.IsNotExist(err) {
		return strings.Join(append(out, "absent"), ","), true
	}
	if err != nil {
		return "", false
	}
	switch {
	case st.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(full)
		if err != nil {
			return "", false
		}
		out = append(out, "link:"+target)
	case st.Mode().IsRegular():
		sum, _, ok := g.fileSum(full, nil)
		if !ok {
			return "", false
		}
		out = append(out, "file:"+strconv.FormatUint(uint64(st.Mode().Perm()), 8)+":"+sum)
	default:
		return "", false
	}
	return strings.Join(out, ","), true
}

// fileSum is the content fingerprint of path ("-" when absent) and flag's
// verdict on its bytes. A remembered sum is reused only when the stat is the
// same and the change time is older than the hash by racyWindow.
func (g *sharedGit) fileSum(path string, flag func([]byte) bool) (sum string, flagged, ok bool) {
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "-", false, true
	}
	if err != nil {
		return "", false, false
	}
	if st.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return "", false, false
		}
		// git does not follow a symlinked attributes or ignore file; the
		// target text is the whole state
		return "link:" + target, false, true
	}
	if !st.Mode().IsRegular() {
		return "", false, false
	}
	stat, ctime, known := statIdentity(st)
	g.mu.Lock()
	m, seen := g.files[path]
	g.mu.Unlock()
	if known && seen && m.stat == stat && ctime.Add(racyWindow).Before(m.hashedAt) {
		return m.sum, m.flag, true
	}
	at := time.Now()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, false
	}
	d := sha256.Sum256(data)
	m = fileMark{stat: stat, sum: hex.EncodeToString(d[:]), hashedAt: at}
	if flag != nil {
		m.flag = flag(data)
	}
	if known {
		g.mu.Lock()
		if len(g.files) >= fileMemoLimit {
			g.files = map[string]fileMark{}
		}
		g.files[path] = m
		g.mu.Unlock()
	}
	return m.sum, m.flag, true
}

// statIdentity is a file's size, mode, times and inode; known false when the
// platform gives no change time (the sum is then never reused).
func statIdentity(st os.FileInfo) (string, time.Time, bool) {
	v := reflect.ValueOf(st.Sys())
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return "", time.Time{}, false
	}
	var ctime reflect.Value
	for _, name := range []string{"Ctim", "Ctimespec"} {
		if f := v.FieldByName(name); f.IsValid() {
			ctime = f
			break
		}
	}
	ino, dev := v.FieldByName("Ino"), v.FieldByName("Dev")
	if !ctime.IsValid() || !ino.IsValid() || !dev.IsValid() {
		return "", time.Time{}, false
	}
	sec, nsec := ctime.FieldByName("Sec"), ctime.FieldByName("Nsec")
	if !sec.IsValid() || !nsec.IsValid() {
		return "", time.Time{}, false
	}
	c := time.Unix(sec.Int(), nsec.Int())
	id := strings.Join([]string{strconv.FormatInt(st.Size(), 10), st.Mode().String(), strconv.FormatInt(st.ModTime().UnixNano(), 10),
		strconv.FormatInt(c.UnixNano(), 10), intText(ino), intText(dev)}, "|")
	return id, c, true
}

func intText(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	}
	return "?"
}

// gitDirOf is <root>/.git, a folder or a gitdir: file; ok false otherwise.
func gitDirOf(root string) (string, bool) {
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
	if !strings.HasPrefix(line, "gitdir: ") || strings.Contains(line, "\n") {
		return "", false
	}
	dir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir: "))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", false
	}
	return filepath.Clean(dir), true
}

// sharedGitVars are the only GIT_ variables a shared read's env may carry:
// the system and global config must be off (gitx.ChildEnv), so the repository
// files in the key are the whole config. Any other GIT_ variable (an index,
// git dir, object dir or config of its own) can point git at files the key
// does not hash, and an env that inherits the process env (nil) is unknown.
var sharedGitVars = map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_TERMINAL_PROMPT": "", "GIT_LITERAL_PATHSPECS": ""}

func isolatedEnv(env []string) bool {
	if env == nil {
		return false
	}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if _, known := sharedGitVars[k]; strings.HasPrefix(k, "GIT_") && !known {
			return false
		}
	}
	for k, want := range sharedGitVars {
		if want != "" && envValue(env, k) != want {
			return false
		}
	}
	return true
}

func envValue(env []string, name string) string {
	val := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			val = v
		}
	}
	return val
}

// gitOKShared is gitOK through the shared store.
func gitOKShared(r gitRead, ok []int) (string, int, bool) {
	r.runner = "ok:" + codesText(ok)
	res := sharedRead(r, func() memoResult {
		out, code, good := gitOK(r.root, r.env, ok, r.args...)
		return memoResult{out, code, good}
	})
	return res.out, res.code, res.ok
}

// gitCappedShared is gitCapped (with r.stdin as its input) through the
// shared store.
func gitCappedShared(r gitRead, okCodes []int, maxBytes int) (string, int, bool) {
	r.runner = "capped:" + codesText(okCodes) + ":" + strconv.Itoa(maxBytes)
	res := sharedRead(r, func() memoResult {
		out, code, good := gitCapped(r.root, r.env, r.stdin, okCodes, maxBytes, r.args...)
		return memoResult{out, code, good}
	})
	return res.out, res.code, res.ok
}

func codesText(codes []int) string {
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = strconv.Itoa(c)
	}
	return strings.Join(out, ",")
}
