package design

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// SharedLinksAllowed is the single policy switch for shared tokens/assets.
// False requires a screen to have no file dependencies.
const SharedLinksAllowed = true

var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
var cssURL = regexp.MustCompile(`(?is)url\s*\(\s*(?:"([^"]*)"|'([^']*)'|([^)]*))\s*\)`)
var cssImport = regexp.MustCompile(`(?is)@import\s+(?:"([^"]*)"|'([^']*)')`)

func htmlSpace(c byte) bool { return strings.IndexByte(" \t\r\n\f", c) >= 0 }

func cssUnescape(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			out.WriteByte(s[i])
			i++
			continue
		}
		i++
		if i == len(s) {
			break
		}
		if s[i] == '\n' || s[i] == '\r' || s[i] == '\f' {
			i++
			continue
		}
		start := i
		for i < len(s) && i-start < 6 && strings.ContainsRune("0123456789abcdefABCDEF", rune(s[i])) {
			i++
		}
		if i > start {
			n, _ := strconv.ParseInt(s[start:i], 16, 32)
			if n == 0 || n > 0x10ffff {
				n = 0xfffd
			}
			out.WriteRune(rune(n))
			if i < len(s) && strings.ContainsRune(" \t\r\n\f", rune(s[i])) {
				i++
			}
		} else {
			out.WriteByte(s[i])
			i++
		}
	}
	return out.String()
}
func cssLinks(s string) []string {
	s = cssUnescape(cssComment.ReplaceAllString(s, ""))
	out := []string{}
	for _, re := range []*regexp.Regexp{cssURL, cssImport} {
		for _, match := range re.FindAllStringSubmatch(s, -1) {
			for _, part := range match[1:] {
				if part != "" {
					out = append(out, strings.TrimSpace(part))
					break
				}
			}
		}
	}
	return out
}

func srcsetLinks(s string) []string {
	out := []string{}
	for len(strings.Trim(s, " \t\r\n\f,")) > 0 {
		s = strings.TrimLeft(s, " \t\r\n\f,")
		end := 0
		// Data URLs contain commas. A descriptor (or whitespace) ends that URL.
		data := strings.HasPrefix(strings.ToLower(s), "data:")
		for end < len(s) && !htmlSpace(s[end]) && (data || s[end] != ',') {
			end++
		}
		out = append(out, strings.TrimRight(s[:end], ","))
		s = s[end:]
		if len(s) > 0 && s[0] == ',' {
			s = s[1:]
			continue
		}
		if comma := strings.IndexByte(s, ','); comma >= 0 {
			s = s[comma+1:]
		} else {
			break
		}
	}
	return out
}

// htmlLinks scans start-tag attributes (including unquoted attributes) rather
// than matching source lines. Character references are decoded before URL checks.
func htmlLinks(s string) ([]string, error) {
	out := []string{}
	for i := 0; i < len(s); {
		if s[i] != '<' {
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "<!--") {
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				break
			}
			i += end + 7
			continue
		}
		i++
		start := i
		for i < len(s) && (s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9' || s[i] == '-') {
			i++
		}
		if start == i {
			continue
		}
		tag := strings.ToLower(s[start:i])
		if tag == "base" {
			return nil, fmt.Errorf("base elements are not portable; use direct relative links")
		}
		for i < len(s) && s[i] != '>' {
			for i < len(s) && (htmlSpace(s[i]) || s[i] == '/') {
				i++
			}
			start = i
			for i < len(s) && !strings.ContainsRune(" \t\r\n\f=>/", rune(s[i])) {
				i++
			}
			if start == i {
				if i < len(s) && s[i] == '>' {
					break
				}
				i++
				continue
			}
			key := strings.ToLower(s[start:i])
			for i < len(s) && htmlSpace(s[i]) {
				i++
			}
			if i == len(s) || s[i] != '=' {
				continue
			}
			i++
			for i < len(s) && htmlSpace(s[i]) {
				i++
			}
			if i == len(s) {
				break
			}
			quote := byte(0)
			if s[i] == '\'' || s[i] == '"' {
				quote = s[i]
				i++
			}
			start = i
			for i < len(s) && ((quote != 0 && s[i] != quote) || (quote == 0 && !htmlSpace(s[i]) && s[i] != '>')) {
				i++
			}
			value := html.UnescapeString(s[start:i])
			if quote != 0 && i < len(s) {
				i++
			}
			switch key {
			case "src", "href", "xlink:href", "poster", "background":
				out = append(out, value)
			case "srcset", "imagesrcset":
				out = append(out, srcsetLinks(value)...)
			case "style", "fill", "stroke", "filter", "mask", "clip-path", "cursor", "marker", "marker-start", "marker-mid", "marker-end":
				out = append(out, cssLinks(value)...)
			case "srcdoc":
				nested, err := htmlLinks(value)
				if err != nil {
					return nil, err
				}
				out = append(out, nested...)
			case "http-equiv":
				if tag == "meta" && strings.EqualFold(strings.TrimSpace(value), "refresh") {
					return nil, fmt.Errorf("meta refresh is not portable; use direct relative links")
				}
			case "data":
				if tag == "object" {
					out = append(out, value)
				}
			}
		}
		if i < len(s) {
			i++
		}
		if tag == "style" || tag == "script" {
			end := strings.Index(strings.ToLower(s[i:]), "</"+tag)
			if end < 0 {
				end = len(s) - i
			}
			if tag == "style" {
				out = append(out, cssLinks(s[i:i+end])...)
			}
			i += end
		}
	}
	return out, nil
}

func localLink(from, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return "", nil
	}
	if strings.ContainsAny(raw, "\\\x00\r\n\t") {
		return "", fmt.Errorf("%s: invalid or absolute URL %q", from, raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%s: invalid URL %q", from, raw)
	}
	if strings.EqualFold(u.Scheme, "data") {
		return "", nil
	}
	if u.Scheme != "" || u.Host != "" || strings.HasPrefix(raw, "//") {
		return "", fmt.Errorf("%s: remote or nonportable URL %q", from, raw)
	}
	decoded := u.Path // net/url decodes percent escapes before containment checks
	if strings.HasPrefix(decoded, "/") || strings.ContainsAny(decoded, "\\\x00") || strings.Contains(decoded, ":") {
		return "", fmt.Errorf("%s: absolute path %q", from, raw)
	}
	if decoded == "" {
		return "", nil
	}
	joined := path.Clean(path.Join(path.Dir(from), decoded))
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return "", fmt.Errorf("%s: link escapes design/: %q", from, raw)
	}
	return joined, nil
}

// LinkedFiles returns the screen and its complete local dependency closure.
// Every dependency is confined to design/; cycles are visited only once.
func LinkedFiles(root, file string) ([]string, error) {
	seen := map[string]bool{}
	var visit func(string) error
	visit = func(file string) error {
		if seen[file] {
			return nil
		}
		target, err := Resolve(root, file)
		if err != nil {
			return err
		}
		if err := exactLinkCase(root, file); err != nil {
			return err
		}
		seen[file] = true
		data, err := os.ReadFile(target)
		if err != nil {
			return err
		}
		var links []string
		switch strings.ToLower(path.Ext(file)) {
		case ".html", ".htm", ".svg":
			links, err = htmlLinks(string(data))
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
		case ".css":
			links = cssLinks(string(data))
		}
		for _, raw := range links {
			next, err := localLink(file, raw)
			if err != nil {
				return err
			}
			if next == "" {
				continue
			}
			if !SharedLinksAllowed {
				return fmt.Errorf("%s: shared links are disabled", file)
			}
			if err := visit(next); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(path.Clean(file)); err != nil {
		return nil, err
	}
	files := make([]string, 0, len(seen))
	for file := range seen {
		files = append(files, file)
	}
	sort.Strings(files)
	return files, nil
}

func exactLinkCase(root, file string) error {
	parent := root
	for _, component := range strings.Split(file, "/") {
		entries, err := os.ReadDir(parent)
		if err != nil {
			return err
		}
		found := false
		for _, entry := range entries {
			if entry.Name() == component {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: path case does not match directory entry %q", file, component)
		}
		parent = filepath.Join(parent, component)
	}
	return nil
}
