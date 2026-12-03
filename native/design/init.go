package design

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const ScreenTemplate = `<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Screen title</title><link rel="stylesheet" href="../../tokens/tokens.css">
<script>document.documentElement.dataset.theme = new URLSearchParams(location.hash.slice(1)).get('theme') || '';</script>
<body><main><h1>Screen title</h1><p>Describe this screen.</p></main></body></html>
`
const TokenCSS = `:root { color-scheme: light dark; --background: #fff; --foreground: #171717; --space: 1rem; font-family: system-ui, sans-serif; }
[data-theme=dark] { --background: #171717; --foreground: #fff; }
@media (prefers-color-scheme: dark) { :root:not([data-theme=light]) { --background: #171717; --foreground: #fff; } }
body { background: var(--background); color: var(--foreground); padding: var(--space); }
`

// Init creates missing files exclusively. Existing bytes are never replaced.
// Symlink components are refused, including links to locations within the tree.
func Init(project string) ([]string, error) {
	root := filepath.Join(project, "design")
	for _, rel := range []string{".", "tokens", "assets", "directions", "screens", "reviews"} {
		path := filepath.Join(root, rel)
		if info, err := os.Lstat(path); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s: symlink refused", path)
			}
			if !info.IsDir() {
				return nil, fmt.Errorf("%s: expected directory", path)
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	for _, rel := range []string{".", "tokens", "assets", "directions", "screens", "reviews"} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
			return nil, err
		}
	}
	name := filepath.Base(project)
	if strings.TrimSpace(name) == "" {
		name = "Project"
	}
	manifest, _ := json.MarshalIndent(Manifest{Name: name, Scope: []string{}, Widths: []int{390, 768, 1440}}, "", "  ")
	files := []struct{ path, content string }{
		{"design.json", string(manifest) + "\n"}, {"tokens/tokens.css", TokenCSS},
		{"tokens/system.html", `<!doctype html><html lang="en"><meta charset="utf-8"><title>Design tokens</title><link rel="stylesheet" href="tokens.css"><body><h1>Design tokens</h1><p>System font · light and dark surfaces · spacing: var(--space)</p></body></html>` + "\n"},
		{"screens/template.html", ScreenTemplate},
	}
	created := []string{}
	for _, file := range files {
		path := filepath.Join(root, file.path)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return created, err
		}
		_, writeErr := f.WriteString(file.content)
		closeErr := f.Close()
		if writeErr != nil {
			return created, writeErr
		}
		if closeErr != nil {
			return created, closeErr
		}
		created = append(created, file.path)
	}
	return created, nil
}
