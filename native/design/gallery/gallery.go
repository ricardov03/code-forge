// Package gallery builds the portable, offline design review surface.
package gallery

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

//go:embed gallery.html
var template []byte

type Version struct {
	Ref      string   `json:"ref"`
	File     string   `json:"file"`
	Tradeoff string   `json:"tradeoff"`
	Answers  []string `json:"answers"`
	HTML     string   `json:"html"`
	Stale    bool     `json:"stale"`
	Approved bool     `json:"approved"`
}
type Entry struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Group     string    `json:"group"`
	Direction bool      `json:"direction"`
	Versions  []Version `json:"versions"`
}
type Data struct {
	Manifest   json.RawMessage            `json:"manifest"`
	Screens    map[string]json.RawMessage `json:"screens"`
	Directions map[string]json.RawMessage `json:"directions"`
	Reviews    []json.RawMessage          `json:"reviews"`
	Outcome    json.RawMessage            `json:"outcome"`
	Entries    []Entry                    `json:"entries"`
}

// ResolveDesignPath is the single gallery rule permitting shared local links:
// relative files may be shared anywhere inside design/, never outside it.
func ResolveDesignPath(root, name string) (string, error) {
	if filepath.IsAbs(name) {
		return "", fmt.Errorf("absolute design path: %s", name)
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path leaves design/: %s", name)
	}
	return target, nil
}
func read(root, name string) ([]byte, error) {
	p, e := ResolveDesignPath(root, name)
	if e != nil {
		return nil, e
	}
	return os.ReadFile(p)
}
func raw(root, name string) (json.RawMessage, error) {
	b, e := read(root, name)
	if e != nil {
		return nil, e
	}
	if !json.Valid(b) {
		return nil, fmt.Errorf("%s: invalid JSON", name)
	}
	return json.RawMessage(b), nil
}

// Build returns the generated path. Repeated builds with identical input bytes
// produce identical output, without a timestamp or environment-dependent paths.
func Build(root string) (string, error) {
	d := Data{Screens: map[string]json.RawMessage{}, Directions: map[string]json.RawMessage{}, Reviews: []json.RawMessage{}, Entries: []Entry{}, Outcome: json.RawMessage(`null`)}
	var err error
	d.Manifest, err = raw(root, "design.json")
	if err != nil {
		return "", err
	}
	locked := map[string]string{}
	if _, e := os.Lstat(filepath.Join(root, "outcome.json")); e == nil {
		d.Outcome, err = raw(root, "outcome.json")
		if err != nil {
			return "", err
		}
		var o struct {
			Status string `json:"status"`
			Files  []struct {
				Path string `json:"path"`
				SHA  string `json:"sha256"`
			} `json:"files"`
		}
		if err = json.Unmarshal(d.Outcome, &o); err != nil {
			return "", err
		}
		if o.Status == "approved" {
			for _, f := range o.Files {
				locked[strings.TrimPrefix(f.Path, "design/")] = f.SHA
			}
		}
	} else if !os.IsNotExist(e) {
		return "", e
	}
	lockStale := false
	for f, h := range locked {
		b, e := read(root, f)
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != h {
			lockStale = true
		}
	}
	for _, kind := range []string{"screens", "directions"} {
		dirs, e := os.ReadDir(filepath.Join(root, kind))
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			id := dir.Name()
			meta := kind + "/" + id + "/" + map[string]string{"screens": "screen.json", "directions": "direction.json"}[kind]
			b, e := raw(root, meta)
			if e != nil {
				return "", e
			}
			var m struct {
				Title    string `json:"title"`
				Group    string `json:"group"`
				Tradeoff string `json:"tradeoff"`
				Versions []struct {
					File     string   `json:"file"`
					Tradeoff string   `json:"tradeoff"`
					Answers  []string `json:"answers"`
				} `json:"versions"`
			}
			if e = json.Unmarshal(b, &m); e != nil {
				return "", fmt.Errorf("%s: %w", meta, e)
			}
			entry := Entry{ID: id, Title: m.Title, Group: m.Group, Direction: kind == "directions", Versions: []Version{}}
			if entry.Title == "" {
				entry.Title = id
			}
			if entry.Direction {
				d.Directions[id] = b
				m.Versions = append(m.Versions, struct {
					File     string   `json:"file"`
					Tradeoff string   `json:"tradeoff"`
					Answers  []string `json:"answers"`
				}{File: "index.html", Tradeoff: m.Tradeoff})
			} else {
				d.Screens[id] = b
			}
			for _, v := range m.Versions {
				f := kind + "/" + id + "/" + v.File
				html, e := read(root, f)
				if e != nil {
					return "", e
				}
				preview, e := inline(root, f, string(html), map[string]bool{})
				if e != nil {
					return "", e
				}
				ref := id + "@" + strings.TrimSuffix(filepath.Base(v.File), ".html")
				if entry.Direction {
					ref = "direction:" + id
				}
				_, approved := locked[f]
				entry.Versions = append(entry.Versions, Version{ref, f, v.Tradeoff, v.Answers, preview, approved && lockStale, approved && !lockStale})
			}
			sort.SliceStable(entry.Versions, func(i, j int) bool {
				var a, b int
				fmt.Sscanf(filepath.Base(entry.Versions[i].File), "v%d.html", &a)
				fmt.Sscanf(filepath.Base(entry.Versions[j].File), "v%d.html", &b)
				return a < b
			})
			d.Entries = append(d.Entries, entry)
		}
	}
	reviews, e := filepath.Glob(filepath.Join(root, "reviews", "*.json"))
	if e != nil {
		return "", e
	}
	for _, f := range reviews {
		b, e := raw(root, "reviews/"+filepath.Base(f))
		if e != nil {
			return "", e
		}
		d.Reviews = append(d.Reviews, b)
	}
	b, e := json.Marshal(d)
	if e != nil {
		return "", e
	}
	out := bytes.Replace(template, []byte("__DESIGN_DATA__"), b, 1)
	dest := filepath.Join(root, "index.html")
	old, _ := os.ReadFile(dest)
	if !bytes.Equal(old, out) {
		if e = os.WriteFile(dest, out, 0644); e != nil {
			return "", e
		}
	}
	return dest, nil
}

var cssImportRE = regexp.MustCompile(`(?i)@import\s+["']([^"']+)["']`)

var resourceRE = regexp.MustCompile(`(?i)(\b(?:src|href)\s*=\s*["'])([^"']+)(["'])|(?:url\(\s*["']?)([^)'"\s]+)(?:["']?\s*\))`)

func inline(root, file, html string, seen map[string]bool) (string, error) {
	var problem error
	html = cssImportRE.ReplaceAllString(html, `@import url("$1")`)
	out := resourceRE.ReplaceAllStringFunc(html, func(match string) string {
		m := resourceRE.FindStringSubmatch(match)
		link := m[2]
		css := false
		if link == "" {
			link = m[4]
			css = true
		}
		u, e := url.Parse(link)
		if e != nil {
			problem = e
			return match
		}
		if u.Scheme == "data" || strings.HasPrefix(link, "#") {
			return match
		}
		if u.IsAbs() || u.Host != "" {
			problem = fmt.Errorf("%s: remote or absolute resource %s", file, link)
			return match
		}
		name := filepath.ToSlash(filepath.Join(filepath.Dir(file), u.Path))
		if seen[name] {
			problem = fmt.Errorf("cyclic resource %s", name)
			return match
		}
		b, e := read(root, name)
		if e != nil {
			problem = e
			return match
		}
		typ := map[string]string{".css": "text/css", ".js": "text/javascript", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".svg": "image/svg+xml", ".webp": "image/webp", ".gif": "image/gif", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf"}[strings.ToLower(filepath.Ext(name))]
		if typ == "" {
			typ = "application/octet-stream"
		}
		if strings.HasPrefix(typ, "text/css") {
			next := map[string]bool{}
			for k, v := range seen {
				next[k] = v
			}
			next[name] = true
			s, e := inline(root, name, string(b), next)
			if e != nil {
				problem = e
				return match
			}
			b = []byte(s)
		}
		uri := "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b)
		if css {
			return "url(\"" + uri + "\")"
		}
		return m[1] + uri + m[3]
	})
	return out, problem
}

type Opener func(string) error

func SystemOpen(target string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	return exec.Command(command, target).Run()
}

// Open builds before opening; byte comparison preserves a fresh gallery's mtime.
func Open(root, screen string, opener Opener) error {
	p, e := Build(root)
	if e != nil {
		return e
	}
	abs, e := filepath.Abs(p)
	if e != nil {
		return e
	}
	u := url.URL{Scheme: "file", Path: abs}
	if screen != "" {
		u.Fragment = "screen=" + screen
	}
	if opener == nil {
		opener = SystemOpen
	}
	return opener(u.String())
}
