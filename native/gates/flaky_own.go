package gates

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

// B1211: a test that passes only on a rerun is red when it is one of the
// block's own tests: a test file in the block's diff against its base
// commit (Plan.OwnBase, the block's base_sha), committed or not. A Go test
// is the block's own when a changed _test.go file of its package declares
// it; a rerun test file (node, pest) when it is one of the changed files.
// Tests outside the change keep B798: green with a WARN. With no base, or
// a base Git cannot diff, the block's tests are unknown and B798 applies.

// ownChangedTests is the test files changed or added since base, relative
// to cwd (deleted files left out), or nil when Git cannot tell.
func ownChangedTests(cwd, base string) []string {
	if base == "" || strings.HasPrefix(base, "-") {
		return nil
	}
	top, e := gitx.Run(cwd, "rev-parse", "--show-toplevel")
	if e != nil {
		return nil
	}
	top = strings.TrimSpace(top)
	diff, e := gitx.Run(cwd, "diff", "--name-only", "-z", base)
	if e != nil {
		return nil
	}
	status, e := gitx.Run(cwd, "status", "--porcelain", "-z", "--untracked-files=all")
	if e != nil {
		return nil
	}
	all := strings.Split(diff, "\x00")
	for _, entry := range strings.Split(status, "\x00") {
		if strings.HasPrefix(entry, "?? ") {
			all = append(all, entry[3:])
		}
	}
	abs, _ := filepath.Abs(cwd)
	if real, e := filepath.EvalSymlinks(abs); e == nil {
		abs = real
	}
	if real, e := filepath.EvalSymlinks(top); e == nil {
		top = real
	}
	files := []string{}
	for _, f := range unique(all) {
		if f == "" || !IsTestFile(f) {
			continue
		}
		rel, e := filepath.Rel(abs, filepath.Join(top, filepath.FromSlash(f)))
		if e != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if st, e := os.Lstat(filepath.Join(abs, rel)); e != nil || !st.Mode().IsRegular() {
			continue
		}
		files = append(files, filepath.ToSlash(rel))
	}
	return files
}

var goModule = regexp.MustCompile(`(?m)^module\s+"?([^\s"]+)"?`)

// goImportPath is the import path of the package in dir (absolute), from
// the nearest go.mod at or above it; "" when there is none.
func goImportPath(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if data, e := os.ReadFile(filepath.Join(d, "go.mod")); e == nil {
			m := goModule.FindSubmatch(data)
			if m == nil {
				return ""
			}
			rel, e := filepath.Rel(d, dir)
			if e != nil {
				return ""
			}
			if rel == "." {
				return string(m[1])
			}
			return path.Join(string(m[1]), filepath.ToSlash(rel))
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// OwnFlakyGo is the names of the Go tests that a changed or added _test.go
// file (since base) declares as a top-level function, in one of pkgs (the
// go test import paths; a file outside any module matches by name only).
func OwnFlakyGo(cwd, base string, names, pkgs []string) []string {
	files := ownChangedTests(cwd, base)
	if len(files) == 0 {
		return nil
	}
	own := []string{}
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			continue
		}
		file := filepath.Join(cwd, filepath.FromSlash(f))
		abs, _ := filepath.Abs(filepath.Dir(file))
		if pkg := goImportPath(abs); pkg != "" && !Has(pkgs, pkg) {
			continue
		}
		parsed, e := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if e != nil {
			continue
		}
		for _, name := range goTopTests(parsed) {
			if Has(names, name) {
				own = append(own, name)
			}
		}
	}
	return unique(own)
}

// goTopTests is the top-level functions (no receiver) a test file declares.
func goTopTests(f *ast.File) []string {
	names := []string{}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
			names = append(names, fn.Name.Name)
		}
	}
	return names
}

// OwnFlakyFiles is the rerun test files (relative to cwd) that are changed
// or added since base.
func OwnFlakyFiles(cwd, base string, files []string) []string {
	changed := ownChangedTests(cwd, base)
	own := []string{}
	for _, f := range files {
		if Has(changed, filepath.ToSlash(f)) {
			own = append(own, f)
		}
	}
	return own
}

// flakyOwnRed turns a gate result that passed only on its reruns red when
// any of its flaky tests is the block's own (B1211). code is the gate's
// code before the reruns.
func flakyOwnRed(r *ledger.Object, cwd, base string, code any) {
	if base == "" || r.Get("ok") != true {
		return
	}
	flaky, _ := r.Get("flaky").([]string)
	if len(flaky) == 0 {
		return
	}
	var own []string
	var pkgs []string
	if tests, ok := r.Get("flaky_tests").([]any); ok && len(tests) > 0 {
		if first, ok := tests[0].(ledger.Object); ok {
			pkgs, _ = first.Get("packages").([]string)
		}
		own = OwnFlakyGo(cwd, base, flaky, pkgs)
	} else {
		own = OwnFlakyFiles(cwd, base, flaky)
	}
	if len(own) == 0 {
		return
	}
	tests := []any{}
	for _, name := range own {
		tests = append(tests, ledger.Object{{Key: "test", Value: name}, {Key: "packages", Value: pkgs}})
	}
	for _, k := range []string{"flaky", "flaky_tests", "flaky_load", "flaky_rerun"} {
		r.Delete(k)
	}
	r.Set("ok", false)
	r.Set("code", code)
	r.Set("reason", "flaky-own-test")
	r.Set("flaky_own", own)
	r.Set("flaky_own_tests", tests)
	r.Set("message", FlakyOwnMessage(own))
}

// FlakyOwnMessage is the red's text for the block's own flaky tests.
func FlakyOwnMessage(own []string) string {
	return "flaky test " + strings.Join(own, ", ") + " is in the block's own changed tests: it failed, then passed on rerun; the gate is red. Fix the test, or prove it stable, before the block lands (B1211)"
}
