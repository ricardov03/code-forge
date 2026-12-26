package review

import (
	"fmt"
	"math/rand"
	"path"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// B1421: the importers of a web file are found without a full scan each time,
// and the related files stay the same.

func b1421IO(files map[string]string) relatedIO {
	return relatedIO{
		read: func(rel string) *string {
			if text, ok := files[rel]; ok {
				return &text
			}
			return nil
		},
		list: func() []string {
			out := []string{}
			for rel := range files {
				out = append(out, rel)
			}
			sort.Strings(out)
			return out
		},
	}
}

// b1421FullScan gives, for each file, the related files that a scan of every
// text gives: no filter, no memo.
func b1421FullScan(files map[string]string) map[string][]string {
	targets := map[string][]string{}
	for rel, text := range files {
		for _, spec := range relSpecifiers(text, rel) {
			if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
				continue
			}
			if i := strings.IndexAny(spec, "?#"); i >= 0 {
				spec = spec[:i]
			}
			if strings.HasSuffix(spec, "/") {
				continue
			}
			target := path.Join(path.Dir(rel), spec)
			candidates := []string{target}
			if posixExtname(target) == "" {
				for _, e := range relExtensions {
					candidates = append(candidates, target+e)
				}
				for _, e := range relExtensions {
					candidates = append(candidates, target+"/index"+e)
				}
			}
			for _, c := range candidates {
				if _, ok := files[c]; ok && relSafePath(target) {
					targets[rel] = append(targets[rel], c)
					break
				}
			}
		}
	}
	out := map[string][]string{}
	for file := range files {
		related := map[string]bool{}
		for _, own := range targets[file] {
			related[own] = true
		}
		for importer, list := range targets {
			hit := false
			for _, c := range list {
				hit = hit || c == file
			}
			if !hit {
				continue
			}
			related[importer] = true
			for _, c := range list {
				if relIsStyle(lowerExt(file)) && relIsStyle(lowerExt(c)) {
					related[c] = true
				}
			}
		}
		delete(related, file)
		list := []string{}
		for rel := range related {
			list = append(list, rel)
		}
		out[file] = relFirst12(list)
	}
	return out
}

func TestB1421SameRelatedFilesAsFullScan(t *testing.T) {
	cases := []struct {
		name, file string
		files      map[string]string
		want       []string
	}{
		{"by name, with and without extension", "src/card.vue", map[string]string{
			"src/card.vue": "<template/>",
			"src/a.ts":     "import card from './card.vue'",
			"src/b.ts":     "const c = require('./card')",
			"lib/c.js":     "import { x } from '../src/card'",
			"src/d.ts":     "// ./card.vue\nconst card = 'card'",
			"src/e.ts":     "import card from 'card'",
		}, []string{"lib/c.js", "src/a.ts", "src/b.ts"}},
		{"directory import", "src/widget/index.ts", map[string]string{
			"src/widget/index.ts": "export {}",
			"src/a.ts":            "import './widget'",
			"src/b.ts":            "import './widget/index'",
			"src/c.ts":            "import './widget/index.ts'",
			"src/d.ts":            "import './gadget'",
		}, []string{"src/a.ts", "src/b.ts", "src/c.ts"}},
		{"dot-only import of an index file", "src/widget/index.ts", map[string]string{
			"src/widget/index.ts":   "export {}",
			"src/widget/a.ts":       "import './.'",
			"src/widget/sub/b.ts":   "import '../.'",
			"src/widget/sub/c.ts":   "import './..'",
			"src/widget/sub/d.ts":   "import '..'",
			"src/widget/x/y/e.jsx":  "import(\"../..\")",
			"src/widget/x/y/f.html": "<script src=../..></script>",
		}, []string{"src/widget/a.ts", "src/widget/sub/b.ts", "src/widget/sub/c.ts", "src/widget/x/y/e.jsx", "src/widget/x/y/f.html"}},
		{"dot-only import of a file named like the folder", "src/widget.ts", map[string]string{
			"src/widget.ts":   "export {}",
			"src/widget/a.ts": "import './.'",
		}, []string{"src/widget/a.ts"}},
		{"index file at the root", "index.ts", map[string]string{
			"index.ts": "export {}",
			"a.ts":     "import './index'",
			"b.ts":     "import './.'",
		}, []string{"a.ts"}},
		{"bare dots in style and markup", "theme/index.css", map[string]string{
			"theme/index.css":  "a{}",
			"theme/a.css":      "@import '.';",
			"theme/sub/b.scss": "@import url(..);",
			"theme/sub/c.scss": "@import url( \"..\" );",
			"theme/sub/d.html": "<link rel=stylesheet href=..>",
			"theme/sub/e.vue":  "<link href='..?x'>",
			"theme/sub/f.css":  ".b { margin: .5em }",
		}, []string{"theme/a.css", "theme/sub/b.scss", "theme/sub/c.scss", "theme/sub/d.html", "theme/sub/e.vue"}},
		{"comment inside a path, and style siblings", "css/base.css", map[string]string{
			"css/base.css":  "a{}",
			"css/other.css": "b{}",
			"css/all.css":   "@import './ba/* x */se.css';\n@import './other.css';",
			"page.html":     "<link href=\"css/b<!-- x -->ase.css\">",
			"css/far.css":   "@import './none.css';",
		}, []string{"css/all.css", "css/other.css", "page.html"}},
		{"query and hash", "src/icon.html", map[string]string{
			"src/icon.html": "<b></b>",
			"src/a.ts":      "import './icon.html?raw'",
			"src/b.ts":      "import './icon#x'",
			"src/icon/c.ts": "import './.?raw'",
			"src/icon/d.ts": "import './.#x'",
		}, []string{"src/a.ts", "src/b.ts", "src/icon/c.ts", "src/icon/d.ts"}},
	}
	for _, c := range cases {
		if got := relatedFiles(c.file, b1421IO(c.files)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
		if got := b1421FullScan(c.files)[c.file]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: the full scan of this test gives %v, want %v", c.name, got, c.want)
		}
	}

	files := b1421Fixture(rand.New(rand.NewSource(1421)), 300)
	want := b1421FullScan(files)
	filled := 0
	for _, list := range want {
		if len(list) > 0 {
			filled++
		}
	}
	if len(files) != 300 || filled < len(files)/2 {
		t.Fatalf("the fixture is too thin: %d files, %d with related files", len(files), filled)
	}
	// Tickets run at the same time in one worker.
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for file := range files {
				if got := relatedFiles(file, b1421IO(files)); !reflect.DeepEqual(got, want[file]) {
					t.Errorf("%s: got %v, the full scan gives %v", file, got, want[file])
				}
			}
		}()
	}
	wg.Wait()
}

// b1421Fixture is a small mixed web project: names and folders that repeat,
// and imports in every form, right and wrong.
func b1421Fixture(r *rand.Rand, n int) map[string]string {
	pick := func(list ...string) string { return list[r.Intn(len(list))] }
	dirs := []string{"", "app/", "app/card/", "app/card/parts/", "app/index/", "lib/", "lib/nav/"}
	names := []string{"index", "card", "nav", "base", "app", "parts", "a.b", "x"}
	files := map[string]string{}
	for tries := 0; len(files) < n && tries < 20*n; tries++ {
		files[pick(dirs...)+pick(names...)+pick("", "", "1", "2")+pick(relExtensions...)] = ""
	}
	rels := b1421IO(files).list()
	for _, rel := range rels {
		ext := lowerExt(rel)
		var b strings.Builder
		for range 1 + r.Intn(4) {
			spec := pick("./", "../", "../../", "./../", "") + pick("", "", "card/", "parts/", "nav/", "../") + pick(append(names, ".", "..", "")...)
			if r.Intn(3) == 0 {
				spec += pick(relExtensions...)
			}
			if r.Intn(2) == 0 { // a file of this project
				target := rels[r.Intn(len(rels))]
				spec = "./" + strings.Repeat("../", strings.Count(rel, "/")) + pick(target, strings.TrimSuffix(target, posixExtname(target)), path.Dir(target))
			}
			spec += pick("", "", "", "?raw", "#x")
			if len(spec) > 3 && r.Intn(5) == 0 {
				at := 1 + r.Intn(len(spec)-1)
				spec = spec[:at] + pick("/* c */", "<!-- c -->") + spec[at:]
			}
			quote := pick("'", "\"")
			script := pick("import %s;\n", "import a, { b } from %s\n", "const c = require(%s);\n", "await import(%s)\n", "// import %s\n", "s.split('.')\n")
			style := pick("@import %s;\n", "@import url(%s);\n", ".x { margin: .5em } /* %s */\n")
			markup := pick("<script src=%s></script>\n", "<link rel=stylesheet href=%s>\n", "<!-- <script src=%s> -->\n")
			form := script
			switch {
			case relIsStyle(ext):
				form = style
			case ext == ".html" || ext == ".htm" || ext == ".vue" || ext == ".astro":
				form = pick(script, style, markup)
			}
			value := quote + spec + quote
			if form != script && r.Intn(3) == 0 {
				value = spec
			}
			b.WriteString(strings.Replace(form, "%s", value, 1))
		}
		files[rel] = b.String()
	}
	return files
}

var b1421Nonce atomic.Int64

// b1421Scan runs relatedFiles with every import pattern taken away, so a scan
// of any text stops it. It gives the result, or the file that was scanned.
func b1421Scan(file string, files map[string]string) (got []string, scanned string) {
	token, comment, style, tag := relTokenRE, relCommentRE, relImportRE, relTagRE
	relTokenRE, relCommentRE, relImportRE, relTagRE = nil, nil, nil, nil
	last := ""
	defer func() {
		relTokenRE, relCommentRE, relImportRE, relTagRE = token, comment, style, tag
		if recover() != nil {
			got, scanned = nil, last
		}
	}()
	rio := b1421IO(files)
	read := rio.read
	rio.read = func(rel string) *string { last = rel; return read(rel) }
	return relatedFiles(file, rio), ""
}

func TestB1421ScansOnlyCandidatesOnce(t *testing.T) {
	// A text that no other run in this process has seen.
	fresh := func(text string) string { return fmt.Sprintf("let run%d = 0\n%s", b1421Nonce.Add(1), text) }
	files := map[string]string{
		"src/card.ts":  fresh("import './own'"),
		"src/own.ts":   fresh("export {}"),
		"src/user.ts":  fresh("import './card'"),
		"src/user.vue": fresh("<script src=./card.ts></script>"),
	}
	want := []string{"src/own.ts", "src/user.ts", "src/user.vue"}
	if got := relatedFiles("src/card.ts", b1421IO(files)); !reflect.DeepEqual(got, want) {
		t.Fatalf("first read: got %v, want %v", got, want)
	}
	if got, scanned := b1421Scan("src/card.ts", files); scanned != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("second read of the same content: got %v, want %v; scanned again: %q", got, want, scanned)
	}

	files["src/other.ts"] = fresh("import './nav'\nimport x from '../lib/x.js'\nx.split('.')")
	files["src/other.css"] = fresh("@import './base.css';\n.a { margin: .5em }")
	files["src/other.vue"] = fresh("<template><p>a. b</p></template>\n<script>import './nav'</script>")
	if got, scanned := b1421Scan("src/card.ts", files); scanned != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("new files that cannot name card: got %v, want %v; scanned: %q", got, want, scanned)
	}

	// The check itself: a new text that names card must be scanned.
	files["src/last.ts"] = fresh("import './card'")
	if _, scanned := b1421Scan("src/card.ts", files); scanned != "src/last.ts" {
		t.Errorf("a new text that names card: scanned %q, want src/last.ts", scanned)
	}
}

func TestB1421ChangedImporterIsSeen(t *testing.T) {
	files := map[string]string{
		"src/card.ts": "export {}",
		"src/a.ts":    "import './card'",
		"src/b.ts":    "import './nav'",
	}
	steps := []struct {
		rel, text string
		want      []string
	}{
		{"src/a.ts", "import './card'", []string{"src/a.ts"}},
		{"src/b.ts", "import './card'", []string{"src/a.ts", "src/b.ts"}},
		{"src/a.ts", "// card is gone", []string{"src/b.ts"}},
		{"src/a.ts", "import './card'", []string{"src/a.ts", "src/b.ts"}},
		{"src/b.ts", "", []string{"src/a.ts"}},
	}
	for i, step := range steps {
		files[step.rel] = step.text
		if got := relatedFiles("src/card.ts", b1421IO(files)); !reflect.DeepEqual(got, step.want) {
			t.Errorf("step %d: got %v, want %v", i, got, step.want)
		}
	}

	// The same text means other imports under another extension.
	text := "import './card.css'"
	same := map[string]string{"card.css": "", "a.css": text, "a.ts": text}
	if got := relatedFiles("card.css", b1421IO(same)); !reflect.DeepEqual(got, []string{"a.ts"}) {
		t.Errorf("one text as css and as ts: got %v, want only a.ts", got)
	}
}

// A guard: a long process keeps a bounded part of the specifiers, and nothing
// of the texts they came from.
func TestB1421KeepsBoundedMemory(t *testing.T) {
	heap := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	for i := range 6 {
		name := fmt.Sprintf("%d%s.css", i, strings.Repeat("x", 1<<20))
		files := map[string]string{"a.css": "@import './" + name + "';", name: ""}
		if got := relatedFiles("a.css", b1421IO(files)); len(got) != 1 || got[0] != name {
			t.Fatalf("file %d: the import is not in the related files", i)
		}
		if i > 3 {
			continue
		}
		files = map[string]string{"a.ts": fmt.Sprintf("import './b' //%d%s", i, strings.Repeat("y", 1<<20)), "b.ts": ""}
		if got := relatedFiles("a.ts", b1421IO(files)); !reflect.DeepEqual(got, []string{"b.ts"}) {
			t.Fatalf("text %d: got %v, want b.ts", i, got)
		}
	}
	if after := heap(); after > before+(5<<20) {
		t.Errorf("%d MiB more on the heap after 6 MiB of specifiers and 4 MiB of text, want at most 5", (after-before)>>20)
	}
}
