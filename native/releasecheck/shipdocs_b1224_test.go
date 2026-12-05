package releasecheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B1224: the 1.1.0 customer report. The CHANGELOG, skill/SKILL.md and README.md named
// docs/hook.md, but package.json "files" shipped only docs/reference.

const b1224OldFiles = `["bin", "schema", "skill", "docs/reference", "examples", "scripts/install.sh", "README.md", "CHANGELOG.md", "LICENSE"]`

const b1224Changelog = "# Changelog\n\n## [Unreleased]\n\n## [1.1.0] — 2026-12-04\n\n### Changed\n\n" +
	"- `code-forge hook install` waits up to 300 seconds. `docs/hook.md` documents `--max` (B1199).\n\n## [1.0.0] — 2026-12-03\n\n- `docs/old.md` (B1)\n"

func b1224Tree(t *testing.T, files string, extra map[string]string) string {
	t.Helper()
	root := t.TempDir()
	tree := map[string]string{
		"package.json":                 `{"name":"@x/pkg","version":"1.1.0","files":` + files + `}`,
		"CHANGELOG.md":                 b1224Changelog,
		"README.md":                    "# pkg\n\nSee [the hook](docs/hook.md#max) and [commands](docs/reference/commands.md).\n",
		"skill/SKILL.md":               "# skill\n\nThe hook: `docs/hook.md`.\nWrite `docs/architecture.md` in your project.\n",
		"skill/references/review.md":   "# review\n\nSee [low risk](../../docs/low-risk-review.md).\n",
		"docs/hook.md":                 "# hook\n",
		"docs/old.md":                  "# old\n",
		"docs/low-risk-review.md":      "# low\n",
		"docs/testing.md":              "# testing\n",
		"docs/reference/commands.md":   "# commands\n",
		"docs/reference/llms-full.txt": "version: 1.1.0\n",
	}
	for k, v := range extra {
		tree[k] = v
	}
	for rel, body := range tree {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if body == "" {
			continue
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func b1224Want(t *testing.T, c Check, status string, wants ...string) {
	t.Helper()
	if c.Name != "docs-ship" || c.Status != status {
		t.Fatalf("check %+v, want status %s", c, status)
	}
	for _, w := range wants {
		if !strings.Contains(c.Detail, w) {
			t.Fatalf("detail lacks %q:\n%s", w, c.Detail)
		}
	}
}

func TestB1224ShippedDocsCustomerSampleFails(t *testing.T) {
	root := b1224Tree(t, b1224OldFiles, nil)
	c := ShippedDocs(root)
	b1224Want(t, c, Fail,
		"4 docs path(s) named in README.md, skill/, CHANGELOG.md [1.1.0] are not in the package",
		"README.md:3 names docs/hook.md, which the package does not ship",
		"skill/SKILL.md:3 names docs/hook.md, which the package does not ship",
		"skill/references/review.md:3 names docs/low-risk-review.md, which the package does not ship",
		"CHANGELOG.md:9 names docs/hook.md, which the package does not ship")
	if strings.Contains(c.Detail, "docs/architecture.md") || strings.Contains(c.Detail, "docs/old.md") || strings.Contains(c.Detail, "reference/") {
		t.Fatalf("counted a customer path, an older release or a shipped doc:\n%s", c.Detail)
	}
	if !strings.Contains(c.Fix, `"docs/*.md"`) {
		t.Fatalf("fix %q", c.Fix)
	}
}

func TestB1224ShippedDocsFixedTreePasses(t *testing.T) {
	files := `["bin", "skill", "docs/reference", "docs/*.md", "!docs/testing.md", "README.md", "CHANGELOG.md"]`
	unreleased := strings.Replace(b1224Changelog, "## [Unreleased]\n", "## [Unreleased]\n\n### Fixed\n\n- `docs/testing.md` shows the shard run (B9).\n", 1)
	root := b1224Tree(t, files, map[string]string{"CHANGELOG.md": unreleased})
	b1224Want(t, ShippedDocs(root), OK, "3 docs file(s) named in README.md, skill/, CHANGELOG.md [Unreleased] are in the package")

	// Without the "!" entry the maintainer doc is shipped, so the check still passes; with no
	// docs glob at all the [Unreleased] mention of an existing unshipped doc fails.
	root = b1224Tree(t, `["skill", "docs/reference", "docs/hook.md", "docs/low-risk-review.md", "README.md"]`, map[string]string{"CHANGELOG.md": unreleased})
	b1224Want(t, ShippedDocs(root), Fail, "CHANGELOG.md:7 names docs/testing.md, which the package does not ship")
}

func TestB1224ShippedDocsBrokenLinkAndScope(t *testing.T) {
	files := `["skill", "docs/**/*.md", "README.md"]`
	root := b1224Tree(t, files, map[string]string{"README.md": "# pkg\n\n[gone](./docs/gone.md) and https://example.com/docs/x.md\n"})
	b1224Want(t, ShippedDocs(root), Fail, "README.md:3 links docs/gone.md, which does not exist")

	for name, pkg := range map[string]string{
		"no files": `{"name":"p","version":"1.0.0"}`,
		"private":  `{"name":"p","version":"1.0.0","private":true,"files":["bin"]}`,
	} {
		root := b1224Tree(t, b1224OldFiles, map[string]string{"package.json": pkg})
		if c := ShippedDocs(root); c.Status != Skip {
			t.Fatalf("%s: %+v", name, c)
		}
	}
}

func TestB1224FilesRules(t *testing.T) {
	rules := filesRules([]string{"docs/reference", "./docs/*.md", "docs/**/*.json", "!docs/testing.md", "skill/"})
	for p, want := range map[string]string{
		"docs/reference/commands.md":   shipYes,
		"docs/hook.md":                 shipYes,
		"docs/examples/site/brief.md":  shipUnlisted,
		"docs/a/b/c.json":              shipYes,
		"docs/testing.md":              shipNegated,
		"skill/references/x.md":        shipYes,
		"docs/reference2/commands.md":  shipUnlisted,
		"docs/reference/llms-full.txt": shipYes,
	} {
		if got := shipState(rules, p); got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
}
