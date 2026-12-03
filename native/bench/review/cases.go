// Package reviewbench loads and scores frozen, public-safe reviewer fixtures.
package reviewbench

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Finding describes one independent defect. Matching uses its file and line
// range; the description is human ground truth and is never sent to reviewers.
type Finding struct {
	ID          string `json:"id"`
	File        string `json:"file"`
	LineStart   int    `json:"line_start"`
	LineEnd     int    `json:"line_end"`
	Description string `json:"description"`
}
type Case struct {
	ID         string    `json:"id"`
	Difficulty string    `json:"difficulty"`
	Origin     string    `json:"origin"`
	Context    string    `json:"context"`
	File       string    `json:"file"`
	Before     string    `json:"before"`
	After      string    `json:"after"`
	Diff       string    `json:"diff"`
	Expected   []Finding `json:"expected"`
}
type frozenCase struct {
	SHA256 string          `json:"sha256"`
	Case   json.RawMessage `json:"case"`
}
type corpus struct {
	Version int          `json:"version"`
	Cases   []frozenCase `json:"cases"`
}

// Load reads only cases.json. Unlisted files (including drafts/) cannot enter
// the scored corpus. Each compact case JSON is frozen by its SHA-256 digest.
func Load(dir string) ([]Case, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "cases.json"))
	if err != nil {
		return nil, err
	}
	var frozen corpus
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&frozen); err != nil {
		return nil, err
	}
	if frozen.Version != 1 || len(frozen.Cases) == 0 {
		return nil, fmt.Errorf("unsupported or empty reviewer corpus")
	}
	cases := make([]Case, 0, len(frozen.Cases))
	seen := map[string]bool{}
	for _, entry := range frozen.Cases {
		var compact bytes.Buffer
		if err = json.Compact(&compact, entry.Case); err != nil {
			return nil, err
		}
		sum := sha256.Sum256(compact.Bytes())
		if hex.EncodeToString(sum[:]) != entry.SHA256 {
			return nil, fmt.Errorf("reviewer case SHA-256 mismatch")
		}
		var c Case
		d := json.NewDecoder(bytes.NewReader(entry.Case))
		d.DisallowUnknownFields()
		if err = d.Decode(&c); err != nil {
			return nil, err
		}
		if c.ID == "" || seen[c.ID] || c.File == "" || c.Context == "" || c.Diff == "" || c.After == "" || c.Expected == nil {
			return nil, fmt.Errorf("invalid reviewer case %q", c.ID)
		}
		if c.Difficulty != "easy" && c.Difficulty != "medium" && c.Difficulty != "hard" {
			return nil, fmt.Errorf("invalid difficulty for %s", c.ID)
		}
		ids := map[string]bool{}
		lines := strings.Count(c.After, "\n") + 1
		for _, f := range c.Expected {
			if f.ID == "" || ids[f.ID] || f.File != c.File || f.LineStart < 1 || f.LineEnd < f.LineStart || f.LineEnd > lines || f.Description == "" {
				return nil, fmt.Errorf("invalid expected finding in %s", c.ID)
			}
			ids[f.ID] = true
		}
		seen[c.ID] = true
		cases = append(cases, c)
	}
	return cases, nil
}
