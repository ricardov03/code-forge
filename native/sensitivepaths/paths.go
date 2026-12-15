// Package sensitivepaths supplies additive coder read-deny policy.
package sensitivepaths

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Extra returns only project additions; defaults are never configurable.
func Extra(cfg map[string]any) []string {
	coder, _ := cfg["coder"].(map[string]any)
	list, _ := coder["read_deny"].([]any)
	out := []string{}
	for _, v := range list {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ClaudeRules renders gitignore-style Read patterns. The .env complement
// excludes exactly .env.example without an allow rule overriding a deny.
func ClaudeRules(extra []string) []string {
	patterns := []string{"~/.ssh/**", "**/*.pem", "**/*.key", "~/.aws/**", "~/.config/gcloud/**", "~/.docker/config.json", "~/Library/Keychains/**", "//Library/Keychains/**"}
	prefix := ".env"
	patterns = append(patterns, "**/"+prefix)
	for _, c := range ".example" {
		patterns = append(patterns, "**/"+prefix+"[^"+string(c)+"]*")
		prefix += string(c)
		if prefix != ".env.example" {
			patterns = append(patterns, "**/"+prefix)
		}
	}
	patterns = append(patterns, "**/.env.example?*")
	out := []string{}
	// Filesystem-wide variants also cover files outside the project.
	for _, p := range append([]string{}, patterns...) {
		if strings.HasPrefix(p, "**/") {
			patterns = append(patterns, "//"+p)
		}
	}
	for _, p := range extra {
		if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
			p = "/" + p
		}
		patterns = append(patterns, p)
	}
	for _, p := range patterns {
		out = append(out, "Read("+p+")")
	}
	return out
}

// Match checks paths without opening them. It recognizes home spellings and
// nested project paths; .env.example remains readable unless a project denies it.
func Match(file string, extra []string) bool {
	return match(file, extra, true)
}

// MatchCall checks a code selector call against directory and project denies,
// without treating its method name as a sensitive filename extension.
func MatchCall(file string, extra []string) bool {
	return match(file, extra, false)
}

func match(file string, extra []string, filename bool) bool {
	file = filepath.ToSlash(file)
	home := filepath.ToSlash(os.Getenv("HOME"))
	for _, p := range []string{"$HOME/", "${HOME}/"} {
		if strings.HasPrefix(file, p) {
			file = "~/" + strings.TrimPrefix(file, p)
		}
	}
	if home != "" && strings.HasPrefix(file, home+"/") {
		file = "~/" + strings.TrimPrefix(file, home+"/")
	}
	if strings.HasPrefix(file, "~/") {
		file = "~/" + path.Clean(strings.TrimPrefix(file, "~/"))
	} else {
		file = path.Clean(file)
	}
	base := path.Base(file)
	if filename && (strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasPrefix(base, ".env") && base != ".env.example") {
		return true
	}
	for _, dir := range []string{"~/.ssh", "~/.aws", "~/.config/gcloud", "~/Library/Keychains", "/Library/Keychains"} {
		if file == dir || strings.HasPrefix(file, dir+"/") {
			return true
		}
	}
	if file == "~/.docker/config.json" {
		return true
	}
	for _, pattern := range extra {
		if strings.HasPrefix(pattern, "//") {
			pattern = pattern[1:]
		}
		for _, prefix := range []string{"$HOME/", "${HOME}/", home + "/"} {
			if home != "" && strings.HasPrefix(pattern, prefix) {
				pattern = "~/" + strings.TrimPrefix(pattern, prefix)
				break
			}
		}
		if !strings.HasPrefix(pattern, "/") && !strings.HasPrefix(pattern, "~/") {
			pattern = "**/" + strings.TrimPrefix(pattern, "./")
		}
		if glob(pattern, file) {
			return true
		}
	}
	return false
}

func glob(pattern, file string) bool {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	return err == nil && re.MatchString(file)
}
