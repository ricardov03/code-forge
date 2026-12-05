package main

// B1227: every customer install printed "docs: none". `docs path` and `docs sync`
// looked for <root>/docs/reference/llms-full.txt, a file no release ever shipped,
// and the published llms-full.txt has no `version:` line, so the sync never kept
// it either. The 1.1.0 upgrade printed "docs: none (remote version missing,
// installed 1.1.0; no packed copy)". The package ships docs/*.md and
// docs/reference/commands.json, and that folder is now the packed copy.

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
)

// The site's published llms-full.txt as served for 1.1.0: no `version:` line.
const b1227SiteBody = "# code-forge docs\n\n> Setup, concepts, tutorials, and reference pages for code-forge.\n\n" +
	"Index: https://code-forge-ai.pages.dev/docs/llms.txt\n\n# code-forge docs\n"

// b1227Install lays out a global npm install of 1.1.0 the way npm writes it: the
// main package with its shipped docs and, beside it, the platform package that
// holds the binary.
func b1227Install(t *testing.T, docs map[string]string) docsFixture {
	t.Helper()
	lib, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	scope := filepath.Join(lib, "lib", "node_modules", "@codedology")
	pkg, home := filepath.Join(scope, "code-forge"), filepath.Join(lib, "home")
	writeDocsFile(t, filepath.Join(pkg, "package.json"), "{\n  \"name\": \"@codedology/code-forge\",\n  \"version\": \"1.1.0\"\n}\n")
	writeDocsFile(t, filepath.Join(pkg, "README.md"), "# code-forge\n")
	writeDocsFile(t, filepath.Join(home, ".keep"), "")
	for rel, body := range docs {
		writeDocsFile(t, filepath.Join(pkg, filepath.FromSlash(rel)), body)
	}
	exe := placeDocsBinary(t, filepath.Join(scope, "code-forge-linux-x64", "bin"))
	return docsFixture{t: t, exe: exe, pkg: pkg, home: home,
		synced: filepath.Join(home, ".code-forge", "docs", "llms-full.txt"),
		packed: filepath.Join(pkg, "docs")}
}

func TestB1227DocsPathInstalledPackage(t *testing.T) {
	url := docsServer(t, http.StatusOK, b1227SiteBody)
	for _, tc := range []struct {
		name string
		docs map[string]string
	}{
		{"shipped 1.1.1 docs", map[string]string{
			"docs/README.md":                        "# code-forge documentation\n",
			"docs/getting-started.md":               "# Getting started\n",
			"docs/reference/commands.json":          "{\"commands\":[]}\n",
			"docs/reference/commands.md":            "# Commands\n",
			"docs/reference/config.md":              "# Config\n",
			"docs/reference/blocks.json":            "{}\n",
			"docs/reference/command-summaries.json": "[]\n"}},
		{"reference only (1.1.0 files list)", map[string]string{"docs/reference/commands.json": "{}\n"}},
		{"markdown only", map[string]string{"docs/hook.md": "# Hook\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := b1227Install(t, tc.docs)
			code, out, errOut := f.call(url, "docs", "path")
			if code != 0 || out != f.packed+"\n" || errOut != "" {
				t.Fatalf("docs path = %d %q %q; want 0 and the installed docs folder %s", code, out, errOut, f.packed)
			}
			code, out, _ = f.call(url, "docs", "path", "--json")
			var got map[string]string
			if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got["path"] != f.packed || got["source"] != "packed" {
				t.Fatalf("docs path --json = %d %q; want {path: %s, source: packed}", code, out, f.packed)
			}
			// The remote check stays strict: a body with no version line is
			// not kept, and the packed folder of the installed version is.
			code, out, errOut = f.call(url, "docs", "sync")
			if code != 0 || out != "docs: kept packed 1.1.0\n" {
				t.Fatalf("docs sync = %d %q %q; want 0 and kept packed 1.1.0", code, out, errOut)
			}
			code, out, _ = f.call(url, "docs", "sync", "--json")
			got = nil
			if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got["status"] != "kept-packed" || got["version"] != "1.1.0" ||
				got["path"] != f.packed || got["reason"] != "remote version missing, installed 1.1.0" {
				t.Fatalf("docs sync --json = %d %q; want kept-packed 1.1.0 at %s with the remote reason", code, out, f.packed)
			}
		})
	}
}

// A package with no shipped docs (an empty docs folder, or only an image) still
// has none, so `docs path` does not point at a folder with nothing to read.
func TestB1227DocsPathEmptyFolderIsNone(t *testing.T) {
	url := docsServer(t, http.StatusOK, b1227SiteBody)
	for _, docs := range []map[string]string{nil, {"docs/marketing/logo.svg": "<svg/>\n"}, {"docs/reference/config.md.bak": "x\n"}} {
		f := b1227Install(t, docs)
		code, out, errOut := f.call(url, "docs", "path")
		if code != 1 || out != "" || errOut != "docs: none; run code-forge docs sync\n" {
			t.Fatalf("docs path %v = %d %q %q; want exit 1 and the none line", docs, code, out, errOut)
		}
		code, out, _ = f.call(url, "docs", "sync")
		if code != 0 || out != "docs: none (remote version missing, installed 1.1.0; no packed copy)\n" {
			t.Fatalf("docs sync %v = %d %q; want the none line", docs, code, out)
		}
	}
}
