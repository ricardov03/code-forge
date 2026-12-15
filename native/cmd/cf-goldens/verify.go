package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
)

var errGoldenNoTest = errors.New("no test reads this golden")

func goldenCommand(root string, args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "verify" && args[0] != "record") {
		return errors.New("usage: cf-goldens verify [--all | --changed-since REV] | record <paths...>")
	}
	write := args[0] == "record"
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(out)
	all := f.Bool("all", false, "verify every golden")
	since := f.String("changed-since", "", "verify goldens changed since revision")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if write && (*all || *since != "" || f.NArg() == 0) || !write && (f.NArg() != 0 || *all && *since != "") {
		return errors.New("record requires paths; verify accepts --all or --changed-since")
	}
	paths := f.Args()
	if !write {
		var err error
		if *since != "" {
			env := gitx.ChildEnv()
			resolve := exec.Command("git", "rev-parse", "--verify", "--end-of-options", *since+"^{commit}")
			resolve.Dir = root
			resolve.Env = env
			revision, e := resolve.Output()
			if e != nil {
				var exit *exec.ExitError
				if errors.As(e, &exit) {
					return fmt.Errorf("resolve --changed-since %q as a commit: %v: %s", *since, e, exit.Stderr)
				}
				return fmt.Errorf("resolve --changed-since %q as a commit: %w", *since, e)
			}
			cmd := exec.Command("git", "diff", "--name-only", "-z", "--no-renames", "--diff-filter=ACDMRT", strings.TrimSpace(string(revision)), "HEAD", "--", ":(glob)native/*/testdata/*_golden.json")
			cmd.Dir = root
			cmd.Env = env
			data, e := cmd.Output()
			if e != nil {
				var exit *exec.ExitError
				if errors.As(e, &exit) {
					return fmt.Errorf("git diff: %v: %s", e, exit.Stderr)
				}
				return fmt.Errorf("git diff: %w", e)
			}
			for _, path := range strings.Split(string(data), "\x00") {
				if path != "" {
					if _, err := os.Stat(filepath.Join(root, path)); os.IsNotExist(err) {
						_, readerErr := goldenTests(root, []string{path})
						if errors.Is(readerErr, errGoldenNoTest) {
							continue
						}
						if readerErr != nil {
							return readerErr
						}
					}
					paths = append(paths, path)
				}
			}
			if len(paths) == 0 {
				fmt.Fprintf(out, "goldens: unchanged since %s, nothing to verify\n", *since)
				return nil
			}
		} else {
			paths, err = filepath.Glob(filepath.Join(root, "native", "*", "testdata", "*_golden.json"))
			if err != nil {
				return err
			}
		}
	}
	if len(paths) == 0 {
		return errors.New("no goldens found")
	}
	for i, path := range paths {
		if filepath.IsAbs(path) {
			var err error
			path, err = filepath.Rel(root, path)
			if err != nil {
				return err
			}
		}
		path = filepath.ToSlash(filepath.Clean(path))
		if ok, _ := filepath.Match("native/*/testdata/*_golden.json", path); !ok {
			return fmt.Errorf("not a golden path: %s", path)
		}
		paths[i] = path
	}
	sort.Strings(paths)
	selected, err := goldenTests(root, paths)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "b1359-goldens-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	packages := make([]string, 0, len(selected))
	for pkg := range selected {
		packages = append(packages, pkg)
	}
	sort.Strings(packages)
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		cmd := exec.Command("go", "env", "GOCACHE")
		data, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("go cache: %w", err)
		}
		cache = strings.TrimSpace(string(data))
	}
	modcache := os.Getenv("GOMODCACHE")
	if modcache == "" {
		cmd := exec.Command("go", "env", "GOMODCACHE")
		data, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("go module cache: %w", err)
		}
		modcache = strings.TrimSpace(string(data))
	}
	for _, pkg := range packages {
		names := selected[pkg]
		sort.Strings(names)
		for i := range names {
			names[i] = regexp.QuoteMeta(names[i])
		}
		cmd := exec.Command("go", "test", "./"+pkg, "-run", "^("+strings.Join(names, "|")+")$", "-count=1", "-p", "2")
		cmd.Dir = filepath.Join(root, "native")
		cmd.Env = append(gitx.ChildEnv(), "CODE_FORGE_GOLDEN_OUT="+tmp, "GOCACHE="+cache, "GOMODCACHE="+modcache, "GOMAXPROCS=2", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GOTOOLCHAIN=local", "HOME="+filepath.Join(tmp, "home"))
		if err := os.MkdirAll(filepath.Join(tmp, "home"), 0700); err != nil {
			return err
		}
		data, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("golden tests %s: %v\n%s", pkg, err, data)
		}
		fmt.Fprint(out, string(data))
	}
	// Validate every result before record writes any source file. A deleted file
	// is unused only if all potential readers passed and none regenerated it.
	generated := make([][]byte, len(paths))
	var differences []error
	verified := 0
	for i, path := range paths {
		data, err := os.ReadFile(filepath.Join(tmp, path))
		if err != nil {
			if !write && os.IsNotExist(err) {
				if _, sourceErr := os.Stat(filepath.Join(root, path)); os.IsNotExist(sourceErr) {
					continue
				}
			}
			return fmt.Errorf("%s: no test regenerated this golden: %w", path, err)
		}
		generated[i] = data
		if write {
			continue
		}
		actual, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return err
		}
		verified++
		if !bytes.Equal(actual, data) {
			a, b := bytes.Split(actual, []byte("\n")), bytes.Split(data, []byte("\n"))
			line := 0
			for line < len(a) && line < len(b) && bytes.Equal(a[line], b[line]) {
				line++
			}
			differences = append(differences, fmt.Errorf("%s line %d differs from Go regeneration; fix: go run ./cmd/cf-goldens record %s (from native/)", path, line+1, path))
		}
	}
	if len(differences) > 0 {
		return errors.Join(differences...)
	}
	if write {
		for i, path := range paths {
			if err := os.WriteFile(filepath.Join(root, path), generated[i], 0644); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "goldens: recorded %d files\n", len(paths))
	} else if verified == 0 {
		fmt.Fprintln(out, "goldens: no remaining changed files, nothing to verify")
	} else {
		fmt.Fprintf(out, "goldens: %d files equal their Go regeneration\n", verified)
	}
	return nil
}

// Follow same-package helper calls and string constants, not comments. Tests
// may read a golden through several helpers or from another package's testdata.
func goldenTests(root string, paths []string) (map[string][]string, error) {
	type function struct {
		refs     map[string]bool
		literals []string
		test     bool
	}
	packages := map[string]map[string]function{}
	constants := map[string]map[string]string{}
	err := filepath.WalkDir(filepath.Join(root, "native"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "vendor" || d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		pkg, _ := filepath.Rel(filepath.Join(root, "native"), filepath.Dir(path))
		// The verifier's integration tests mention real paths to exercise this
		// command; they are not golden readers and would recursively verify.
		if filepath.ToSlash(pkg) == "cmd/cf-goldens" {
			return nil
		}
		if packages[pkg] == nil {
			packages[pkg] = map[string]function{}
			constants[pkg] = map[string]string{}
		}
		for _, decl := range file.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.CONST {
				for _, spec := range gen.Specs {
					v := spec.(*ast.ValueSpec)
					for i, val := range v.Values {
						if lit, ok := val.(*ast.BasicLit); ok && lit.Kind == token.STRING && i < len(v.Names) {
							constants[pkg][v.Names[i].Name], _ = strconv.Unquote(lit.Value)
						}
					}
				}
			}
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			info := function{refs: map[string]bool{}, test: strings.HasPrefix(fn.Name.Name, "Test") && fn.Type.Params.NumFields() == 1}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					info.refs[id.Name] = true
				}
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, _ := strconv.Unquote(lit.Value)
					info.literals = append(info.literals, s)
				}
				return true
			})
			packages[pkg][fn.Name.Name] = info
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	result := map[string][]string{}
	for _, path := range paths {
		found := false
		for pkg, funcs := range packages {
			marked := map[string]bool{}
			for name, fn := range funcs {
				values := append([]string{}, fn.literals...)
				for ref := range fn.refs {
					if value, ok := constants[pkg][ref]; ok {
						values = append(values, value)
					}
				}
				for _, value := range values {
					if filepath.Base(value) == filepath.Base(path) {

						marked[name] = true
					}
				}
			}
			for changed := true; changed; {
				changed = false
				for name, fn := range funcs {
					if !marked[name] {
						for ref := range fn.refs {
							if marked[ref] {
								marked[name] = true
								changed = true
								break
							}
						}
					}
				}
			}
			for name, fn := range funcs {
				if fn.test && marked[name] {
					found = true
					exists := false
					for _, n := range result[pkg] {
						exists = exists || n == name
					}
					if !exists {
						result[pkg] = append(result[pkg], name)
					}
				}
			}
		}
		if !found {
			return nil, fmt.Errorf("%s: %w", path, errGoldenNoTest)
		}
	}
	return result, nil
}
