package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// A pack manifest marks shipped input, even when a template has a test name.
// Actual coverage is established separately by reverting this asset alone.
// Go test files remain runner tests, never shipped inputs to the Go runner.
func proofPackAsset(dir, file string) bool {
	if strings.HasSuffix(file, "_test.go") {
		return false
	}
	root := filepath.Clean(dir)
	for at := filepath.Dir(filepath.Join(root, file)); at != root; at = filepath.Dir(at) {
		if info, err := os.Lstat(filepath.Join(at, "pack.yml")); err == nil && info.Mode().IsRegular() {
			return true
		}
		if parent := filepath.Dir(at); parent == at {
			break
		}
	}
	return false
}

// Do not let a failure in another source prove an unread pack template. This
// uses the same journal, assertion classifier and GREEN check as the main run,
// with all other sources at tip. It also handles assets absent from the base.
func (rg *proofRG) provenPackAssets(workDir string) (map[string]bool, error) {
	covered := map[string]bool{}
	for _, asset := range rg.packSources {
		single := *rg
		single.mechanism = "revert"
		single.sources, single.setup = []string{asset}, nil
		result, err := single.redGreen(workDir, io.Discard)
		if err != nil {
			return nil, err
		}
		if result.proven && result.red.kind == "assertion" {
			covered[asset] = true
		}
	}
	return covered, nil
}
