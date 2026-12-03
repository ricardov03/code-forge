// Package gates implements the native built-in gate runner and scope expansion.
package gates

import (
	"crypto/sha256"
	"fmt"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func Strings(v any) []string {
	out := []string{}
	if a, ok := v.([]any); ok {
		for _, v := range a {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
func Has(a []string, s string) bool {
	for _, v := range a {
		if v == s {
			return true
		}
	}
	return false
}

var testName = regexp.MustCompile(`\.(test|spec)\.[^/]+$|Test\.php$|_test\.go$|^test_.*\.py$`)

// InTestTree reports a path that belongs to the tests: a test file, or any
// file under a test/, tests/, __tests__ or spec/ folder (a helper, fixture or
// script). It classifies a change; it never picks a file to run (B394).
func InTestTree(p string) bool {
	parts := strings.Split(p, "/")
	for _, d := range parts[:len(parts)-1] {
		if Has([]string{"test", "tests", "__tests__", "spec"}, d) {
			return true
		}
	}
	return testName.MatchString(parts[len(parts)-1])
}

// InChangedTestTree is InTestTree plus Swift *Tests.swift files. Node's
// changed-scope filter deliberately adds Swift, but not *_test.py.
func InChangedTestTree(p string) bool {
	return InTestTree(p) || strings.HasSuffix(p, "Tests.swift")
}

// IsTestFile reports a file a test runner runs as a test, by its name only
// (foo.test.mjs, foo.spec.ts, FooTest.php, foo_test.go, test_foo.py,
// foo_test.py, FooTests.swift). A helper, fixture or script under test/ is not
// one: a change to it selects the tests that import or name it (B394).
func IsTestFile(p string) bool {
	base := path.Base(p)
	return testName.MatchString(base) || strings.HasSuffix(base, "Tests.swift") || strings.HasSuffix(base, "_test.py")
}

type Scope struct {
	Kind, Reason               string
	Report                     string
	Files, Changed, Dependents []string
}

func (s Scope) Fields(dependents bool) ledger.Object {
	o := ledger.Object{{Key: "scope", Value: s.Kind}}
	if s.Report != "" {
		o.Set("scope", s.Report)
	}
	if s.Kind == "full" {
		o.Set("reason", s.Reason)
	} else {
		o.Set("test_count", len(s.Files))
		if s.Kind == "changed" && dependents {
			o.Set("dependents", s.Dependents)
		}
		if s.Reason != "" {
			o.Set("reason", s.Reason)
		}
	}
	return o
}
func List(cwd string) ([]string, error) {
	out, e := gitx.Run(cwd, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if e != nil {
		return nil, e
	}
	set := map[string]bool{}
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			set[f] = true
		}
	}
	a := []string{}
	for f := range set {
		a = append(a, f)
	}
	gitx.SortStrings(a)
	return a, nil
}
func Count(entries []any, kinds ledger.Object, listed []string) int {
	covered := map[string]bool{}
	missing := 0
	for _, entry := range entries {
		hit := false
		for _, f := range listed {
			if owned.OwnsFile([]any{entry}, kinds, f) {
				covered[f] = true
				hit = true
			}
		}
		if !hit {
			missing++
		}
	}
	return len(covered) + missing
}
func TestScope(block ledger.Object, listed []string, threshold int) Scope {
	entries, _ := block.Get("owned_files").([]any)
	kinds, _ := block.Get("owned_kinds").(ledger.Object)
	return TestScopeCount(block, Count(entries, kinds, listed), threshold)
}

func TestScopeCount(block ledger.Object, count, threshold int) Scope {
	if count > threshold {
		return Scope{Kind: "full", Reason: "threshold"}
	}
	files := Strings(block.Get("test_files"))
	if len(files) == 0 {
		for _, f := range Strings(block.Get("owned_files")) {
			if owned.IsExactEntry(f) && !strings.HasSuffix(f, "/") && IsTestFile(f) {
				files = append(files, f)
			}
		}
	}
	if len(files) == 0 {
		return Scope{Kind: "full", Reason: "no_tests"}
	}
	return Scope{Kind: "related", Files: files}
}
func SafeFile(f string) bool {
	if f == "" || strings.HasPrefix(f, "-") || filepath.IsAbs(f) || strings.ContainsAny(f, "\\\x00") {
		return false
	}
	for _, s := range strings.Split(f, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return !regexp.MustCompile(`[\x00-\x1f]`).MatchString(f)
}

var scopeHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

// TextOnlyScope excludes test inputs and declared test obligations. Without a
// baseline, every exact owned entry must qualify, including missing files.
func TextOnlyScope(old map[string]any, current ledger.Object, block ledger.Object, listed []string) (Scope, bool) {
	s := Scope{Kind: "changed", Reason: "text_only", Files: []string{}, Changed: []string{}, Dependents: []string{}}
	if current == nil || len(old) > 200 || len(Strings(block.Get("test_files"))) > 0 {
		return s, false
	}
	entries, _ := block.Get("owned_files").([]any)
	kinds, _ := block.Get("owned_kinds").(ledger.Object)
	keys := map[string]bool{}
	if old == nil {
		for _, entry := range entries {
			file, ok := entry.(string)
			if !ok || !owned.IsExactEntry(file) || !SafeFile(file) {
				return s, false
			}
			keys[file] = true
		}
	}
	for file, value := range old {
		hash, ok := value.(string)
		if !SafeFile(file) || !owned.OwnsFile(entries, kinds, file) || !ok || !scopeHash.MatchString(hash) {
			return s, false
		}
		keys[file] = true
	}
	for _, file := range current {
		keys[file.Key] = true
	}
	changed := 0
	for file := range keys {
		if old != nil && old[file] == current.Get(file) {
			continue
		}
		if !SafeFile(file) || InChangedTestTree(file) {
			return s, false
		}
		switch filepath.Ext(file) {
		case ".md", ".mdx", ".txt", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp":
		default:
			return s, false
		}
		changed++
		if Has(listed, file) {
			s.Changed = append(s.Changed, file)
		}
	}
	sort.Strings(s.Changed)
	return s, changed > 0
}

func Baseline(cwd string, block ledger.Object, listed []string) ledger.Object {
	entries, _ := block.Get("owned_files").([]any)
	kinds, _ := block.Get("owned_kinds").(ledger.Object)
	files := ledger.Object{}
	root, e := filepath.EvalSymlinks(cwd)
	if e != nil {
		return nil
	}
	for _, f := range listed {
		if !owned.OwnsFile(entries, kinds, f) {
			continue
		}
		if !SafeFile(f) {
			return nil
		}
		p := filepath.Join(root, f)
		st, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || !st.Mode().IsRegular() || len(files) >= 200 {
			return nil
		}
		r, e := filepath.EvalSymlinks(p)
		if e != nil || !strings.HasPrefix(r, root+string(filepath.Separator)) {
			return nil
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return nil
		}
		files.Set(f, fmt.Sprintf("%x", sha256.Sum256(b)))
	}
	return files
}

// ChangedEmptyGraph handles repositories whose tests have no executable JS.
// The CLI preflight delegates other graphs to Node before taking the slot.
func ChangedEmptyGraph(old map[string]any, current ledger.Object, fallback Scope, listed []string, threshold int) Scope {
	s := Scope{Kind: "changed", Files: []string{}, Changed: []string{}, Dependents: []string{}}
	fallbackFiles := func() {
		if fallback.Kind == "related" {
			for _, f := range fallback.Files {
				if Has(listed, f) {
					s.Files = append(s.Files, f)
				}
			}
		}
	}
	if current == nil || old == nil {
		fallbackFiles()
		s.Reason = "no_baseline"
		if fallback.Reason == "threshold" {
			s.Reason = "threshold"
			s.Files = []string{}
		}
		return s
	}
	changes := []string{}
	keys := map[string]bool{}
	for k := range old {
		keys[k] = true
	}
	for _, f := range current {
		keys[f.Key] = true
	}
	for f := range keys {
		if old[f] != current.Get(f) {
			changes = append(changes, f)
		}
	}
	sort.Strings(changes)
	// Retain the entire changed set before pairing can fall back or return.
	// Test fallback changes only Files; types/lint still need every source.
	for _, f := range changes {
		if Has(listed, f) {
			s.Changed = append(s.Changed, f)
		}
	}
	if len(changes) > threshold {
		s.Reason = "threshold"
		return s
	}
	for _, f := range changes {
		if IsTestFile(f) {
			if Has(listed, f) {
				s.Files = append(s.Files, f)
			}
			continue
		}
		paired := false
		for _, candidate := range listed {
			if pair(f, candidate) {
				s.Files = append(s.Files, candidate)
				paired = true
			}
		}
		if !paired {
			s.Files = []string{}
			fallbackFiles()
			s.Reason = "unpaired"
			s.Files = unique(s.Files)
			return s
		}
	}
	if len(s.Files) == 0 {
		fallbackFiles()
		s.Reason = "no_changes"
	}
	s.Files = unique(s.Files)
	if len(s.Files) > threshold {
		s.Files = []string{}
		s.Reason = "threshold"
	}
	return s
}
func unique(files []string) []string {
	out := []string{}
	sort.Strings(files)
	for _, f := range files {
		if len(out) == 0 || out[len(out)-1] != f {
			out = append(out, f)
		}
	}
	return out
}
func pair(a, b string) bool {
	ext := filepath.Ext(a)
	if ext != filepath.Ext(b) || a == b || !IsTestFile(b) {
		return false
	}
	// Match review/paired.mjs's identity before expand.mjs filters candidates
	// with isChangedTest. These are distinct predicates in Node too.
	identity := func(f string) (string, bool) {
		if filepath.IsAbs(f) || strings.ContainsAny(f, "\\\x00") || regexp.MustCompile(`[\x00-\x1f]`).MatchString(f) {
			return "", false
		}
		test := false
		parts := strings.Split(f, "/")
		for i, part := range parts {
			if part == "" || part == "." || part == ".." {
				return "", false
			}
			if i < len(parts)-1 && (part == "test" || part == "tests") {
				test = true
			}
		}
		n := strings.TrimSuffix(filepath.Base(f), ext)
		prefix, suffix := "", ""
		switch ext {
		case ".mjs", ".ts":
			if strings.HasSuffix(n, ".test") {
				suffix = ".test"
			} else {
				suffix = ".spec"
			}
		case ".php":
			suffix = "Test"
		case ".go":
			suffix = "_test"
		case ".py":
			if strings.HasPrefix(n, "test_") {
				prefix = "test_"
			} else {
				suffix = "_test"
			}
		case ".swift":
			suffix = "Tests"
		default:
			return "", false
		}
		if prefix != "" && strings.HasPrefix(n, prefix) {
			test = true
			n = strings.TrimPrefix(n, prefix)
		} else if suffix != "" && strings.HasSuffix(n, suffix) {
			test = true
			n = strings.TrimSuffix(n, suffix)
		}
		return n, test
	}
	left, leftTest := identity(a)
	right, rightTest := identity(b)
	return left != "" && left == right && leftTest != rightTest
}
func RunnerFiles(argv, files []string) []string {
	ext := ""
	switch filepath.Base(argv[0]) {
	case "node", "bun", "deno", "npm", "npx", "pnpm", "yarn", "bunx", "vitest", "jest", "mocha":
		ext = `\.(js|mjs|cjs|jsx|ts|mts|cts|tsx)$`
	case "go":
		ext = `\.go$`
	case "php", "pest", "phpunit":
		ext = `\.php$`
	case "pytest", "python", "python3":
		ext = `\.py$`
	case "cargo":
		ext = `\.rs$`
	case "swift", "xcodebuild":
		ext = `\.swift$`
	default:
		return files
	}
	r := regexp.MustCompile(ext)
	out := []string{}
	for _, f := range files {
		if r.MatchString(f) {
			out = append(out, f)
		}
	}
	return out
}
