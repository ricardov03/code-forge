package redgreen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Stubs records exactly which declarations were zeroed. Cleanup removes only
// files created by Prepare; existing base declarations are never rewritten.
type Stubs struct {
	Classification string   `json:"classification"`
	Symbols        []string `json:"stubbed_symbols"`
	files          []string
	dirs           []string
}

func (s *Stubs) Cleanup() {
	for _, f := range s.files {
		_ = os.Remove(f)
	}
	sort.SliceStable(s.dirs, func(i, j int) bool { return len(s.dirs[i]) > len(s.dirs[j]) })
	for _, d := range s.dirs {
		_ = os.Remove(d)
	}
}

type source struct {
	name string
	file *ast.File
}
type declaration struct {
	source int
	decl   ast.Decl
	key    string
}

// Prepare supplements a failed base build with only declarations absent there.
// Function bodies and variable initializers are discarded; embed directives and
// init functions are discarded too. Constants/types retain their declarations.
// New test-only helper packages retain tip implementations and resources.
// Product implementations stay zeroed. A still-unbuildable base stays invalid.
func Prepare(base, tip, pkg string) (_ *Stubs, err error) {
	if err := tipModules(base, tip); err != nil {
		return nil, err
	}
	s := &Stubs{}
	defer func() {
		if err != nil {
			s.Cleanup()
		}
	}()
	mod, err := os.ReadFile(filepath.Join(tip, "go.mod"))
	if err != nil {
		return nil, err
	}
	module := ""
	for _, line := range strings.Split(string(mod), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "module" {
			module = strings.Trim(f[1], `"`)
		}
	}
	if module == "" {
		return nil, fmt.Errorf("cannot find module path")
	}
	root := filepath.Clean(strings.TrimPrefix(pkg, "./"))
	helpers, err := testHelpers(base, tip, root, module)
	if err != nil {
		return nil, err
	}
	copied := map[string]bool{}
	queue := []string{root}
	seen := map[string]bool{}
	required := map[string]map[string]bool{}
	for len(queue) > 0 {
		rel := queue[0]
		queue = queue[1:]
		if seen[rel] {
			continue
		}
		seen[rel] = true
		tipDir := filepath.Join(tip, rel)
		baseDir := filepath.Join(base, rel)
		fs := token.NewFileSet()
		tipFiles, e := readSources(fs, tipDir, false)
		if e != nil {
			return nil, e
		}
		baseFiles, e := readSources(fs, baseDir, true)
		if e != nil {
			return nil, e
		}
		tests, e := readTests(fs, tipDir)
		if e != nil {
			return nil, e
		}
		paths := map[string]bool{}
		for _, src := range append(append([]source{}, tipFiles...), tests...) {
			for _, imp := range src.file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				paths[path] = true
			}
		}
		packageNames, e := importNames(tip, paths)
		if e != nil {
			return nil, e
		}
		follow := func(src source, node ast.Node) {
			aliases := map[string]string{}
			for _, imp := range src.file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if !strings.HasPrefix(path, module+"/") {
					continue
				}
				alias := packageNames[path]
				if imp.Name != nil {
					alias = imp.Name.Name
				}
				aliases[alias] = filepath.FromSlash(strings.TrimPrefix(path, module+"/"))
			}
			ast.Inspect(node, func(n ast.Node) bool {
				x, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				id, ok := x.X.(*ast.Ident)
				if !ok {
					return true
				}
				target, ok := aliases[id.Name]
				if !ok {
					return true
				}
				if required[target] == nil {
					required[target] = map[string]bool{}
				}
				if !required[target][x.Sel.Name] {
					required[target][x.Sel.Name] = true
					delete(seen, target)
					queue = append(queue, target)
				}
				return true
			})
		}
		if helpers[rel] {
			if !copied[rel] {
				if e := s.copyHelper(base, tip, rel); e != nil {
					return nil, e
				}
				copied[rel] = true
				for _, src := range tipFiles {
					follow(src, src.file)
					for _, imp := range src.file.Imports {
						path, _ := strconv.Unquote(imp.Path.Value)
						if dep, ok := localPackage(path, module); ok {
							queue = append(queue, dep)
						}
					}
				}
			}
			continue
		}
		// Follow local imports (including tests) so a new imported package also
		// receives stubs, without copying unrelated packages into the base.
		for _, src := range append(append([]source{}, tipFiles...), tests...) {
			for _, imp := range src.file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if strings.HasPrefix(path, module+"/") {
					queue = append(queue, filepath.FromSlash(strings.TrimPrefix(path, module+"/")))
				}
			}
		}
		baseDecls := map[string]bool{}
		production := 0
		if required[rel] == nil {
			required[rel] = map[string]bool{}
		}
		roots := required[rel]
		for _, src := range baseFiles {
			if !strings.HasSuffix(src.name, "_test.go") {
				production++
				for _, d := range declarations(src.file, 0) {
					baseDecls[d.key] = true
				}
			}
			identifiers(src.file, roots)
			follow(src, src.file)
		}
		for _, src := range tests {
			identifiers(src.file, roots)
			follow(src, src.file)
		}
		candidates := []declaration{}
		for i, src := range tipFiles {
			for _, d := range declarations(src.file, i) {
				if !baseDecls[d.key] {
					candidates = append(candidates, d)
				}
			}
		}
		selected := map[string]bool{}
		for changed := true; changed; {
			changed = false
			for _, d := range candidates {
				name := d.key
				if i := strings.LastIndex(name, "."); i >= 0 {
					name = name[i+1:]
				}
				if !selected[d.key] && (production == 0 || roots[name]) {
					selected[d.key] = true
					changed = true
					// Function bodies cannot introduce dependencies into a stub.
					if fn, ok := d.decl.(*ast.FuncDecl); ok {
						identifiers(fn.Type, roots)
						follow(tipFiles[d.source], fn.Type)
						if fn.Recv != nil {
							identifiers(fn.Recv, roots)
							follow(tipFiles[d.source], fn.Recv)
						}
					} else {
						identifiers(d.decl, roots)
						follow(tipFiles[d.source], d.decl)
					}
				}
			}
		}
		if len(selected) == 0 {
			continue
		}
		if production == 0 {
			s.Classification = "new_package"
		} else if s.Classification == "" {
			s.Classification = "new_api"
		}
		var info *types.Info
		// Infer from the pristine tip AST before replacing any function body.
		// Otherwise imports used only in bodies become spuriously unused.
		for _, d := range candidates {
			if !selected[d.key] {
				continue
			}
			if gen, ok := d.decl.(*ast.GenDecl); ok && gen.Tok == token.VAR {
				for _, spec := range gen.Specs {
					if spec.(*ast.ValueSpec).Type == nil && info == nil {
						info, e = tipTypes(fs, tip, rel, module, tipFiles)
						if e != nil {
							return nil, e
						}
					}
				}
			}
		}
		for i, src := range tipFiles {
			out := &ast.File{Name: ast.NewIdent(src.file.Name.Name)}
			emitted := map[ast.Decl]bool{}
			inferredImports := map[string]string{}
			for _, d := range candidates {
				if d.source != i || !selected[d.key] {
					continue
				}
				if emitted[d.decl] {
					continue
				}
				emitted[d.decl] = true
				if group, ok := d.decl.(*ast.GenDecl); ok && group.Tok == token.CONST {
					for _, spec := range group.Specs {
						v := spec.(*ast.ValueSpec)
						for n, name := range v.Names {
							if baseDecls[name.Name] {
								// Keep spec positions and implicit expressions/types for iota.
								v.Names[n] = ast.NewIdent("_")
							} else if name.Name != "_" {
								s.Symbols = append(s.Symbols, filepath.ToSlash(rel)+"."+name.Name)
							}
						}
					}
				} else {
					s.Symbols = append(s.Symbols, filepath.ToSlash(rel)+"."+d.key)
				}
				switch decl := d.decl.(type) {
				case *ast.FuncDecl:
					decl.Doc = nil
					decl.Body = &ast.BlockStmt{}
					if decl.Type.Results != nil {
						vals := []ast.Expr{}
						for _, f := range decl.Type.Results.List {
							count := len(f.Names)
							if count == 0 {
								count = 1
							}
							for n := 0; n < count; n++ {
								vals = append(vals, zero(f.Type))
							}
						}
						decl.Body.List = []ast.Stmt{&ast.ReturnStmt{Results: vals}}
					}
					out.Decls = append(out.Decls, decl)
				case *ast.GenDecl:
					decl.Doc = nil
					if decl.Tok == token.VAR {
						for _, spec := range decl.Specs {
							v := spec.(*ast.ValueSpec)
							for _, name := range v.Names {
								typ := v.Type
								if typ == nil {
									obj := info.Defs[name]
									if obj == nil {
										return nil, fmt.Errorf("cannot infer stub type for %s", name.Name)
									}
									// Keep the source file's aliases for imports used in inferred types.
									text := types.TypeString(obj.Type(), func(p *types.Package) string {
										if p.Path() == module+"/"+filepath.ToSlash(rel) || rel == "." && p.Path() == module {
											return ""
										}
										alias := p.Name()
										for _, imp := range src.file.Imports {
											path, _ := strconv.Unquote(imp.Path.Value)
											if path == p.Path() && imp.Name != nil && imp.Name.Name != "_" {
												alias = imp.Name.Name
											}
										}
										inferredImports[p.Path()] = alias
										return alias
									})
									typ, e = parser.ParseExpr(text)
									if e != nil {
										return nil, fmt.Errorf("stub type %s: %w", text, e)
									}
								}
								out.Decls = append(out.Decls, &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{&ast.ValueSpec{Names: []*ast.Ident{ast.NewIdent(name.Name)}, Type: typ}}})
							}
						}
					} else {
						out.Decls = append(out.Decls, decl)
					}
				}
			}
			if len(out.Decls) == 0 {
				continue
			}
			used := map[string]bool{}
			ast.Inspect(out, func(n ast.Node) bool {
				if x, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := x.X.(*ast.Ident); ok {
						used[id.Name] = true
					}
				}
				return true
			})
			imports := []ast.Spec{}
			imported := map[string]bool{}
			for _, imp := range src.file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				alias := packageNames[path]
				if imp.Name != nil {
					alias = imp.Name.Name
				}
				if alias == "." {
					return nil, fmt.Errorf("dot import cannot be safely stubbed: %s", path)
				}
				if used[alias] {
					imports = append(imports, &ast.ImportSpec{Name: imp.Name, Path: imp.Path})
					imported[path] = true
				}
			}
			inferredPaths := []string{}
			for path := range inferredImports {
				inferredPaths = append(inferredPaths, path)
			}
			sort.Strings(inferredPaths)
			for _, path := range inferredPaths {
				if !imported[path] {
					imports = append(imports, &ast.ImportSpec{Name: ast.NewIdent(inferredImports[path]), Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(path)}})
				}
			}
			if len(imports) > 0 {
				out.Decls = append([]ast.Decl{&ast.GenDecl{Tok: token.IMPORT, Specs: imports}}, out.Decls...)
			}
			var b bytes.Buffer
			if e = format.Node(&b, fs, out); e != nil {
				return nil, e
			}
			for d := baseDir; d != base && strings.HasPrefix(d, base+string(filepath.Separator)); d = filepath.Dir(d) {
				if _, e := os.Stat(d); os.IsNotExist(e) {
					s.dirs = append(s.dirs, d)
				} else {
					break
				}
			}
			if e = os.MkdirAll(baseDir, 0755); e != nil {
				return nil, e
			}
			// Preserve GOOS/GOARCH filename suffixes and build constraints through
			// MatchFile above; only host-selected files produce temporary stubs.
			f, e := os.CreateTemp(baseDir, "zz_cf_redgreen_*.go")
			if e != nil {
				return nil, e
			}
			s.files = append(s.files, f.Name())
			_, e = f.Write(b.Bytes())
			closeErr := f.Close()
			if e != nil {
				return nil, e
			}
			if closeErr != nil {
				return nil, closeErr
			}
		}
	}
	sort.Strings(s.Symbols)
	if len(s.files) == 0 {
		return nil, fmt.Errorf("no added API used by the test")
	}
	return s, nil
}

func zero(typ ast.Expr) ast.Expr {
	return &ast.StarExpr{X: &ast.CallExpr{Fun: ast.NewIdent("new"), Args: []ast.Expr{typ}}}
}

func identifiers(node ast.Node, into map[string]bool) {
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			into[id.Name] = true
		}
		return true
	})
}

func declarations(f *ast.File, index int) []declaration {
	out := []declaration{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Name.Name == "init" || d.Name.Name == "_" {
				continue
			}
			key := d.Name.Name
			if d.Recv != nil {
				var b bytes.Buffer
				_ = format.Node(&b, token.NewFileSet(), d.Recv.List[0].Type)
				key = b.String() + "." + key
			}
			out = append(out, declaration{index, d, key})
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			// Keep const groups intact for iota and implicit repeated expressions.
			if d.Tok == token.CONST {
				for _, spec := range d.Specs {
					for _, n := range spec.(*ast.ValueSpec).Names {
						if n.Name != "_" {
							out = append(out, declaration{index, d, n.Name})
						}
					}
				}
				continue
			}
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					if spec.Name.Name != "_" {
						out = append(out, declaration{index, &ast.GenDecl{Tok: d.Tok, Specs: []ast.Spec{spec}}, spec.Name.Name})
					}
				case *ast.ValueSpec:
					for _, name := range spec.Names {
						if name.Name != "_" {
							one := &ast.ValueSpec{Names: []*ast.Ident{name}, Type: spec.Type, Values: spec.Values}
							out = append(out, declaration{index, &ast.GenDecl{Tok: d.Tok, Specs: []ast.Spec{one}}, name.Name})
						}
					}
				}
			}
		}
	}
	return out
}

func importNames(dir string, paths map[string]bool) (map[string]string, error) {
	args := []string{"list", "-e", "-find", "-json", "-p=2"}
	list := []string{}
	for path := range paths {
		list = append(list, path)
	}
	sort.Strings(list)
	args = append(args, list...)
	names := map[string]string{}
	if len(list) == 0 {
		return names, nil
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = GoEnv(os.Environ())
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("stub import names: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var p struct{ ImportPath, Name string }
		err = dec.Decode(&p)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		names[p.ImportPath] = p.Name
	}
	return names, nil
}

func readSources(fs *token.FileSet, dir string, tests bool) ([]source, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := []source{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || !tests && strings.HasSuffix(name, "_test.go") {
			continue
		}
		match, err := build.Default.MatchFile(dir, name)
		if err != nil {
			return nil, err
		}
		if !match {
			continue
		}
		f, err := parser.ParseFile(fs, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, source{name, f})
	}
	return out, nil
}

func readTests(fs *token.FileSet, dir string) ([]source, error) {
	all, err := readSources(fs, dir, true)
	out := []source{}
	for _, s := range all {
		if strings.HasSuffix(s.name, "_test.go") {
			out = append(out, s)
		}
	}
	return out, err
}

// Infer variable types from tip export data, never by retaining/evaluating its
// initializers in the base. go list only builds; no tip executable is run.
func tipTypes(fs *token.FileSet, dir, rel, module string, src []source) (*types.Info, error) {
	imports := tipImportPaths(src)
	cmd := exec.Command("go", append([]string{"list", "-e", "-export", "-deps", "-json", "-p=2"}, imports...)...)
	cmd.Dir = dir
	cmd.Env = GoEnv(os.Environ())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var data []byte
	var err error
	if len(imports) > 0 {
		data, err = cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("stub type exports: %v %s", err, stderr.String())
		}
	}
	exports := map[string]string{}
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var p struct{ ImportPath, Export string }
		err = dec.Decode(&p)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		exports[p.ImportPath] = p.Export
	}
	imp := importer.ForCompiler(fs, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}}
	files := []*ast.File{}
	for _, s := range src {
		files = append(files, s.file)
	}
	conf := types.Config{Importer: imp}
	path := module
	if rel != "." {
		path += "/" + filepath.ToSlash(rel)
	}
	_, err = conf.Check(path, fs, files, info)
	if err != nil {
		return nil, fmt.Errorf("stub type inference: %w", err)
	}
	return info, nil
}

// Type-check the selected package from its AST. Only its imports need export
// data; asking go list for the package itself builds a redundant tip copy.
func tipImportPaths(src []source) []string {
	paths := map[string]bool{}
	for _, s := range src {
		for _, imp := range s.file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err == nil && path != "C" {
				paths[path] = true
			}
		}
	}
	out := []string{}
	for path := range paths {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}
