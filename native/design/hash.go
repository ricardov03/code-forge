package design

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const BuildHashMarker = "code-forge-design-input-sha256:"

type FileHash struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func HashFiles(root string, files []string) ([]FileHash, string, error) {
	files = append([]string{}, files...)
	sort.Strings(files)
	entries := []FileHash{}
	sum := sha256.New()
	for _, file := range files {
		target, err := Resolve(root, file)
		if err != nil {
			return nil, "", err
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return nil, "", err
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(data))
		entries = append(entries, FileHash{Path: file, SHA256: hash})
		fmt.Fprintf(sum, "%s\x00%s\n", file, hash)
	}
	return entries, fmt.Sprintf("%x", sum.Sum(nil)), nil
}

// InputHash hashes all design inputs except the generated root index.html.
// The builder embeds BuildHashMarker followed by this hash in that HTML.
func InputHash(root string) (string, error) {
	files := []string{}
	err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "index.html" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(file)
			if err != nil {
				return err
			}
			info, err := os.Stat(target)
			if err != nil {
				return err
			}
			if info.IsDir() {
				return fmt.Errorf("%s: symlink directory refused", rel)
			}
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return "", err
	}
	_, hash, err := HashFiles(root, files)
	return hash, err
}

func checkGallery(root, hash string) error {
	file := filepath.Join(root, "index.html")
	if _, err := os.Lstat(file); os.IsNotExist(err) {
		return nil
	}
	target, err := Resolve(root, "index.html")
	if err != nil {
		return err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if hash == "" || !strings.Contains(string(data), BuildHashMarker+hash) {
		return fmt.Errorf("stale index.html: rebuild the gallery (build input hash changed)")
	}
	return nil
}
