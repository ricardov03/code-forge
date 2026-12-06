// Package reviewcache stores authenticated, pass-only review evidence in a repository.
package reviewcache

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/sign"
)

// Fields is the complete identity of an approval. Context also covers peer bytes.
type Fields struct {
	Content    string `json:"content"`
	Hunks      string `json:"hunks"`
	Lens       string `json:"lens"`
	Reviewer   string `json:"reviewer"`
	Context    string `json:"context"`
	Acceptance string `json:"acceptance"`
}

func (f Fields) Key() string {
	// Hash exactly the JSON map read by Get, independent of struct field order.
	return config.Hash(map[string]any{"content": f.Content, "hunks": f.Hunks, "lens": f.Lens, "reviewer": f.Reviewer, "context": f.Context, "acceptance": f.Acceptance})
}

// Epoch invalidates all prior entries when configuration or project rules change.
func (f Fields) Epoch() string { return config.Hash([]string{f.Reviewer, f.Context}) }

// Store keeps its entries and its signing key in Dir when set (B1234: the
// staged per-file cache in the git common dir, shared by every worktree),
// else in <Root>/.code-forge/review-cache.
type Store struct{ Root, Dir string }

func (s Store) dir() string {
	if s.Dir != "" {
		return s.Dir
	}
	return filepath.Join(s.Root, ".code-forge", "review-cache")
}
func (s Store) key() ([]byte, error) {
	if err := os.MkdirAll(s.dir(), 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(s.dir(), "key")
	key, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if os.IsExist(e) {
			return os.ReadFile(path)
		}
		if e != nil {
			return nil, e
		}
		_, err = f.Write(key)
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, os.ErrInvalid
	}
	return key, nil
}
func (s Store) path(f Fields) string { return filepath.Join(s.dir(), f.Epoch(), f.Key()+".json") }

// Put accepts only an authentic approval from the source run. Cache entries are
// signed with a repository key so a later run need not load the source run key.
func (s Store) Put(f Fields, row map[string]any, runKey []byte) error {
	valid, err := sign.VerifyRow(row, runKey)
	if err != nil || !valid.OK || row["event"] != "review.approved" || row["content_hash"] != f.Content || row["source"] == "cache" {
		return os.ErrInvalid
	}
	key, err := s.key()
	if err != nil {
		return err
	}
	entry, err := sign.SignRow(map[string]any{"fields": f, "key": f.Key(), "epoch": f.Epoch(), "from": row}, key)
	if err != nil {
		return err
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	path := s.path(f)
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".entry-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func (s Store) Get(f Fields) (map[string]any, bool) {
	data, err := os.ReadFile(s.path(f))
	if err != nil {
		return nil, false
	}
	var entry map[string]any
	if json.Unmarshal(data, &entry) != nil {
		return nil, false
	}
	key, err := s.key()
	if err != nil {
		return nil, false
	}
	valid, err := sign.VerifyRow(entry, key)
	if err != nil || !valid.OK || entry["key"] != f.Key() || entry["epoch"] != f.Epoch() || config.Hash(entry["fields"]) != f.Key() {
		return nil, false
	}
	row, ok := entry["from"].(map[string]any)
	return row, ok && row["event"] == "review.approved" && row["content_hash"] == f.Content
}
