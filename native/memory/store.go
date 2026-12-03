package memory

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
)

// Lesson is one short, portable JSONL record. Handwritten records are protected
// from automated aging; context.lessons is separate and is never written here.
type Provenance struct {
	Run         string `json:"run"`
	Block       string `json:"block"`
	Fingerprint string `json:"fingerprint"`
}

type Lesson struct {
	Provenance  []Provenance   `json:"provenance,omitempty"`
	Generated   bool           `json:"generated,omitempty"`
	Occurrences map[string]int `json:"occurrences,omitempty"`
	ID          string         `json:"id"`
	Text        string         `json:"text"`
	Files       []string       `json:"files"`
	Tags        []string       `json:"tags"`
	SourceEvent string         `json:"source_event"`
	Created     string         `json:"created"`
	Hits        int            `json:"hits"`
	Handwritten bool           `json:"handwritten,omitempty"`
}

type JSONStore struct{ Root string }

func Open(root string) *JSONStore { return &JSONStore{Root: root} }

var _ Store = (*JSONStore)(nil)

func cleanList(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	n := 0
	for _, s := range out {
		if n == 0 || out[n-1] != s {
			out[n] = s
			n++
		}
	}
	return out[:n]
}
func lineText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
func normalize(lessons []Lesson) ([]Lesson, error) {
	out := append([]Lesson{}, lessons...)
	for i := range out {
		l := &out[i]
		if strings.TrimSpace(l.ID) == "" || !lineText(l.ID) {
			return nil, fmt.Errorf("memory: lesson id must be a nonblank single line")
		}
		if strings.TrimSpace(l.Text) == "" || utf8.RuneCountInString(l.Text) > 200 || !lineText(l.Text) {
			return nil, fmt.Errorf("memory: lesson %s text must be one line of 1 to 200 characters", l.ID)
		}
		if l.Hits < 0 || !lineText(l.SourceEvent) || l.SourceEvent == "" {
			return nil, fmt.Errorf("memory: lesson %s has invalid source or hits", l.ID)
		}
		if _, err := time.Parse(time.RFC3339Nano, l.Created); err != nil {
			return nil, fmt.Errorf("memory: lesson %s has invalid created time", l.ID)
		}
		l.Files = cleanList(l.Files)
		l.Tags = cleanList(l.Tags)
		for _, s := range append(append([]string{}, l.Files...), l.Tags...) {
			if !lineText(s) {
				return nil, fmt.Errorf("memory: lesson %s has a multiline file or tag", l.ID)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	for i := 1; i < len(out); i++ {
		if out[i].ID == out[i-1].ID {
			return nil, fmt.Errorf("memory: duplicate lesson id %s", out[i].ID)
		}
	}
	return out, nil
}

// path refuses symlinked state, so project memory cannot read or overwrite a
// different project's lessons through an accidentally committed link.
func (s *JSONStore) path(name string) (string, error) {
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return "", err
	}
	// A linked worktree has a gitfile. Ordinary projects keep their existing
	// location; linked worktrees share the primary worktree's memory only.
	if st, statErr := os.Lstat(filepath.Join(root, ".git")); statErr == nil && st.Mode().IsRegular() {
		common, err := gitx.Run(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return "", err
		}
		common = strings.TrimSpace(common)
		if filepath.Base(common) == ".git" {
			root = filepath.Dir(common)
		} else {
			// Separate git directories need the primary worktree reported by Git.
			listing, err := gitx.Run(root, "worktree", "list", "--porcelain")
			if err != nil {
				return "", err
			}
			first, _, _ := strings.Cut(listing, "\n")
			if !strings.HasPrefix(first, "worktree ") {
				return "", fmt.Errorf("memory: primary worktree not found")
			}
			root = strings.TrimPrefix(first, "worktree ")
		}
	}
	cur := root
	for _, part := range []string{".code-forge", "memory", name} {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("memory: symlinks are not allowed")
		}
		if part != name && !st.IsDir() {
			return "", fmt.Errorf("memory: state parent is not a directory")
		}
		if part == name && !st.Mode().IsRegular() {
			return "", fmt.Errorf("memory: state must be a regular file")
		}
	}
	return cur, nil
}
func (s *JSONStore) Lessons() ([]Lesson, error) {
	file, err := s.path("lessons.jsonl")
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return []Lesson{}, nil
	}
	if err != nil {
		return nil, err
	}
	lessons := []Lesson{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 8<<20)
	for scanner.Scan() {
		var l Lesson
		if err := json.Unmarshal(scanner.Bytes(), &l); err != nil {
			return nil, fmt.Errorf("memory: invalid lesson JSON: %w", err)
		}
		lessons = append(lessons, l)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return normalize(lessons)
}
func (s *JSONStore) Update(fn func([]Lesson) ([]Lesson, error)) error {
	file, err := s.path("lessons.jsonl")
	if err != nil {
		return err
	}
	return filelock.WithLock("memory:"+file, func() error {
		old, err := s.Lessons()
		if err != nil {
			return err
		}
		next, err := fn(old)
		if err != nil {
			return err
		}
		next, err = normalize(next)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		for _, l := range next {
			if err := enc.Encode(l); err != nil {
				return err
			}
		}
		before, err := os.ReadFile(file)
		if err == nil && bytes.Equal(before, buf.Bytes()) {
			return nil
		}
		return s.write("lessons.jsonl", buf.Bytes())
	}, filelock.Options{})
}
func (s *JSONStore) write(name string, raw []byte) error {
	file, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".memory-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
