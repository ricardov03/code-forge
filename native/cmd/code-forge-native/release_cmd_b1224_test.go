package main

// B1224: `code-forge release check` fails when the customer text names a doc the npm package does
// not ship (the 1.1.0 report: CHANGELOG, skill/SKILL.md and README.md named docs/hook.md while
// package.json "files" shipped only docs/reference), and passes once "files" ships it.

import (
	"path/filepath"
	"strings"
	"testing"
)

func b1224Package(files string) string {
	return strings.Replace(b799Package, `"version": "1.4.0",`, `"version": "1.4.0",`+"\n  \"files\": "+files+",", 1)
}

func TestB1224ReleaseCheckUnshippedDoc(t *testing.T) {
	f := newB799Fixture(t)
	f.write(filepath.Join(f.repo, "package.json"), b1224Package(`["bin", "skill", "docs/reference", "README.md", "CHANGELOG.md"]`))
	f.write(filepath.Join(f.repo, "docs", "hook.md"), "# Pre-commit review\n")
	f.write(filepath.Join(f.repo, "skill", "SKILL.md"), "# skill\n\nSee `docs/hook.md` for `--max`.\nWrite `docs/architecture.md` in your project.\n")
	f.write(filepath.Join(f.repo, "README.md"), "# pkg\n\n- [Pre-commit review](docs/hook.md)\n")
	f.git("add", "-A")
	f.git("commit", "-qm", "docs")
	f.git("push", "-q", "origin", "main")

	code, out, _ := f.call("release", "check")
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out)
	}
	b799Has(t, out,
		"FAIL  docs-ship 2 docs path(s) named in README.md, skill/, CHANGELOG.md [Unreleased] are not in the package: "+
			"README.md:3 names docs/hook.md, which the package does not ship; skill/SKILL.md:3 names docs/hook.md, which the package does not ship\n",
		`fix: add each doc to package.json "files" (for example "docs/*.md"), fix the link, or mark a maintainer-only doc with "!docs/<file>"`,
		"NOT READY: 1 check(s) failed: docs-ship\n")

	f.write(filepath.Join(f.repo, "package.json"), b1224Package(`["bin", "skill", "docs/reference", "docs/*.md", "README.md", "CHANGELOG.md"]`))
	f.git("commit", "-qam", "ship docs")
	f.git("push", "-q", "origin", "main")
	code, out, _ = f.call("release", "check")
	if code != 0 {
		t.Fatalf("exit %d, want 0\n%s", code, out)
	}
	b799Has(t, out, "ok    docs-ship 1 docs file(s) named in README.md, skill/, CHANGELOG.md [Unreleased] are in the package\n", "READY: every check passed\n")
}
