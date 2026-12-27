package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
)

const goldenPattern = "native/*/testdata/*_golden.json"

// Files that choose the packages or the compiler behind every golden.
var moduleFiles = []string{"go.work", "native/go.work", "native/go.mod", "native/go.sum", "native/vendor/modules.txt"}

// goldensOfInputs returns the goldens whose regeneration can differ because of
// the changed files. A changed golden is not an input here: verify selects it
// by its own path. All rules use folders, names and patterns, never a list of
// files that exist now, so a deleted or renamed file is an input too.
func goldensOfInputs(root string, changed []string) ([]string, error) {
	goldens, err := fs.Glob(os.DirFS(root), goldenPattern)
	if err != nil {
		return nil, err
	}
	fixtures := slices.DeleteFunc(slices.Clone(changed), func(file string) bool { return !strings.Contains(file, "/testdata/") })
	readers, err := goldenReaders(root, append(fixtures, goldens...))
	if err != nil {
		return nil, err
	}
	isTest := func(file string) bool { return strings.HasSuffix(file, "_test.go") }
	var selected []string
	read := map[string][]string{}
	for _, golden := range goldens {
		// The change can have removed the last test that reads the golden.
		// Selected, it gets the error for a golden without a reader.
		if len(readers[golden]) == 0 && slices.ContainsFunc(changed, isTest) {
			selected = append(selected, golden)
		}
		for pkg := range readers[golden] {
			read[pkg] = append(read[pkg], golden)
		}
	}
	for pkg, names := range read {
		isInput, err := packageInputs(root, pkg)
		if err != nil {
			return nil, fmt.Errorf("read the inputs of %s: %w", strings.Join(names, ", "), err)
		}
		if slices.ContainsFunc(changed, func(file string) bool { return isInput(file) || len(readers[file][pkg]) > 0 }) {
			selected = append(selected, names...)
		}
	}
	return selected, nil
}

// packageInputs asks Go for the packages that the tests of pkg are built from
// and returns the rule that says if a file of the repository belongs to them.
func packageInputs(root, pkg string) (func(file string) bool, error) {
	cmd := exec.Command("go", "list", "-deps", "-test", "-json=Dir,EmbedPatterns,TestEmbedPatterns,XTestEmbedPatterns", "./"+filepath.ToSlash(pkg))
	cmd.Dir = filepath.Join(root, "native")
	// With PWD, Go prints folders below root also when root is behind a link.
	cmd.Env = append(gitx.ChildEnv(), "GOTOOLCHAIN=local", "PWD="+cmd.Dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list ./%s: %w: %s", pkg, err, &stderr)
	}
	own := path.Join("native", filepath.ToSlash(pkg))
	embeds := map[string][]string{}
	for dec := json.NewDecoder(bytes.NewReader(data)); ; {
		var dep struct {
			Dir                                                  string
			EmbedPatterns, TestEmbedPatterns, XTestEmbedPatterns []string
		}
		if err := dec.Decode(&dep); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list ./%s: %w", pkg, err)
		}
		// A folder of the Go installation gets a path that no changed file has.
		dir, _ := filepath.Rel(root, dep.Dir)
		dir = filepath.ToSlash(dir)
		embeds[dir] = append(embeds[dir], dep.EmbedPatterns...)
		if dir == own {
			embeds[dir] = append(append(embeds[dir], dep.TestEmbedPatterns...), dep.XTestEmbedPatterns...)
		}
	}
	if _, ok := embeds[own]; !ok {
		return nil, fmt.Errorf("go list ./%s does not name %s", pkg, own)
	}
	return func(file string) bool {
		if slices.Contains(moduleFiles, file) {
			return true
		}
		// Go through the file and the folders above it: each can be named by an
		// embed pattern of a package that lies higher.
		for name := file; name != "."; name = path.Dir(name) {
			for dir, patterns := range embeds {
				rel, ok := strings.CutPrefix(name, dir+"/")
				if !ok {
					continue
				}
				source := name == file && !strings.Contains(rel, "/") && !strings.HasSuffix(rel, ".md") && (dir == own || !strings.HasSuffix(rel, "_test.go"))
				embedded := slices.ContainsFunc(patterns, func(pattern string) bool {
					ok, _ := path.Match(strings.TrimPrefix(pattern, "all:"), rel)
					return ok
				})
				if source || embedded || rel == "testdata" {
					return true
				}
			}
		}
		return false
	}, nil
}
