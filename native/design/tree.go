// Package design defines the portable design/ tree shared by the CLI and gallery.
package design

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Manifest struct {
	Name   string   `json:"name"`
	Scope  []string `json:"scope"`
	Groups []string `json:"groups,omitempty"`
	Widths []int    `json:"widths,omitempty"`
}
type Version struct {
	File     string   `json:"file"`
	Tradeoff string   `json:"tradeoff"`
	Answers  []string `json:"answers,omitempty"`
}
type Screen struct {
	Title    string    `json:"title"`
	Group    string    `json:"group,omitempty"`
	Widths   []int     `json:"widths,omitempty"`
	Versions []Version `json:"versions"`
}
type Direction struct {
	Title    string `json:"title"`
	Tradeoff string `json:"tradeoff"`
	Model    string `json:"model,omitempty"`
	Brief    string `json:"brief,omitempty"`
}
type Item struct {
	Ref      string   `json:"ref"`
	File     string   `json:"file"` // relative to design/, always slash-separated
	Title    string   `json:"title"`
	Tradeoff string   `json:"tradeoff"`
	Group    string   `json:"group,omitempty"`
	Widths   []int    `json:"widths,omitempty"`
	Answers  []string `json:"answers,omitempty"`
}
type Project struct {
	Root       string               `json:"-"` // design/ directory
	Manifest   Manifest             `json:"manifest"`
	Screens    map[string]Screen    `json:"screens"`
	Directions map[string]Direction `json:"directions"`
	Items      []Item               `json:"items"`
}

var IDPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var VersionPattern = regexp.MustCompile(`^v([1-9][0-9]*)\.html$`)

// ReadJSON refuses unknown keys, trailing JSON and null contracts.
func ReadJSON(root, file string, dst any) error {
	path, err := Resolve(root, file)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("%s: must be an object", file)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("%s: trailing JSON", file)
	}
	return nil
}

// Resolve confines a tree path both lexically and after resolving symlinks.
// Paths supplied here are tree-relative; URL paths are handled by LinkedFiles.
func Resolve(root, file string) (string, error) {
	if file == "" || strings.Contains(file, `\`) || strings.HasPrefix(file, "/") || strings.Contains(file, ":") {
		return "", fmt.Errorf("%s: path must be relative inside design/", file)
	}
	clean := filepath.Clean(filepath.FromSlash(file))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s: path escapes design/", file)
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(root, clean)
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}
	rel, err := filepath.Rel(base, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s: symlink escapes design/", file)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s: not a regular file", file)
	}
	return target, nil
}

func validWidths(widths []int) bool {
	for _, w := range widths {
		if w <= 0 {
			return false
		}
	}
	return true
}

// Load reads metadata and discovers directions/*/index.html and screens/*/vN.html.
// Sync between discovered files and declared versions is checked by Check.
func Load(root string) (*Project, error) {
	p := &Project{Root: root, Screens: map[string]Screen{}, Directions: map[string]Direction{}, Items: []Item{}}
	if err := ReadJSON(root, "design.json", &p.Manifest); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Manifest.Name) == "" || p.Manifest.Scope == nil || !validWidths(p.Manifest.Widths) {
		return nil, fmt.Errorf("design.json: name, scope array and positive widths required")
	}
	seen := map[string]bool{}
	for _, id := range p.Manifest.Scope {
		if !IDPattern.MatchString(id) || seen[id] {
			return nil, fmt.Errorf("design.json.scope: invalid or duplicate screen %q", id)
		}
		seen[id] = true
	}
	for _, kind := range []string{"directions", "screens"} {
		entries, err := os.ReadDir(filepath.Join(root, kind))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			id := entry.Name()
			if !IDPattern.MatchString(id) {
				return nil, fmt.Errorf("%s/%s: invalid id", kind, id)
			}
			prefix := kind + "/" + id + "/"
			if kind == "directions" {
				var d Direction
				if err := ReadJSON(root, prefix+"direction.json", &d); err != nil {
					return nil, err
				}
				if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Tradeoff) == "" {
					return nil, fmt.Errorf("%sdirection.json: title and tradeoff required", prefix)
				}
				if _, err := Resolve(root, prefix+"index.html"); err != nil {
					return nil, err
				}
				p.Directions[id] = d
				p.Items = append(p.Items, Item{Ref: "direction:" + id, File: prefix + "index.html", Title: d.Title, Tradeoff: d.Tradeoff, Widths: p.Manifest.Widths})
				continue
			}
			var s Screen
			if err := ReadJSON(root, prefix+"screen.json", &s); err != nil {
				return nil, err
			}
			if strings.TrimSpace(s.Title) == "" || s.Versions == nil || !validWidths(s.Widths) {
				return nil, fmt.Errorf("%sscreen.json: title, versions array and positive widths required", prefix)
			}
			declared := map[string]Version{}
			for _, v := range s.Versions {
				if !VersionPattern.MatchString(v.File) || strings.TrimSpace(v.Tradeoff) == "" {
					return nil, fmt.Errorf("%sscreen.json: invalid version file or tradeoff", prefix)
				}
				if _, ok := declared[v.File]; ok {
					return nil, fmt.Errorf("%sscreen.json: duplicate version %s", prefix, v.File)
				}
				declared[v.File] = v
			}
			p.Screens[id] = s
			files, err := os.ReadDir(filepath.Join(root, kind, id))
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				match := VersionPattern.FindStringSubmatch(f.Name())
				if match == nil {
					continue
				}
				if _, err := Resolve(root, prefix+f.Name()); err != nil {
					return nil, err
				}
				v := declared[f.Name()]
				widths := s.Widths
				if len(widths) == 0 {
					widths = p.Manifest.Widths
				}
				p.Items = append(p.Items, Item{Ref: id + "@v" + match[1], File: prefix + f.Name(), Title: s.Title, Tradeoff: v.Tradeoff, Group: s.Group, Widths: widths, Answers: v.Answers})
			}
		}
	}
	sort.Slice(p.Items, func(i, j int) bool {
		a, b := p.Items[i], p.Items[j]
		as, av, ae := ParseScreenRef(a.Ref)
		bs, bv, be := ParseScreenRef(b.Ref)
		if ae == nil && be == nil && as == bs {
			return av < bv
		}
		return a.Ref < b.Ref
	})
	return p, nil
}

func ParseScreenRef(ref string) (string, int, error) {
	parts := strings.Split(ref, "@v")
	if len(parts) != 2 || !IDPattern.MatchString(parts[0]) {
		return "", 0, fmt.Errorf("invalid screen reference %q", ref)
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n < 1 || strconv.Itoa(n) != parts[1] {
		return "", 0, fmt.Errorf("invalid screen reference %q", ref)
	}
	return parts[0], n, nil
}
