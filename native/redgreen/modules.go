package redgreen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// GoEnv fixes module inputs for proof builds and type discovery. Readonly
// module mode ignores stale vendor trees and refuses missing requirements or
// sums. Dependencies must already be cached or supplied by local replacements.
// Ambient -modfile, workspace and proxy settings cannot change the proof.
func GoEnv(env []string) []string {
	pinned := []string{"GOFLAGS=-trimpath -mod=readonly", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOENV=off"}
	out := make([]string, 0, len(env)+len(pinned))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		keep := true
		for _, pin := range pinned {
			if strings.HasPrefix(pin, key+"=") {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, entry)
		}
	}
	return append(out, pinned...)
}

// Module requirements are inputs, not implementation under test. The temporary
// base compiles against the tip's exact module files, including an absent sum.
func tipModules(base, tip string) error {
	if filepath.Clean(base) == filepath.Clean(tip) {
		return nil
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(tip, name))
		if errors.Is(err, os.ErrNotExist) && name == "go.sum" {
			if err := os.Remove(filepath.Join(base, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := os.MkdirAll(base, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(base, name), data, 0644); err != nil {
			return err
		}
	}
	return nil
}
