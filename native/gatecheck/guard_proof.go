package gatecheck

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
)

// cleanupGuard deliberately accepts only fixture-helper Cleanup registrations.
// Passing on both trees alone says nothing about whether assertions changed.
func (g *gate) cleanupGuard(top, base string, in Input, f File) bool {
	if top == "" || base == "" {
		return false
	}
	for _, r := range g.mine {
		if r["run"] == in.Run && g.ok(r) && fixtureProof(r, f, top, base) {
			return true
		}
	}
	guard, companion := false, false
	for _, r := range g.mine {
		if r["run"] != in.Run || r["event"] != "proof" || r["step"] != "red-green" || r["runner"] != "go" || !g.ok(r) {
			continue
		}
		selected := strings.SplitN(Text(r["test"]), "::", 2)[0]
		if selected == f.File && r["test"] == f.File && r["mechanism"] == "revert" && r["guard"] == true && r["proven"] == false && r["red"] == "GUARD" && r["red_kind"] == "none" && r["green"] == "GREEN" {
			guard = true
		}
		if selected != f.File && strings.HasSuffix(selected, "_test.go") && r["proven"] == true && r["red"] == "RED" && r["green"] == "GREEN" && r["red_kind"] == "assertion" && slices.Contains(array(r["covers"]), any(selected)) && slices.ContainsFunc(in.ProofFiles, func(p File) bool { return p.File == selected && p.Hash != gitx.DeletedHash }) {
			companion = true
		}
	}
	if !guard || !companion {
		return false
	}
	current, err := gitx.ContentHash(top, f.File)
	if err != nil || current != f.Hash {
		return false
	}
	before, err := gitx.Run(top, "show", base+":"+f.File)
	if err != nil {
		return false
	}
	after, err := gitx.ReadRegularFileNoFollow(top, f.File)
	if err != nil || after == nil {
		return false
	}
	a, ok := cleanupShape([]byte(before))
	if !ok {
		return false
	}
	b, ok := cleanupShape(after)
	return ok && slices.Equal(a, b)
}

// Ignore comments/format and direct Cleanup statements only inside ordinary
// helpers taking *testing.T. Test, fuzz, benchmark, example and TestMain bodies
// stay intact. All other declarations, imports and helper statements must match.
func cleanupShape(data []byte) ([]string, bool) {
	fs := token.NewFileSet()
	tree, err := parser.ParseFile(fs, "fixture_test.go", data, 0)
	if err != nil {
		return nil, false
	}
	testingName := ""
	for _, imp := range tree.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path == "testing" {
			testingName = "testing"
			if imp.Name != nil {
				testingName = imp.Name.Name
			}
		}
	}

	// Allow re-registering an existing local helper call, such as reap(t, f),
	// without permitting a new assertion-helper invocation hidden in cleanup.
	local, existing := map[string]bool{}, map[string]bool{}
	for _, decl := range tree.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
			local[fn.Name.Name] = true
		}
	}
	ast.Inspect(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Cleanup" {
			return false
		}
		if id, ok := call.Fun.(*ast.Ident); ok && local[id.Name] {
			var text bytes.Buffer
			if format.Node(&text, fs, call) == nil {
				existing[text.String()] = true
			}
		}
		return true
	})
	for _, decl := range tree.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv != nil || strings.HasPrefix(fn.Name.Name, "Test") || strings.HasPrefix(fn.Name.Name, "Benchmark") || strings.HasPrefix(fn.Name.Name, "Fuzz") || strings.HasPrefix(fn.Name.Name, "Example") {
			continue
		}
		params := map[string]bool{}
		for _, p := range fn.Type.Params.List {
			ptr, ok := p.Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			sel, ok := ptr.X.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != testingName || sel.Sel.Name != "T" {
				continue
			}
			for _, n := range p.Names {
				params[n.Name] = true
			}
		}
		kept := []ast.Stmt{}
		for _, stmt := range fn.Body.List {
			expr, ok := stmt.(*ast.ExprStmt)
			if ok {
				call, ok := expr.X.(*ast.CallExpr)
				if ok {
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if ok && sel.Sel.Name == "Cleanup" {
						id, ok := sel.X.(*ast.Ident)
						if ok && params[id.Name] && len(call.Args) == 1 {
							// Never hide testing assertions/skip/log calls
							// introduced by the cleanup callback.
							closure, literal := call.Args[0].(*ast.FuncLit)
							safe := literal && closure.Type.Params.NumFields() == 0 && len(closure.Body.List) == 0
							if literal && closure.Type.Params.NumFields() == 0 && len(closure.Body.List) == 1 {
								if stmt, ok := closure.Body.List[0].(*ast.ExprStmt); ok {
									if action, ok := stmt.X.(*ast.CallExpr); ok {
										if id, ok := action.Fun.(*ast.Ident); ok && local[id.Name] {
											var text bytes.Buffer
											if format.Node(&text, fs, action) == nil {
												safe = existing[text.String()]
											}
										}
									}
								}
							}
							if safe {
								continue
							}
						}
					}
				}
			}
			kept = append(kept, stmt)
		}
		fn.Body.List = kept
	}
	var buf bytes.Buffer
	if format.Node(&buf, fs, tree) != nil {
		return nil, false
	}
	var scan scanner.Scanner
	scan.Init(token.NewFileSet().AddFile("", -1, buf.Len()), buf.Bytes(), nil, 0)
	out := []string{}
	for {
		_, tok, lit := scan.Scan()
		if tok == token.EOF {
			break
		}
		out = append(out, tok.String()+":"+lit)
	}
	return out, true
}

// A fixture proof is tied to the selected test, block base and every reverted
// helper's tip bytes. It cannot prove production sources or unrelated tests.
func fixtureProof(r Row, f File, top, base string) bool {
	if top == "" || base == "" || !strings.HasSuffix(f.File, "_test.go") || r["event"] != "proof" || r["step"] != "red-green" || r["runner"] != "go" || r["mechanism"] != "revert" || r["red_kind"] != "fixture" || r["proven"] != true || r["red"] != "RED" || r["green"] != "GREEN" {
		return false
	}
	selected := strings.SplitN(Text(r["test"]), "::", 2)[0]
	if !strings.HasSuffix(selected, "_test.go") || !slices.Contains(array(r["covers"]), any(selected)) || !slices.Contains(array(r["covers"]), any(f.File)) {
		return false
	}
	sha, err := gitx.Run(top, "rev-parse", base+"^{commit}")
	if err != nil || strings.TrimSpace(sha) != r["fixture_base_sha"] {
		return false
	}
	hash, err := gitx.ContentHash(top, selected)
	if err != nil || hash == gitx.DeletedHash || hash != r["test_hash"] {
		return false
	}
	current, err := gitx.ContentHash(top, f.File)
	if err != nil || current != f.Hash {
		return false
	}
	hashes, ok := r["fixture_hashes"].(map[string]any)
	if !ok || len(hashes) == 0 {
		return false
	}
	fixtures := []string{}
	for file, expected := range hashes {
		if !strings.HasSuffix(file, "_test.go") {
			return false
		}
		hash, err := gitx.ContentHash(top, file)
		if err != nil || hash == gitx.DeletedHash || hash != expected {
			return false
		}
		original, err := gitx.Run(top, "show", base+":"+file)
		if err != nil {
			return false
		}
		tip, err := gitx.ReadRegularFileNoFollow(top, file)
		// gitx.Run preserves stdout, including trailing newlines from git show.
		if err != nil || tip == nil || bytes.Equal(tip, []byte(original)) {
			return false
		}
		fixtures = append(fixtures, file)
	}
	if f.File == selected {
		return true
	}
	called, err := FixtureCoverage(top, selected, fixtures)
	return err == nil && slices.Contains(called, f.File)
}
