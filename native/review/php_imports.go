package review

// B1383: a PHP file's namespace line and top-level `use` imports, shown as a
// read-only packet section even when those lines sit outside the diff
// windows, so the reviewer sees where an imported class really lives.

import (
	"encoding/json"
	"path"
	"sort"
	"strconv"
	"strings"
)

// phpImportsMaxLines caps the section; longer lists end with "…".
const phpImportsMaxLines = 60

const phpImportsHeading = "## php namespace and imports (read-only context, not changed code: never report findings on these lines)"

type phpToken struct {
	value      string
	start, end int
}

func phpIdentByte(c byte, first bool) bool {
	return c == '_' || c == '\\' || c >= 0x80 || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (!first && c >= '0' && c <= '9')
}

// phpTokens splits PHP code into identifiers (qualified names included),
// variables and single punctuation, skipping inline HTML, comments, strings
// and heredocs. An open or close tag becomes a ";" token.
func phpTokens(src string) []phpToken {
	out := []phpToken{}
	n := len(src)
	i := 0
	inPHP := false
	for i < n {
		if !inPHP {
			j := strings.Index(src[i:], "<?")
			if j < 0 {
				break
			}
			i += j + 2
			if strings.HasPrefix(strings.ToLower(src[i:]), "php") {
				i += 3
			} else if strings.HasPrefix(src[i:], "=") {
				i++
			}
			inPHP = true
			out = append(out, phpToken{";", i, i})
			continue
		}
		c := src[i]
		switch {
		case c == '?' && i+1 < n && src[i+1] == '>':
			out = append(out, phpToken{";", i, i + 2})
			i += 2
			inPHP = false
		case c == '/' && i+1 < n && src[i+1] == '*':
			if j := strings.Index(src[i+2:], "*/"); j >= 0 {
				i += j + 4
			} else {
				i = n
			}
		case (c == '/' && i+1 < n && src[i+1] == '/') || (c == '#' && !(i+1 < n && src[i+1] == '[')):
			for i < n && src[i] != '\n' && !(src[i] == '?' && i+1 < n && src[i+1] == '>') {
				i++
			}
		case c == '\'' || c == '"' || c == '`':
			i++
			for i < n && src[i] != c {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i++
		case c == '<' && strings.HasPrefix(src[i:], "<<<"):
			j := i + 3
			for j < n && (src[j] == ' ' || src[j] == '\t') {
				j++
			}
			k := j
			for k < n && src[k] != '\n' && src[k] != '\r' {
				k++
			}
			label := strings.Trim(strings.TrimSpace(src[j:k]), `'"`)
			if label == "" {
				out = append(out, phpToken{"<", i, i + 1})
				i++
				continue
			}
			i = n
			for p := k; p < n; {
				q := strings.IndexByte(src[p+1:], '\n')
				lineEnd := n
				if q >= 0 {
					lineEnd = p + 1 + q
				}
				line := strings.TrimLeft(src[min(p+1, n):lineEnd], " \t")
				if strings.HasPrefix(line, label) && (len(line) == len(label) || !phpIdentByte(line[len(label)], false)) {
					i = lineEnd - len(line) + len(label)
					break
				}
				p = lineEnd
			}
		case c == '$' || phpIdentByte(c, true):
			j := i + 1
			for j < n && phpIdentByte(src[j], false) {
				j++
			}
			out = append(out, phpToken{src[i:j], i, j})
			i = j
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		default:
			out = append(out, phpToken{src[i : i+1], i, i + 1})
			i++
		}
	}
	return out
}

// phpImportStatements is the tokens of the file's namespace declarations
// (through ";" or "{") and top-level use imports (through ";"). Trait uses
// inside a class body and closure use (...) clauses are not imports.
func phpImportStatements(src string) [][]phpToken {
	toks := phpTokens(src)
	stmts := [][]phpToken{}
	stack := []bool{} // per open brace: true when it opens a namespace block
	topLevel := func() bool {
		for _, ns := range stack {
			if !ns {
				return false
			}
		}
		return true
	}
	nsBrace := false
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		word := strings.ToLower(t.value)
		atStart := i == 0 || toks[i-1].value == ";" || toks[i-1].value == "{" || toks[i-1].value == "}"
		next := ""
		if i+1 < len(toks) {
			next = toks[i+1].value
		}
		nsDecl := word == "namespace" && next != "" && (next == "{" || phpIdentByte(next[0], true))
		useDecl := word == "use" && next != "" && next != "("
		if atStart && topLevel() && (nsDecl || useDecl) {
			j := i + 1
			for j < len(toks) && toks[j].value != ";" && !(word == "namespace" && toks[j].value == "{") {
				j++
			}
			if j >= len(toks) {
				break
			}
			stmts = append(stmts, toks[i:j+1])
			if toks[j].value == "{" {
				nsBrace = true
				i = j - 1
				continue
			}
			i = j
			continue
		}
		switch t.value {
		case "{":
			stack = append(stack, nsBrace)
			nsBrace = false
		case "}":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return stmts
}

// phpImportRanges is the [start, end] line pairs (1-based) of those statements.
func phpImportRanges(src string) [][2]int {
	lineOf := func(off int) int { return strings.Count(src[:off], "\n") + 1 }
	ranges := [][2]int{}
	for _, st := range phpImportStatements(src) {
		ranges = append(ranges, [2]int{lineOf(st[0].start), lineOf(st[len(st)-1].start)})
	}
	return ranges
}

// phpUseClasses is the fully qualified class names a file imports: plain,
// aliased, comma-listed and grouped forms; use function / use const skipped.
func phpUseClasses(src string) []string {
	names := []string{}
	add := func(prefix string, clause []phpToken) {
		if len(clause) == 0 {
			return
		}
		if w := strings.ToLower(clause[0].value); w == "function" || w == "const" {
			return
		}
		names = append(names, strings.TrimLeft(prefix+clause[0].value, `\`))
	}
	for _, st := range phpImportStatements(src) {
		if strings.ToLower(st[0].value) != "use" || len(st) < 2 {
			continue
		}
		if w := strings.ToLower(st[1].value); w == "function" || w == "const" {
			continue
		}
		body := st[1 : len(st)-1]
		start, depth, prefix := 0, 0, ""
		for k := 0; k <= len(body); k++ {
			if k < len(body) && body[k].value == "{" {
				if k > start {
					prefix = body[k-1].value
				}
				depth++
				start = k + 1
				continue
			}
			if k == len(body) || body[k].value == "," || body[k].value == "}" {
				if k > start && (k == len(body) || body[k].value != "}" || depth > 0) {
					add(prefix, body[start:k])
				}
				if k < len(body) && body[k].value == "}" {
					depth, prefix = max(0, depth-1), ""
				}
				start = k + 1
			}
		}
	}
	return names
}

// phpPSR4Related is the tracked files composer.json's autoload and
// autoload-dev psr-4 maps give for the classes file imports (B1383 step 2).
func phpPSR4Related(file string, rio relatedIO) []string {
	text, composer := rio.read(file), rio.read("composer.json")
	if text == nil || composer == nil {
		return nil
	}
	var cfg map[string]map[string]map[string]any
	_ = json.Unmarshal([]byte(*composer), &cfg)
	tracked := map[string]bool{}
	for _, rel := range rio.list() {
		tracked[rel] = true
	}
	out := []string{}
	for _, name := range phpUseClasses(*text) {
		for _, section := range []string{"autoload", "autoload-dev"} {
			for prefix, dirs := range cfg[section]["psr-4"] {
				if prefix == "" || !strings.HasPrefix(name, prefix) {
					continue
				}
				list, _ := dirs.([]any)
				if one, ok := dirs.(string); ok {
					list = []any{one}
				}
				for _, dir := range list {
					d, _ := dir.(string)
					rel := path.Clean(path.Join(d, strings.ReplaceAll(name[len(prefix):], `\`, "/")+".php"))
					if tracked[rel] && rel != file && relSafePath(rel) {
						out = append(out, rel)
					}
				}
			}
		}
	}
	return out
}

// phpImportsSection is the read-only section for a .php file, "" for any
// other file or a PHP file without namespace or use lines.
func phpImportsSection(file string, content *string) string {
	if content == nil || lowerExt(file) != ".php" {
		return ""
	}
	ranges := phpImportRanges(*content)
	if len(ranges) == 0 {
		return ""
	}
	lines := SplitLines(content)
	set := map[int]bool{}
	for _, r := range ranges {
		for n := r[0]; n <= r[1] && n <= len(lines); n++ {
			set[n] = true
		}
	}
	nums := make([]int, 0, len(set))
	for n := range set {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	out := []string{phpImportsHeading, "### " + file}
	for k, n := range nums {
		if k == phpImportsMaxLines {
			out = append(out, "…")
			break
		}
		out = append(out, strconv.Itoa(n)+"| "+lines[n-1])
	}
	return strings.Join(out, "\n")
}

// withPHPImports puts the PHP section right after the context text.
func withPHPImports(context, php string) string {
	if php == "" {
		return context
	}
	if context == "" {
		context = "(none)"
	}
	return context + "\n" + php
}
