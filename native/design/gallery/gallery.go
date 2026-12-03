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
	"strings"

	"github.com/ricardov03/code-forge/native/design"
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

// ResolveDesignPath delegates containment to design.Resolve. The shared-link
// policy is design.SharedLinksAllowed, enforced through design.LinkedFiles.
func ResolveDesignPath(root, name string) (string, error) {
	return design.Resolve(root, name)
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
	project, err := design.Load(root)
	if err != nil {
		return "", err
	}
	d := Data{Screens: map[string]json.RawMessage{}, Directions: map[string]json.RawMessage{}, Reviews: []json.RawMessage{}, Entries: []Entry{}, Outcome: json.RawMessage(`null`)}
	d.Manifest, err = json.Marshal(project.Manifest)
	if err != nil {
		return "", err
	}
	for id, metadata := range project.Screens {
		data, err := json.Marshal(metadata)
		if err != nil {
			return "", err
		}
		d.Screens[id] = data
	}
	for id, metadata := range project.Directions {
		data, err := json.Marshal(metadata)
		if err != nil {
			return "", err
		}
		d.Directions[id] = data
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
	entries := map[string]int{}
	for _, item := range project.Items {
		direction := strings.HasPrefix(item.Ref, "direction:")
		id := strings.TrimPrefix(item.Ref, "direction:")
		kind := "directions"
		if !direction {
			id, _, _ = design.ParseScreenRef(item.Ref)
			kind = "screens"
		}
		key := kind + "/" + id
		at, exists := entries[key]
		if !exists {
			at = len(d.Entries)
			entries[key] = at
			d.Entries = append(d.Entries, Entry{ID: id, Title: item.Title, Group: item.Group, Direction: direction, Versions: []Version{}})
		}
		// Validate the same transitive local links as check before inlining previews.
		if _, err := design.LinkedFiles(root, item.File); err != nil {
			return "", fmt.Errorf("nonportable resource or path leaves design/: %w", err)
		}
		html, err := read(root, item.File)
		if err != nil {
			return "", err
		}
		preview, err := inline(root, item.File, string(html), map[string]bool{})
		if err != nil {
			return "", err
		}
		_, approved := locked[item.File]
		d.Entries[at].Versions = append(d.Entries[at].Versions, Version{item.Ref, item.File, item.Tradeoff, item.Answers, preview, approved && lockStale, approved && !lockStale})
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
	hash, e := design.InputHash(root)
	if e != nil {
		return "", e
	}
	out := bytes.Replace(template, []byte("__DESIGN_DATA__"), b, 1)
	out = append(out, []byte("\n<!-- "+design.BuildHashMarker+hash+" -->\n")...)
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
