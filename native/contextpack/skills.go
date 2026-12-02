package contextpack

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// skillGlob matches path segments, with ** spanning zero or more directories.
func skillGlob(pattern, file string) bool {
	p, f := strings.Split(pattern, "/"), strings.Split(file, "/")
	var match func(int, int) bool
	match = func(i, j int) bool {
		if i == len(p) {
			return j == len(f)
		}
		if p[i] == "**" {
			return match(i+1, j) || (j < len(f) && match(i, j+1))
		}
		if j == len(f) {
			return false
		}
		ok, _ := path.Match(p[i], f[j])
		return ok && match(i+1, j+1)
	}
	return match(0, 0)
}

// stackSkill is the local rules fallback: explicit paths bypass selection;
// glob candidates with recognized stack names must match an owned file.
func stackSkill(file string, owned []any) bool {
	name := strings.ToLower(path.Base(path.Dir(file)))
	var suffixes []string
	switch {
	case strings.Contains(name, "tailwind"):
		suffixes = []string{".css", ".html", ".vue", ".jsx", ".tsx", ".blade.php"}
	case strings.Contains(name, "laravel"):
		suffixes = []string{".php", "composer.json", "composer.lock", "artisan"}
	case strings.Contains(name, "vue"):
		suffixes = []string{".vue", "nuxt.config.ts", "nuxt.config.js"}
	case name == "go" || name == "golang":
		suffixes = []string{".go", "go.mod", "go.sum"}
	case strings.Contains(name, "react"):
		suffixes = []string{".jsx", ".tsx"}
	default:
		return true
	}
	for _, v := range owned {
		file, _ := v.(string)
		for _, suffix := range suffixes {
			if strings.HasSuffix(file, suffix) {
				return true
			}
		}
	}
	return false
}

// skillPaths validates every configured candidate, even ones stack selection
// omits. It reads filesystem metadata only: skill contents never enter a pack.
func skillPaths(root string, patterns []string, entry ledger.Object) ([]string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, refusal("context.skills: repository cannot be resolved")
	}
	owned, _ := entry.Get("owned_files").([]any)
	selected := map[string]bool{}
	for _, pattern := range patterns {
		if control(pattern) || filepath.IsAbs(pattern) || strings.Contains(pattern, "\\") {
			return nil, refusal("context.skills: " + quote(pattern) + " must be a repository-relative SKILL.md path or glob")
		}
		for _, segment := range strings.Split(pattern, "/") {
			if segment == ".." {
				return nil, refusal("context.skills: " + quote(pattern) + " is outside the repository")
			}
		}
		pattern = path.Clean(pattern)
		if path.Base(pattern) != "SKILL.md" {
			return nil, refusal("context.skills: " + quote(pattern) + " must end in SKILL.md")
		}
		if _, err := path.Match(pattern, ""); err != nil {
			return nil, refusal("context.skills: invalid glob " + quote(pattern))
		}
		isGlob := strings.ContainsAny(pattern, "*?[")
		candidates := []string{pattern}
		if isGlob {
			candidates = nil
			prefix := pattern[:strings.IndexAny(pattern, "*?[")]
			base := path.Dir(prefix)
			if strings.HasSuffix(prefix, "/") {
				base = strings.TrimSuffix(prefix, "/")
			}
			if base == "" {
				base = "."
			}
			walkRoot := filepath.Join(root, filepath.FromSlash(base))
			if !inside(root, walkLinks(walkRoot)) {
				return nil, refusal("context.skills: " + quote(pattern) + " leads outside the repository")
			}
			err := filepath.WalkDir(walkRoot, func(file string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(root, file)
				if err != nil {
					return err
				}
				rel = filepath.ToSlash(rel)
				if !d.IsDir() && skillGlob(pattern, rel) {
					candidates = append(candidates, rel)
				}
				return nil
			})
			if err != nil && !os.IsNotExist(err) {
				return nil, refusal("context.skills: " + quote(pattern) + " cannot be resolved (" + errno(err) + ")")
			}
		}
		if len(candidates) == 0 {
			return nil, refusal("context.skills: " + quote(pattern) + " does not match a SKILL.md file")
		}
		for _, rel := range candidates {
			real := walkLinks(filepath.Join(root, filepath.FromSlash(rel)))
			if !inside(root, real) {
				return nil, refusal("context.skills: " + quote(rel) + " leads outside the repository")
			}
			st, err := os.Stat(real)
			if err != nil || !st.Mode().IsRegular() {
				return nil, refusal("context.skills: " + quote(rel) + " is not an existing file")
			}
			if control(rel) {
				return nil, refusal("context.skills: path contains a control character")
			}
			if !isGlob || stackSkill(rel, owned) {
				selected[rel] = true
			}
		}
	}
	out := make([]string, 0, len(selected))
	for file := range selected {
		out = append(out, file)
	}
	sort.Strings(out)
	return out, nil
}
