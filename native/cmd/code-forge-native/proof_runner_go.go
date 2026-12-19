package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/redgreen"
)

// prGoRunner is a built-in fallback, not a configurable adapter: explicit
// proof.runners still win. Keep all package files for compilation, but run only
// top-level tests declared in this file, just as cf-redgreen selects named tests.
func prGoRunner(dir, file, testCase string, hasCase bool) (*prRunner, error) {
	if !strings.HasSuffix(file, "_test.go") {
		return nil, nil
	}
	if hasCase && testCase == "" {
		return nil, prUsage("--test <file>::<case> needs a case name after ::")
	}
	if err := proofRelPath(file, "test.file"); err != nil {
		return nil, err
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file), nil, 0)
	if err != nil {
		return nil, prUsage("Go test file cannot be parsed: " + file)
	}
	names := prGoTestNames(parsed)
	if hasCase {
		if !slices.Contains(names, testCase) {
			return nil, prUsage("Go test case " + testCase + " is not declared in " + file)
		}
		names = []string{testCase}
	}
	if len(names) == 0 {
		return nil, prUsage("Go test file declares no Test functions: " + file)
	}
	sort.Strings(names)
	module := filepath.Dir(filepath.Join(dir, file))
	for {
		if info, err := os.Stat(filepath.Join(module, "go.mod")); err == nil && info.Mode().IsRegular() {
			break
		}
		if module == filepath.Clean(dir) {
			return nil, prUsage("Go test file has no go.mod inside the worktree: " + file)
		}
		parent := filepath.Dir(module)
		if parent == module {
			return nil, prUsage("Go test file has no go.mod inside the worktree: " + file)
		}
		module = parent
	}
	relModule, err := filepath.Rel(dir, module)
	if err != nil {
		return nil, err
	}
	pkg, err := filepath.Rel(module, filepath.Dir(filepath.Join(dir, file)))
	if err != nil {
		return nil, err
	}
	escaped := make([]string, len(names))
	for i, n := range names {
		escaped[i] = regexp.QuoteMeta(n)
	}
	return &prRunner{adapter: "go", goModule: relModule, goNames: names,
		argv: []string{"go", "test", "-count=1", "-trimpath", "-p", "2", "-json", "-run", "^(" + strings.Join(escaped, "|") + ")$", "./" + filepath.ToSlash(pkg)},
		env:  map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GOTOOLCHAIN": "local", "HOME": ""}, timeout: prDefaultTimeoutS * time.Second}, nil
}

// prGoTestNames lists the top-level `func TestX(t *testing.T)` declarations
// go test would run, in file order.
func prGoTestNames(parsed *ast.File) []string {
	names := []string{}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
			continue
		}
		star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		if sel, ok := star.X.(*ast.SelectorExpr); !ok || sel.Sel.Name != "T" {
			continue
		}
		suffix := strings.TrimPrefix(fn.Name.Name, "Test")
		first, _ := utf8.DecodeRuneInString(suffix)
		if suffix != "" && unicode.IsLower(first) {
			continue
		}
		names = append(names, fn.Name.Name)
	}
	return names
}

func (h *prHook) goStep(cwd string, env map[string]string, timeout time.Duration) (*prStep, error) {
	base := filepath.Join(cwd, ".code-forge")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	home, err := os.MkdirTemp(base, "go-proof-home-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(home)
	child := h.runner.childEnv(env)
	// Resolve ordinary caches before replacing HOME, as gates.CleanTestEnv does.
	if child["GOCACHE"] == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			child["GOCACHE"] = filepath.Join(cache, "go-build")
		}
	}
	if child["GOMODCACHE"] == "" {
		gp := env["GOPATH"]
		if gp == "" {
			gp = filepath.Join(env["HOME"], "go")
		}
		if paths := filepath.SplitList(gp); len(paths) > 0 {
			child["GOMODCACHE"] = filepath.Join(paths[0], "pkg", "mod")
		}
	}
	child["HOME"] = home
	run := proofExec(h.runner.argv, filepath.Join(cwd, h.runner.goModule), child, h.runID, timeout)
	report := prGoRead(run, h.runner.goNames)
	return &prStep{run: run, reports: []prReport{report}}, nil
}

// Go's JSON protocol is the same evidence cf-redgreen uses: terminal test
// fail = assertion; panic, build failure, absent/skipped tests = invalid.
// Do not parse failure messages as assertions or accept exit 0 without tests.
func prGoRead(run *proofExecResult, names []string) prReport {
	r := redgreen.Read(run.stdout, run.stderr, names, run.err != "" || run.overflow)
	report := prReport{unreadable: r.Invalid, output: r.Output}
	for _, name := range names {
		switch r.Outcomes[name] {
		case "pass":
			report.tests = append(report.tests, prTest{id: name, status: "passed"})
		case "fail":
			report.tests = append(report.tests, prTest{id: name, status: "failed", kind: "assertion"})
		}
	}
	return report
}

func prGoRed(s *prStep) prRed { return prGoRedWithStubs(s, false) }

func prGoRedWithStubs(s *prStep, stub bool) prRed {
	report := s.reports[0]
	failed, names, ids := prFailures(report.tests, true)
	out := prRed{failed: failed, failedTests: names, failedIDs: ids, output: report.output}
	r := redgreen.Result{Outcomes: map[string]string{}, Invalid: report.unreadable}
	all := []string{}
	for _, test := range report.tests {
		all = append(all, test.id)
		if test.status == "failed" {
			r.Outcomes[test.id] = "fail"
		} else {
			r.Outcomes[test.id] = "pass"
		}
	}
	if s.run.timedOut || s.run.signal != "" {
		r.Invalid = "fatal"
	}
	out.verdict, out.kind = r.Verdict(all, prExitedClean(s.run), stub)
	return out
}
