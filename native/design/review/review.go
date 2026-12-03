// Package review implements the version 1 design-review interchange contract.
package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Comment struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Where string `json:"where,omitempty"`
}
type Item struct {
	Ref      string    `json:"ref"`
	File     string    `json:"file"`
	Verdict  string    `json:"verdict"`
	Reason   string    `json:"reason"`
	Comments []Comment `json:"comments"`
}
type Review struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	Who     string `json:"who"`
	Created string `json:"created"`
	Items   []Item `json:"items"`
}

var reviewRef = regexp.MustCompile(`^(?:[A-Za-z0-9][A-Za-z0-9_-]*@v[1-9][0-9]*|direction:[A-Za-z0-9][A-Za-z0-9_-]*)$`)
var importTime = time.Now

var filenameUnsafe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func invalid(field, message string) error { return fmt.Errorf("%s: %s", field, message) }
func field(parent, key string) string {
	if parent == "$" {
		return key
	}
	return parent + "." + key
}
func object(raw json.RawMessage, p string, required, optional []string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &obj) != nil {
		return nil, invalid(p, "expected object")
	}
	allowed := map[string]bool{}
	for _, k := range append(append([]string{}, required...), optional...) {
		allowed[k] = true
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !allowed[k] {
			return nil, invalid(field(p, k), "unknown field")
		}
	}
	for _, k := range required {
		if _, ok := obj[k]; !ok {
			return nil, invalid(field(p, k), "required field")
		}
	}
	return obj, nil
}
func text(obj map[string]json.RawMessage, key, p string, nonblank bool) (string, error) {
	raw, ok := obj[key]
	if !ok {
		return "", nil
	}
	var value string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		return "", invalid(field(p, key), "expected string")
	}
	if nonblank && strings.TrimSpace(value) == "" {
		return "", invalid(field(p, key), "must not be blank")
	}
	return value, nil
}
func array(raw json.RawMessage, p string) ([]json.RawMessage, error) {
	var values []json.RawMessage
	if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &values) != nil {
		return nil, invalid(p, "expected array")
	}
	return values, nil
}

// duplicateKeys also rejects ambiguous JSON before the schema checks. Each
// nested key keeps its field path so malformed input is actionable at the CLI.
func duplicateKeys(d *json.Decoder, p string) error {
	token, err := d.Token()
	if err != nil {
		return invalid(p, "invalid JSON")
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			token, err = d.Token()
			if err != nil {
				return invalid(p, "invalid JSON")
			}
			key, ok := token.(string)
			if !ok {
				return invalid(p, "invalid object key")
			}
			next := field(p, key)
			if seen[key] {
				return invalid(next, "duplicate field")
			}
			seen[key] = true
			if err = duplicateKeys(d, next); err != nil {
				return err
			}
		}
	case '[':
		for i := 0; d.More(); i++ {
			if err = duplicateKeys(d, fmt.Sprintf("%s[%d]", p, i)); err != nil {
				return err
			}
		}
	default:
		return invalid(p, "invalid JSON")
	}
	if _, err = d.Token(); err != nil {
		return invalid(p, "invalid JSON")
	}
	return nil
}

// Parse enforces schema/design-review.schema.json and the contract's global
// comment-id uniqueness, reject-reason and UTC timestamp rules. It needs no
// runtime schema file, so installed binaries keep the same validation behavior.
func Parse(data []byte) (Review, error) {
	var result Review
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := duplicateKeys(decoder, "$"); err != nil {
		return result, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return result, invalid("$", "expected one JSON object")
	}
	obj, err := object(bytes.TrimSpace(data), "$", []string{"kind", "version", "who", "created", "items"}, nil)
	if err != nil {
		return result, err
	}
	if result.Kind, err = text(obj, "kind", "$", true); err != nil {
		return result, err
	}
	if result.Kind != "code-forge.design-review" {
		return result, invalid("kind", "expected code-forge.design-review")
	}
	var version float64
	if json.Unmarshal(obj["version"], &version) != nil || version != 1 {
		return result, invalid("version", "expected integer 1")
	}
	result.Version = 1
	if result.Who, err = text(obj, "who", "$", true); err != nil {
		return result, err
	}
	if result.Created, err = text(obj, "created", "$", true); err != nil {
		return result, err
	}
	created, err := time.Parse(time.RFC3339Nano, result.Created)
	if err != nil || !strings.HasSuffix(result.Created, "Z") || created.Location() != time.UTC {
		return result, invalid("created", "expected RFC3339 UTC timestamp ending in Z")
	}
	values, err := array(obj["items"], "items")
	if err != nil {
		return result, err
	}
	result.Items = []Item{}
	ids := map[string]bool{}
	for n, raw := range values {
		p := fmt.Sprintf("items[%d]", n)
		obj, err := object(bytes.TrimSpace(raw), p, []string{"ref", "file", "verdict", "comments"}, []string{"reason"})
		if err != nil {
			return result, err
		}
		var item Item
		if item.Ref, err = text(obj, "ref", p, true); err != nil {
			return result, err
		}
		if !reviewRef.MatchString(item.Ref) {
			return result, invalid(p+".ref", "expected <screen>@v<n> or direction:<id>")
		}
		if item.File, err = text(obj, "file", p, true); err != nil {
			return result, err
		}
		if path.IsAbs(item.File) || strings.ContainsAny(item.File, "\\:\x00") || strings.Contains(item.File, "//") || path.Clean(item.File) != item.File || item.File == ".." || strings.HasPrefix(item.File, "../") || item.File == "." {
			return result, invalid(p+".file", "expected clean relative path inside design/")
		}
		if item.Verdict, err = text(obj, "verdict", p, true); err != nil {
			return result, err
		}
		if item.Verdict != "approve" && item.Verdict != "reject" && item.Verdict != "none" {
			return result, invalid(p+".verdict", "expected approve, reject or none")
		}
		if item.Reason, err = text(obj, "reason", p, false); err != nil {
			return result, err
		}
		if item.Verdict == "reject" && strings.TrimSpace(item.Reason) == "" {
			return result, invalid(p+".reason", "required when verdict is reject")
		}
		comments, err := array(obj["comments"], p+".comments")
		if err != nil {
			return result, err
		}
		item.Comments = []Comment{}
		for n, raw := range comments {
			p := fmt.Sprintf("%s.comments[%d]", p, n)
			obj, err := object(bytes.TrimSpace(raw), p, []string{"id", "text"}, []string{"where"})
			if err != nil {
				return result, err
			}
			var c Comment
			if c.ID, err = text(obj, "id", p, true); err != nil {
				return result, err
			}
			if ids[c.ID] {
				return result, invalid(p+".id", "must be unique in the review file")
			}
			ids[c.ID] = true
			if c.Text, err = text(obj, "text", p, true); err != nil {
				return result, err
			}
			if c.Where, err = text(obj, "where", p, false); err != nil {
				return result, err
			}
			item.Comments = append(item.Comments, c)
		}
		result.Items = append(result.Items, item)
	}
	return result, nil
}

// Load is the common contract loader for CLI consumers, including status and
// owner-only approval at combine. Loading never signs an approval.
func Load(file string) (Review, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return Review{}, err
	}
	return Parse(b)
}

// Import validates before writing and uses exclusive creation to append a fresh
// review for every session, including repeated imports of identical JSON.
func Import(root string, input io.Reader) (string, Review, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return "", Review{}, err
	}
	doc, err := Parse(data)
	if err != nil {
		return "", doc, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", doc, err
	}
	if !info.IsDir() {
		return "", doc, fmt.Errorf("design root is not a directory")
	}
	dir := filepath.Join(root, "reviews")
	if err = os.Mkdir(dir, 0755); err != nil && !os.IsExist(err) {
		return "", doc, err
	}
	info, err = os.Lstat(dir)
	if err != nil {
		return "", doc, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", doc, fmt.Errorf("reviews: expected a directory, never a symlink")
	}
	who := strings.Trim(filenameUnsafe.ReplaceAllString(doc.Who, "-"), "-")
	if who == "" {
		who = "reviewer"
	}
	if len(who) > 64 {
		who = who[:64]
	}
	stem := importTime().UTC().Format("20060102T150405.000000000Z") + "-" + who
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", doc, err
	}
	encoded = append(encoded, '\n')
	for n := 0; ; n++ {
		name := stem
		if n > 0 {
			name += fmt.Sprintf("-%d", n)
		}
		file := filepath.Join(dir, name+".json")
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", doc, err
		}
		_, err = f.Write(encoded)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(file)
			return "", doc, err
		}
		return file, doc, nil
	}
}
