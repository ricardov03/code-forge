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
	names, methods := map[string]bool{}, map[string]bool{}
	for _, decl := range tree.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			for _, prefix := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
				if strings.HasPrefix(d.Name.Name, prefix) {
					return false, ""
				}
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
		references := slices.ContainsFunc(other.Unresolved, func(id *ast.Ident) bool { return names[id.Name] })
		// Selector method names are conservative: unresolved receiver types never
		// cause a potentially dependent file to disappear from the required set.
		ast.Inspect(other, func(node ast.Node) bool {
			if sel, ok := node.(*ast.SelectorExpr); ok && methods[sel.Sel.Name] {
				references = true
			}
			return true
		})
		if !references {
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
