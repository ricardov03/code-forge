package design

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// SyncScope replaces scope with the full plan's unique page ids in plan order.
// It never approves a screen or alters existing screen files or approval locks.
// Equal scope is a byte-preserving no-op, including the existing JSON formatting.
func SyncScope(root string, pages []string) error {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("design_scope_root: design/ must be a directory, not a symlink")
	}
	scope := []string{}
	seen := map[string]bool{}
	for _, page := range pages {
		if !IDPattern.MatchString(page) {
			return fmt.Errorf("design_scope_page: invalid page %q", page)
		}
		if !seen[page] {
			seen[page] = true
			scope = append(scope, page)
		}
	}
	if len(scope) == 0 {
		return fmt.Errorf("design_scope_missing: full plan needs page ids")
	}
	var manifest Manifest
	if err := ReadJSON(root, "design.json", &manifest); err != nil {
		return err
	}
	if slices.Equal(manifest.Scope, scope) {
		return nil
	}
	manifest.Scope = scope
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".design-scope-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(data, '\n'))
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if err = os.Chmod(f.Name(), 0644); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(root, "design.json"))
}
