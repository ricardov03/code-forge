package gatecheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
)

// helperProof is deliberately non-recursive: helper callers must have direct
// signed proof, never coverage inherited from another helper file.
func (g *gate) helperProof(top, base string, f File) (bool, string) {
	if top == "" {
		return false, ""
	}
	data, err := gitx.ReadRegularFileNoFollow(top, f.File)
	if err != nil || data == nil {
		return false, ""
	}
	tree, err := parser.ParseFile(token.NewFileSet(), f.File, data, 0)
	if err != nil {
		return false, ""
	}
	names, methods, ok := helperDeclarations(tree, false)
	if !ok {
		return false, ""
	}
	current, err := gitx.ContentHash(top, f.File)
	if err != nil || current != f.Hash {
		return false, "helper-only file has a stale content hash"
	}
	dir := filepath.Dir(f.File)
	entries, err := os.ReadDir(filepath.Join(top, dir))
	if err != nil {
		return false, "cannot inspect helper-only callers"
	}
	callers := 0
	missing := []string{}
	for _, entry := range entries {
		file := filepath.ToSlash(filepath.Join(dir, entry.Name()))
		if file == f.File || !strings.HasSuffix(file, "_test.go") || entry.IsDir() {
			continue
		}
		source, err := gitx.ReadRegularFileNoFollow(top, file)
		if err != nil || source == nil {
			return false, "cannot inspect helper-only caller " + file
		}
		other, err := parser.ParseFile(token.NewFileSet(), file, source, 0)
		if err != nil {
			return false, "cannot inspect helper-only caller " + file
		}
		if other.Name.Name != tree.Name.Name {
			continue
		}
		if !helperReferences(other, names, methods) {
			continue
		}
		callers++
		hash, err := gitx.ContentHash(top, file)
		if err != nil || hash == gitx.DeletedHash || !g.helperCallerProof(top, base, File{File: file, Hash: hash}) {
			missing = append(missing, file)
		}
	}
	if callers == 0 {
		return false, "helper-only file has no caller in the same package"
	}
	if len(missing) > 0 {
		return false, "helper-only file is missing current-hash proven callers: " + strings.Join(missing, ", ")
	}
	return true, ""
}

func (g *gate) helperCallerProof(top, base string, f File) bool {
	for _, r := range g.runRows {
		if r["event"] != "proof" || r["step"] != "red-green" || r["runner"] != "go" || r["proven"] != true || r["red"] != "RED" || r["green"] != "GREEN" || !g.ok(r) || strings.SplitN(Text(r["test"]), "::", 2)[0] != f.File || !slices.Contains(array(r["covers"]), any(f.File)) {
			continue
		}
		if r["red_kind"] == "fixture" {
			if fixtureProof(r, f, top, base) {
				return true
			}
			continue
		}
		if r["red_kind"] == "repair" {
			// Another block in this run may have proved the caller at its own base.
			if repairProof(r, f, top, Text(r["repair_base_sha"])) {
				return true
			}
			continue
		}
		if r["test_hash"] != f.Hash {
			continue
		}
		stub := r["red_kind"] == "stub" && (r["classification"] == "new_package" || r["classification"] == "new_api") && len(array(r["stubbed_symbols"])) > 0
		if r["red_kind"] == "assertion" || stub {
			return true
		}
	}
	return false
}

// Share the helper declaration/caller rule with fixture proof. Fixture files may
// also contain existing tests; those are never helper declarations.
func helperDeclarations(tree *ast.File, allowTests bool) (map[string]bool, map[string]bool, bool) {
	names, methods := map[string]bool{}, map[string]bool{}
	for _, decl := range tree.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			test := false
			for _, prefix := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
				test = test || strings.HasPrefix(d.Name.Name, prefix)
			}
			if test {
				if !allowTests {
					return nil, nil, false
				}
				continue
			}
			if d.Recv == nil {
				names[d.Name.Name] = true
			} else {
				methods[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					names[s.Name.Name] = true
				case *ast.ValueSpec:
					for _, id := range s.Names {
						if id.Name != "_" {
							names[id.Name] = true
						}
					}
				}
			}
		}
	}

	return names, methods, true
}

func helperReferences(tree *ast.File, names, methods map[string]bool) bool {
	references := slices.ContainsFunc(tree.Unresolved, func(id *ast.Ident) bool { return names[id.Name] })
	// Keep B1165's conservative selector rule for unresolved receiver types.
	ast.Inspect(tree, func(node ast.Node) bool {
		if sel, ok := node.(*ast.SelectorExpr); ok && methods[sel.Sel.Name] {
			references = true
		}
		return true
	})
	return references
}

// FixtureCoverage uses the same package and unresolved-reference rule as
// helper-only proof. Merely reverting an unrelated fixture gives no coverage.
// B1189: an existing Test function the caller names explicitly (a call or
// t.Run("x", TestY)) counts too, so a test-only change that edits the body of
// that Test function is covered. A Test declaration the caller never names
// still gives no coverage.
func FixtureCoverage(top, caller string, fixtures []string) ([]string, error) {
	read := func(file string) (*ast.File, error) {
		data, err := gitx.ReadRegularFileNoFollow(top, file)
		if err != nil {
			return nil, err
		}
		return parser.ParseFile(token.NewFileSet(), file, data, 0)
	}
	selected, err := read(caller)
	if err != nil {
		return nil, err
	}
	covered := []string{}
	for _, file := range fixtures {
		if file == caller || filepath.Dir(file) != filepath.Dir(caller) {
			continue
		}
		tree, err := read(file)
		if err != nil {
			return nil, err
		}
		if tree.Name.Name != selected.Name.Name {
			continue
		}
		names, methods, _ := helperDeclarations(tree, true)
		for _, decl := range tree.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
				names[fn.Name.Name] = true
			}
		}
		if helperReferences(selected, names, methods) {
			covered = append(covered, file)
		}
	}
	return covered, nil
}
