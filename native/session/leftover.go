package session

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

// B1415: a coder session that ends unavailable can leave half-done edits. The
// next session in the same tree is told which files changed meanwhile.

const (
	leftoverMaxFiles = 50          // names in the note and the row
	leftoverMaxBytes = 8 * 1024    // of those names together
	leftoverHashMax  = 1024 * 1024 // a larger file is compared by size and time
)

// leftoverFile is one file that differs from HEAD; two equal values mean that
// the file did not change.
type leftoverFile struct {
	mode os.FileMode
	size int64
	// text is the content's hash, a link's target or a submodule's state; for
	// a large file its time of change.
	text string
}

type leftoverTree struct {
	head  string // "" before the first commit
	files map[string]leftoverFile
}

// leftovers watches the tree of one coder Spawn. A nil *leftovers (another
// role, a background session) does nothing.
type leftovers struct {
	cwd    string
	before leftoverTree
	err    error // the last snapshot's failure
	told   bool  // one stderr line for each Spawn
	paths  map[string]bool
}

func newLeftovers(o Opts) *leftovers {
	if o.Role != "coder" || o.Background {
		return nil
	}
	return &leftovers{cwd: o.Cwd, paths: map[string]bool{}}
}

// start reads the tree before a session. A failure is kept for stopped.
func (l *leftovers) start() {
	if l != nil {
		l.before, l.err = leftoverRead(l.cwd)
	}
}

// stopped adds what changed since start, once another session will follow.
func (l *leftovers) stopped(deps Deps) {
	if l == nil {
		return
	}
	err := l.err
	if err == nil {
		var after leftoverTree
		if after, err = leftoverRead(l.cwd); err == nil {
			err = l.add(after)
		}
	}
	if err != nil {
		l.warn(deps, err)
	}
}

func (l *leftovers) warn(deps Deps, err error) {
	if !l.told {
		l.told = true
		line, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
		deps.stderr("cannot tell the next coder session which files this one changed: " + line + "\n")
	}
}

func (l *leftovers) add(after leftoverTree) error {
	var changed []string
	for p, f := range after.files {
		if old, ok := l.before.files[p]; !ok || old != f {
			changed = append(changed, p)
		}
	}
	for p := range l.before.files {
		if _, ok := after.files[p]; !ok {
			changed = append(changed, p)
		}
	}
	if after.head != l.before.head && after.head != "" {
		args := []string{"diff-tree", "-r", "--name-only", "--no-renames", "-z", l.before.head, after.head}
		if l.before.head == "" {
			args = []string{"ls-tree", "-r", "--full-tree", "--name-only", "-z", after.head}
		}
		out, err := leftoverGit(l.cwd, args...)
		if err != nil {
			return err
		}
		changed = append(changed, strings.Split(out, "\x00")...)
	}
	for _, p := range changed {
		// code-forge's own files are not the coder's work
		if p != "" && !strings.HasPrefix(p, ".code-forge/") {
			l.paths[p] = true
		}
	}
	return nil
}

// tell is o for the next session: the same options, or with the note after
// the prompt's own text and the list in the session row.
func (l *leftovers) tell(o Opts, deps Deps) Opts {
	if l == nil || len(l.paths) == 0 {
		return o
	}
	var text string
	if o.CoderPrompt != nil {
		text = *o.CoderPrompt
	} else {
		data, err := os.ReadFile(o.PromptPath)
		if err != nil {
			l.warn(deps, err)
			return o
		}
		text = string(data)
	}
	all := make([]string, 0, len(l.paths))
	for p := range l.paths {
		all = append(all, p)
	}
	sort.Strings(all)
	var note strings.Builder
	note.WriteString("\n\n## Files from an earlier session\n\nAn earlier coder session on this task stopped early. These files changed while it ran, so they can hold half-done work. Read them before you edit. Paths start at the top folder of the repository.\n\n")
	named, size := []any{}, 0
	for _, p := range all {
		if size += len(p); len(named) == leftoverMaxFiles || size > leftoverMaxBytes {
			break
		}
		named = append(named, p)
		note.WriteString("- " + strconv.Quote(p) + "\n")
	}
	o.RowExtra = append(ledger.Object{}, o.RowExtra...)
	o.RowExtra.Set("leftover_files", named)
	if more := len(all) - len(named); more > 0 {
		fmt.Fprintf(&note, "\nand %d more. `git status` and `git log` show them.\n", more)
		o.RowExtra.Set("leftover_more", float64(more))
	}
	text += note.String()
	o.CoderPrompt = &text
	return o
}

// leftoverGit keeps the user's own git configuration, so that a global ignore
// file counts, and takes no lock that could get in a session's way.
func leftoverGit(cwd string, args ...string) (string, error) {
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	return gitx.WithEnv(cwd, env, append([]string{"-c", "core.fsmonitor=false"}, args...)...)
}

func leftoverRead(cwd string) (leftoverTree, error) {
	tree := leftoverTree{files: map[string]leftoverFile{}}
	top, err := leftoverGit(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return tree, err
	}
	top = strings.TrimSuffix(top, "\n")
	out, err := leftoverGit(cwd, "status", "--porcelain=v2", "--branch", "--untracked-files=all", "--no-renames", "-z")
	if err != nil {
		return tree, err
	}
	for _, line := range strings.Split(out, "\x00") {
		if oid, ok := strings.CutPrefix(line, "# branch.oid "); ok && oid != "(initial)" {
			tree.head = oid
		}
		// the fields before the path: git-status(1), "Porcelain Format Version 2"
		fields := map[byte]int{'1': 8, 'u': 10, '?': 1}
		if line == "" || fields[line[0]] == 0 {
			continue
		}
		n := fields[line[0]]
		parts := strings.SplitN(line, " ", n+1)
		if len(parts) != n+1 {
			return tree, fmt.Errorf("git status: unexpected line %q", line)
		}
		sub := ""
		if n > 1 && strings.HasPrefix(parts[2], "S") {
			sub = parts[2]
		}
		tree.files[parts[n]] = leftoverStat(filepath.Join(top, parts[n]), sub)
	}
	return tree, nil
}

// leftoverStat describes a file; the zero value is a file that is not there.
func leftoverStat(path, sub string) leftoverFile {
	st, err := os.Lstat(path)
	if err != nil {
		return leftoverFile{}
	}
	f := leftoverFile{mode: st.Mode(), text: sub}
	switch {
	case st.IsDir(): // a submodule, or a repository inside this one
	case st.Mode()&os.ModeSymlink != 0:
		f.text, _ = os.Readlink(path)
	default:
		f.size, f.text = st.Size(), st.ModTime().String()
		if st.Mode().IsRegular() && f.size <= leftoverHashMax {
			if file, err := os.Open(path); err == nil {
				h := sha256.New()
				if _, err := io.Copy(h, file); err == nil {
					f.text = string(h.Sum(nil))
				}
				file.Close()
			}
		}
	}
	return f
}
