// Package testenv builds disposable CI-like environments for test children.
package testenv

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// New gives test children a disposable HOME and CI-like Git/Go
// configuration while retaining explicit caches and ordinary cache defaults.
func New(env []string) ([]string, func(), error) {
	vars := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "GIT_") {
			vars[k] = v
		}
	}
	// Resolve cache defaults before HOME changes, so worktrees share Go's cache.
	if vars["GOCACHE"] == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			vars["GOCACHE"] = filepath.Join(cache, "go-build")
		}
	}
	if vars["GOMODCACHE"] == "" {
		gp := vars["GOPATH"]
		if gp == "" {
			if home, err := os.UserHomeDir(); err == nil {
				gp = filepath.Join(home, "go")
			}
		}
		if paths := filepath.SplitList(gp); len(paths) > 0 {
			vars["GOMODCACHE"] = filepath.Join(paths[0], "pkg", "mod")
		}
	}
	home, err := os.MkdirTemp("", "code-forge-test-home-")
	if err != nil {
		return nil, nil, err
	}
	vars["HOME"], vars["GIT_CONFIG_GLOBAL"], vars["GIT_CONFIG_NOSYSTEM"], vars["GOTOOLCHAIN"] = home, "/dev/null", "1", "local"
	out := make([]string, 0, len(vars))
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out, func() { _ = os.RemoveAll(home) }, nil
}
