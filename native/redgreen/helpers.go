package redgreen

import (
	"bytes"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Only dependencies reached exclusively through the tested package's tests may
// execute tip implementations. Include both trees' product imports so removing
// an import at tip cannot turn a base product dependency into a test helper.
func testHelpers(base, tip, pkg, module string) (map[string]bool, error) {
	product, tests := map[string]bool{}, map[string]bool{}
	var visit func(string, map[string]bool) error
	visit = func(rel string, seen map[string]bool) error {
		if seen[rel] {
			return nil
		}
		seen[rel] = true
		for _, root := range []string{base, tip} {
			sources, err := readSources(token.NewFileSet(), filepath.Join(root, rel), false)
			if err != nil {
				return err
			}
			for _, src := range sources {
				for _, imp := range src.file.Imports {
					path, _ := strconv.Unquote(imp.Path.Value)
					if dep, ok := localPackage(path, module); ok {
						if err := visit(dep, seen); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	}
	if err := visit(pkg, product); err != nil {
		return nil, err
	}
	sources, err := readTests(token.NewFileSet(), filepath.Join(tip, pkg))
	if err != nil {
		return nil, err
	}
	for _, src := range sources {
		for _, imp := range src.file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if dep, ok := localPackage(path, module); ok {
				if err := visit(dep, tests); err != nil {
					return nil, err
				}
			}
		}
	}
	helpers := map[string]bool{}
	for rel := range tests {
		if product[rel] {
			continue
		}
		sources, err := readSources(token.NewFileSet(), filepath.Join(base, rel), false)
		if err != nil {
			return nil, err
		}
		if len(sources) == 0 {
			helpers[rel] = true
		}
	}
	return helpers, nil
}

func localPackage(path, module string) (string, bool) {
	if path == module {
		return ".", true
	}
	if strings.HasPrefix(path, module+"/") {
		return filepath.FromSlash(strings.TrimPrefix(path, module+"/")), true
	}
	return "", false
}

func (s *Stubs) mkdir(dir, base string) error {
	for d := dir; d != base && strings.HasPrefix(d, base+string(filepath.Separator)); d = filepath.Dir(d) {
		if _, err := os.Stat(d); os.IsNotExist(err) {
			s.dirs = append(s.dirs, d)
		} else {
			break
		}
	}
	return os.MkdirAll(dir, 0755)
}

// Copy package sources and resources (including embed assets), but let the
// dependency graph decide each nested package independently. Never overwrite a
// base file, follow symlinks, or retain copied files after the proof.
func (s *Stubs) copyHelper(base, tip, rel string) error {
	src := filepath.Join(tip, rel)
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		sub, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != src {
				entries, err := os.ReadDir(path)
				if err != nil {
					return err
				}
				for _, e := range entries {
					if e.Name() == "go.mod" || strings.HasSuffix(e.Name(), ".go") {
						return filepath.SkipDir
					}
				}
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("test helper contains non-regular file: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dest := filepath.Join(base, rel, sub)
		if existing, err := os.ReadFile(dest); err == nil {
			if bytes.Equal(existing, data) {
				return nil
			}
			return fmt.Errorf("test helper conflicts with base file: %s", dest)
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := s.mkdir(filepath.Dir(dest), base); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			return err
		}
		s.files = append(s.files, dest)
		_, err = f.Write(data)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}
