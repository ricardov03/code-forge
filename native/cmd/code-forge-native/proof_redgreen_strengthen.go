package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/redgreen"
)

// B1386: `proof red-green --mechanism strengthen` proves a Go test-only change
// that makes the test stricter. There is no product change to revert, so the
// proof searches machine-made mutants of the package's product code (fixed
// operators, no hand edits) for one the OLD test lets live and the NEW test
// kills by an assertion failure. Every mutant lives only in the measurement
// tree (the export, or the locked worktree) and goes through the journal.

const (
	proofStrengthenDefaultMax = 40
	proofStrengthenMaxCap     = 500
)

// proofStrengthen is what the plan learned before any side effect.
type proofStrengthen struct {
	changed  []string // C: new or changed Test functions of the tip file
	oldNames []string // the base Test names the old test runs
	baseTest []byte   // the test file at the block base
	words    map[string]bool
	max      int
	targets  []string // B1396: --target product files, in the given order
}

// proofMutant is one byte-range replacement in one product file.
type proofMutant struct {
	file, abs         string
	start, end, line  int
	op, before, after string
	shared, fileOrder int
}

var (
	proofStrengthenWord  = regexp.MustCompile(`[A-Za-z]{4,}`)
	proofStrengthenVerb  = regexp.MustCompile(`%[-+# 0-9.*\[\]]*[a-zA-Z%]`)
	proofGeneratedHeader = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)
	proofMutantOps       = map[token.Token]token.Token{
		token.EQL: token.NEQ, token.NEQ: token.EQL, token.LSS: token.GEQ, token.GEQ: token.LSS,
		token.GTR: token.LEQ, token.LEQ: token.GTR, token.LAND: token.LOR, token.LOR: token.LAND,
	}
)

// withGoNames is the same go runner selecting other top-level tests.
func (r *prRunner) withGoNames(names []string) *prRunner {
	copied := *r
	copied.goNames = append([]string(nil), names...)
	sort.Strings(copied.goNames)
	escaped := make([]string, len(copied.goNames))
	for i, n := range copied.goNames {
		escaped[i] = regexp.QuoteMeta(n)
	}
	copied.argv = append([]string(nil), r.argv...)
	for i := 0; i+1 < len(copied.argv); i++ {
		if copied.argv[i] == "-run" {
			copied.argv[i+1] = "^(" + strings.Join(escaped, "|") + ")$"
		}
	}
	return &copied
}

// proofGoTestShape is a Go test file's Test functions (printed without
// comments), their names in file order and its string literal values.
func proofGoTestShape(file string, src []byte) (map[string]string, []string, []string, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, nil, err
	}
	names := prGoTestNames(parsed)
	printed := map[string]string{}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !slices.Contains(names, fn.Name.Name) {
			continue
		}
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, fn); err != nil {
			return nil, nil, nil, err
		}
		printed[fn.Name.Name] = buf.String()
	}
	imports := map[token.Pos]bool{}
	for _, spec := range parsed.Imports {
		imports[spec.Path.Pos()] = true
	}
	lits := []string{}
	ast.Inspect(parsed, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && !imports[lit.Pos()] {
			if value, err := strconv.Unquote(lit.Value); err == nil {
				lits = append(lits, value)
			}
		}
		return true
	})
	return printed, names, lits, nil
}

// planStrengthen checks the strengthen preconditions before the export is
// built (a refusal writes no row) and narrows the go runner to C.
func (rg *proofRG) planStrengthen(testCase string, hasCase bool) *proofOutcome {
	refuse := func(message string) *proofOutcome { return proofRefuse("red-green", message, 2) }
	if rg.hook == nil || rg.hook.runner.adapter != "go" {
		return refuse("--mechanism strengthen needs a Go test file run by the built-in go runner")
	}
	base, err := proofReadBaseFiles(rg.dir, rg.base, []string{rg.file})
	if err != nil {
		return proofRefuse("red-green", err.Error(), 1)
	}
	if base[rg.file] == nil {
		return refuse("--mechanism strengthen needs " + rg.file + " at the block base " + rg.base + "; the file is new there, so prove it with the revert mechanism")
	}
	tip, err := os.ReadFile(filepath.Join(rg.dir, rg.file))
	if err != nil {
		return proofRefuse("red-green", err.Error(), 1)
	}
	baseFns, baseNames, baseLits, err := proofGoTestShape(rg.file, base[rg.file])
	if err != nil {
		return refuse("the base version of " + rg.file + " cannot be parsed: " + err.Error())
	}
	tipFns, tipNames, tipLits, err := proofGoTestShape(rg.file, tip)
	if err != nil {
		return refuse("Go test file cannot be parsed: " + rg.file)
	}
	changed := []string{}
	for _, name := range tipNames {
		if old, ok := baseFns[name]; !ok || old != tipFns[name] {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return refuse("the test functions did not change: nothing to prove")
	}
	if hasCase {
		if !slices.Contains(changed, testCase) {
			return refuse("Go test case " + testCase + " did not change: nothing to prove")
		}
		changed = []string{testCase}
	}
	// The old side is the changed tests that exist at base; when the change
	// also adds a test (it may copy an unchanged base test), the old side is
	// every base test, so a mutant the old file already kills never counts.
	old := []string{}
	added := false
	for _, name := range changed {
		if _, ok := baseFns[name]; ok {
			old = append(old, name)
		} else {
			added = true
		}
	}
	if added || len(old) == 0 {
		old = baseNames
	}
	if len(old) == 0 {
		return refuse("the base version of " + rg.file + " declares no Test functions")
	}
	seen := map[string]bool{}
	for _, lit := range baseLits {
		seen[lit] = true
	}
	words := map[string]bool{}
	for _, lit := range tipLits {
		if seen[lit] {
			continue
		}
		for _, w := range proofStrengthenWord.FindAllString(lit, -1) {
			words[strings.ToLower(w)] = true
		}
	}
	rg.strengthen = &proofStrengthen{changed: changed, oldNames: old, baseTest: base[rg.file], words: words, max: proofStrengthenDefaultMax}
	rg.hook.runner = rg.hook.runner.withGoNames(changed)
	return nil
}

// planTargets checks the --target list (B1396) before the export is built, so
// a refusal writes no row and no file. A target is a product file of the
// test's Go module, named by its exact repo-relative path.
func (rg *proofRG) planTargets(value string) *proofOutcome {
	refuse := func(message string) *proofOutcome { return proofRefuse("red-green", "--target "+message, 2) }
	if value == "" {
		return refuse("needs at least one file")
	}
	module := filepath.Join(rg.dir, rg.hook.runner.goModule)
	targets := []string{}
next:
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			return refuse("has an empty entry")
		}
		rel := posixNormalize(item)
		if strings.HasPrefix(item, "/") || strings.ContainsAny(item, "\\\x00") || rel == ".." || strings.HasPrefix(rel, "../") {
			return refuse(item + " must be a repo-relative path inside the worktree")
		}
		if rel == ".code-forge" || strings.HasPrefix(rel, ".code-forge/") {
			return refuse(item + " cannot be under .code-forge/")
		}
		if !strings.HasSuffix(rel, ".go") {
			return refuse(item + " is not a .go file")
		}
		if strings.HasSuffix(rel, "_test.go") {
			return refuse(item + " is a _test.go file; name a product file")
		}
		// Each segment must be listed under this exact name (also on a
		// case-blind file system) and must not be a symlink.
		abs := rg.dir
		for _, segment := range strings.Split(rel, "/") {
			entries, err := os.ReadDir(abs)
			i := slices.IndexFunc(entries, func(e os.DirEntry) bool { return e.Name() == segment })
			if err != nil || i < 0 {
				return refuse(item + " is missing")
			}
			if entries[i].Type()&os.ModeSymlink != 0 {
				return refuse(item + " is a symlink or goes through one")
			}
			abs = filepath.Join(abs, segment)
		}
		if info, err := os.Lstat(abs); err != nil || !info.Mode().IsRegular() {
			return refuse(item + " is not a regular file")
		}
		for dir := filepath.Dir(abs); dir != module; dir = filepath.Dir(dir) {
			if info, err := os.Stat(filepath.Join(dir, "go.mod")); dir == filepath.Clean(rg.dir) || err == nil && info.Mode().IsRegular() {
				return refuse(item + " is in another Go module than " + rg.file)
			}
		}
		if inModule, err := filepath.Rel(module, abs); err != nil || strings.HasPrefix(filepath.ToSlash(inModule), "vendor/") {
			return refuse(item + " is under vendor/; vendored code belongs to other modules")
		}
		src, err := os.ReadFile(abs)
		if err != nil {
			return refuse(item + " cannot be read: " + err.Error())
		}
		if proofGeneratedHeader.Match(src) {
			return refuse(item + " is a generated file")
		}
		if _, err := parser.ParseFile(token.NewFileSet(), abs, src, parser.SkipObjectResolution); err != nil {
			return refuse(item + " cannot be parsed as Go: " + err.Error())
		}
		for _, have := range targets {
			if have == rel {
				continue next
			}
		}
		targets = append(targets, rel)
	}
	rg.strengthen.targets = targets
	return nil
}

// proofStrengthenMutants lists the mutants of the targets (B1396: in the given
// order), or without targets of every product file of the test's package
// directory; generated files are never mutated. String literals that share a word with a
// string the test change added first (most shared words first; each such
// literal emptied, then once per shared word with only that word dropped),
// then the rest in file and position order.
func proofStrengthenMutants(workDir, testFile string, words map[string]bool, targets []string) ([]proofMutant, error) {
	files, pkgName := targets, ""
	if len(targets) == 0 {
		testAbs := filepath.Join(workDir, testFile)
		head, err := parser.ParseFile(token.NewFileSet(), testAbs, nil, parser.PackageClauseOnly)
		if err != nil {
			return nil, err
		}
		pkgName = strings.TrimSuffix(head.Name.Name, "_test")
		entries, err := os.ReadDir(filepath.Dir(testAbs))
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.Type().IsRegular() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				files = append(files, filepath.ToSlash(filepath.Join(filepath.Dir(testFile), name)))
			}
		}
	}
	out := []proofMutant{}
	for fileOrder, rel := range files {
		abs := filepath.Join(workDir, rel)
		src, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		if proofGeneratedHeader.Match(src) {
			continue
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, abs, src, parser.SkipObjectResolution)
		if err != nil && len(targets) > 0 {
			return nil, err // a named target is never skipped in silence
		}
		if err != nil || len(targets) == 0 && parsed.Name.Name != pkgName {
			continue
		}
		skip := map[token.Pos]bool{}
		for _, spec := range parsed.Imports {
			skip[spec.Path.Pos()] = true
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if field, ok := n.(*ast.Field); ok && field.Tag != nil {
				skip[field.Tag.Pos()] = true
			}
			return true
		})
		add := func(pos token.Pos, length int, op, after string, shared int) {
			start := fset.Position(pos)
			out = append(out, proofMutant{file: rel, abs: abs, start: start.Offset, end: start.Offset + length, line: start.Line,
				op: op, before: string(src[start.Offset : start.Offset+length]), after: after, shared: shared, fileOrder: fileOrder})
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if skip[node.Pos()] {
					return true
				}
				switch node.Kind {
				case token.STRING:
					value, err := strconv.Unquote(node.Value)
					if err != nil {
						return true
					}
					sharedWords := []string{}
					for _, w := range proofStrengthenWord.FindAllString(value, -1) {
						w = strings.ToLower(w)
						if words[w] && !slices.Contains(sharedWords, w) {
							sharedWords = append(sharedWords, w)
						}
					}
					shared := len(sharedWords)
					add(node.Pos(), len(node.Value), "string-literal", proofMutateString(value), shared)
					// word-drop: one mutant per shared word, with only that
					// word gone, right after the whole-literal mutant (same
					// rank and position, so the stable sort keeps them there).
					for _, w := range sharedWords {
						if after, ok := proofDropWord(value, w); ok {
							add(node.Pos(), len(node.Value), "word-drop", strconv.Quote(after), shared)
						}
					}
				case token.INT:
					value, err := strconv.ParseInt(node.Value, 0, 64)
					if err != nil || value == 1<<63-1 {
						return true
					}
					add(node.Pos(), len(node.Value), "int-literal", strconv.FormatInt(value+1, 10), 0)
				}
			case *ast.BinaryExpr:
				if swap, ok := proofMutantOps[node.Op]; ok {
					op := "comparison"
					if node.Op == token.LAND || node.Op == token.LOR {
						op = "logical"
					}
					add(node.OpPos, len(node.Op.String()), op, swap.String(), 0)
				}
			case *ast.Ident:
				if node.Name == "true" || node.Name == "false" {
					after := "false"
					if node.Name == "false" {
						after = "true"
					}
					add(node.Pos(), len(node.Name), "boolean", after, 0)
				}
			}
			return true
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.shared > 0) != (b.shared > 0) {
			return a.shared > 0
		}
		if a.shared != b.shared {
			return a.shared > b.shared
		}
		if a.fileOrder != b.fileOrder {
			return a.fileOrder < b.fileOrder
		}
		return a.start < b.start
	})
	return out, nil
}

// proofMutateString is a different string literal: format verbs stay (so the
// mutant still builds and passes vet), the words go.
func proofMutateString(value string) string {
	if verbs := proofStrengthenVerb.FindAllString(value, -1); len(verbs) > 0 {
		return strconv.Quote("MUTANT " + strings.Join(verbs, " "))
	}
	if value != "" {
		return `""`
	}
	return `"MUTANT"`
}

// proofDropWord removes every whole-word occurrence of word (matched
// case-insensitively) from value, with one adjacent space, so no doubled space
// is left. It refuses when nothing changes or the format verbs would change
// (vet's printf check must still pass on the mutant).
func proofDropWord(value, word string) (string, bool) {
	var b strings.Builder
	last := 0
	for _, loc := range proofStrengthenWord.FindAllStringIndex(value, -1) {
		if strings.ToLower(value[loc[0]:loc[1]]) != word {
			continue
		}
		start, end := loc[0], loc[1]
		if end < len(value) && value[end] == ' ' {
			end++
		} else if start > last && value[start-1] == ' ' {
			start--
		}
		b.WriteString(value[last:start])
		last = end
	}
	b.WriteString(value[last:])
	after := b.String()
	if after == value || !slices.Equal(proofStrengthenVerb.FindAllString(after, -1), proofStrengthenVerb.FindAllString(value, -1)) {
		return "", false
	}
	return after, true
}

// proofShort bounds a mutant's source text in the row.
func proofShort(s string) string {
	if len(s) <= 200 {
		return s
	}
	cut := 200
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// runStrengthen is run() for --mechanism strengthen: the baselines, the
// mutant search, GREEN, the signed row and the JSON.
func (rg *proofRG) runStrengthen(workDir, testHash string, stdout, stderr io.Writer, fail func(error) int) int {
	st := rg.strengthen
	label := rg.label
	if journal, err := proofReadJournal(workDir); err != nil {
		return fail(err)
	} else if journal != nil {
		return fail(&proofError{"journal-present", "a red→green journal exists in " + workDir + " — an earlier run was interrupted; run code-forge proof restore first"})
	}
	env := proofTestEnv()
	for _, entry := range redgreen.GoEnv(nil) {
		key, value, _ := strings.Cut(entry, "=")
		env[key] = value
	}
	for _, argv := range rg.setup {
		if res := proofExec(argv, workDir, env, rg.runID, rg.timeout); !res.ok() {
			fmt.Fprint(stderr, "SETUP_FAILED "+label+"\n"+rgJSTrim(res.stdout+"\n"+res.stderr+"\n"+res.err)+"\n")
			return 1
		}
	}
	oldHook := &prHook{runner: rg.hook.runner.withGoNames(st.oldNames), file: rg.file, runID: rg.runID}
	refuse := func(message string) int {
		fmt.Fprint(stderr, "proof red-green: "+message+"\n")
		return 2
	}
	// withJournal changes files only under the journal and always restores.
	withJournal := func(files []string, body func() error) error {
		if err := proofWriteJournal(workDir, files, "strengthen", label); err != nil {
			return err
		}
		bodyErr := body()
		if _, err := proofRestoreJournal(workDir); err != nil {
			return err
		}
		return bodyErr
	}
	writeOld := func() error {
		return os.WriteFile(filepath.Join(workDir, rg.file), st.baseTest, 0o666)
	}
	tipNew, err := rg.hook.red(workDir, env, rg.timeout)
	if err != nil {
		return fail(err)
	}
	if tipNew.verdict != "NOT_RED" {
		return refuse(fmt.Sprintf("the changed tests %s do not pass on the unmutated tree (%s %s); nothing to strengthen", strings.Join(st.changed, ", "), tipNew.verdict, tipNew.kind))
	}
	var tipOld *prRed
	if err := withJournal([]string{rg.file}, func() error {
		if err := writeOld(); err != nil {
			return err
		}
		tipOld, err = oldHook.red(workDir, env, rg.timeout)
		return err
	}); err != nil {
		return fail(err)
	}
	if tipOld.verdict != "NOT_RED" {
		return refuse(fmt.Sprintf("the old test %s does not pass on the unmutated tree (%s %s); this is not a strengthening", strings.Join(st.oldNames, ", "), tipOld.verdict, tipOld.kind))
	}
	mutants, err := proofStrengthenMutants(workDir, rg.file, st.words, st.targets)
	if err != nil {
		return fail(err)
	}
	tried, invalid := 0, 0
	var found *proofMutant
	var killed *prRed
	for i := range mutants {
		if tried >= st.max {
			break
		}
		m := mutants[i]
		tried++
		src, err := os.ReadFile(m.abs)
		if err != nil {
			return fail(err)
		}
		mutated := append(append(append([]byte{}, src[:m.start]...), m.after...), src[m.end:]...)
		var newRed *prRed
		lives := false
		if err := withJournal([]string{m.file, rg.file}, func() error {
			if err := os.WriteFile(m.abs, mutated, 0o666); err != nil {
				return err
			}
			newRed, err = rg.hook.red(workDir, env, rg.timeout)
			if err != nil || newRed.verdict != "RED" || newRed.kind != "assertion" {
				return err
			}
			if err := writeOld(); err != nil {
				return err
			}
			oldRed, err := oldHook.red(workDir, env, rg.timeout)
			if err != nil {
				return err
			}
			lives = oldRed.verdict == "NOT_RED"
			return nil
		}); err != nil {
			return fail(err)
		}
		if newRed.verdict == "RED_INVALID" {
			invalid++
			continue
		}
		if lives {
			found, killed = &m, newRed
			break
		}
	}
	hint := ""
	if len(st.targets) == 0 {
		hint = ". For behaviour in another package, name its files with --target <file.go>."
	}
	redVerdict, redKind, green := "NOT_RED", "none", any(nil)
	proven := false
	if found != nil {
		redVerdict, redKind = "RED", "assertion"
		fmt.Fprintf(stderr, "RED %s (mutant %s:%d %s %s -> %s)\n", label, found.file, found.line, found.op, proofShort(found.before), proofShort(found.after))
		green = "NOT_GREEN"
		if tip, err := rg.hook.red(workDir, env, rg.timeout); err == nil && tip.verdict == "NOT_RED" {
			green = "GREEN"
		}
		fmt.Fprint(stderr, green.(string)+" "+label+"\n")
		proven = green == "GREEN"
	} else if tried < len(mutants) {
		fmt.Fprintf(stderr, "NOT_RED %s: no mutant the old test lets live fails the new test; stopped at the cap after %d of %d mutants (raise --max-mutants, up to %d, to try more)%s\n", rg.file, tried, len(mutants), proofStrengthenMaxCap, hint)
	} else {
		fmt.Fprintf(stderr, "NOT_RED %s: no mutant the old test lets live fails the new test (tried %d); the change adds no detectable check%s\n", rg.file, tried, hint)
	}
	covers := []string{}
	if proven {
		covers = []string{rg.file}
	}
	var failed any
	failedTests := []string{}
	if killed != nil {
		failed, failedTests = killed.failed, killed.failedTests
	}
	runnerFields := ledger.Object{
		{Key: "test_hash", Value: testHash},
		{Key: "runner", Value: "go"}, {Key: "failed_tests", Value: proofList(failedTests)},
		{Key: "env_keys", Value: proofList(rg.hook.runner.envKeys())},
	}
	if killed != nil && killed.output != "" {
		runnerFields = append(runnerFields, ledger.Field{Key: "red_output", Value: killed.output})
	}
	if found != nil {
		runnerFields = append(runnerFields, ledger.Field{Key: "mutant", Value: ledger.Object{
			{Key: "file", Value: found.file}, {Key: "line", Value: float64(found.line)}, {Key: "op", Value: found.op},
			{Key: "before", Value: proofShort(found.before)}, {Key: "after", Value: proofShort(found.after)},
		}})
	}
	runnerFields = append(runnerFields, ledger.Object{
		{Key: "mutants_tried", Value: float64(tried)}, {Key: "mutants_invalid", Value: float64(invalid)},
		{Key: "changed_tests", Value: proofList(st.changed)},
	}...)
	fields := ledger.Object{
		{Key: "step", Value: "red-green"}, {Key: "test", Value: label}, {Key: "mechanism", Value: "strengthen"},
		{Key: "red_kind", Value: redKind}, {Key: "red", Value: redVerdict}, {Key: "green", Value: green},
		{Key: "proven", Value: proven}, {Key: "failed", Value: failed}, {Key: "covers", Value: proofList(covers)},
	}
	fields = append(fields, runnerFields...)
	if err := proofRecord(rg.home, rg.runID, rg.blockID, rg.isolation, fields); err != nil {
		return fail(err)
	}
	out := ledger.Object{
		{Key: "block", Value: rg.blockID}, {Key: "test", Value: label}, {Key: "mechanism", Value: "strengthen"},
		{Key: "isolation", Value: rg.isolation}, {Key: "red", Value: redVerdict}, {Key: "red_kind", Value: redKind},
		{Key: "green", Value: green}, {Key: "proven", Value: proven},
	}
	out = append(out, runnerFields...)
	if rg.exp != nil {
		out = append(out, ledger.Field{Key: "export", Value: proofExportFields(ledger.Object{
			{Key: "dir", Value: rg.exp.dir}, {Key: "restored", Value: proofList(rg.exp.restored)}, {Key: "untracked", Value: proofList(rg.exp.untracked)},
		}, rg.exp, false)})
	}
	fmt.Fprint(stdout, proofJSON(out))
	if proven {
		return 0
	}
	return 1
}
