package contextpack

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// SpecLines binds the coder's pointers to the exact facts and source bytes.
// Old runs without Specs retain their existing brief-only checks.
func SpecLines(root string, value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	ref, ok := value.(ledger.Object)
	if !ok {
		if m, yes := value.(map[string]any); yes {
			ref = ledger.ObjectFromMap(m)
		} else {
			return nil, refusal("invalid Specs reference")
		}
	}
	read := func(field, hash string) (string, error) {
		path, _ := ref.Get(field).(string)
		want, _ := ref.Get(hash).(string)
		if path == "" || want == "" || filepath.IsAbs(path) {
			return "", refusal("invalid Specs " + field)
		}
		physical, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", err
		}
		file, err := filepath.EvalSymlinks(filepath.Join(physical, path))
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(physical, file)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			return "", refusal("Specs source outside project")
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			return "", refusal("Specs source changed: " + path + "; rebuild facts")
		}
		return path, nil
	}
	facts, err := read("facts_file", "facts_sha256")
	if err != nil {
		return nil, err
	}
	source, err := read("source_file", "source_sha256")
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, v := range asSpecArray(ref.Get("ids")) {
		id, ok := v.(string)
		if !ok || !specIdentifier(id) {
			return nil, refusal("invalid Specs id")
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, refusal("Specs reference has no ids")
	}
	return []string{"## Specs (by reference)", "facts: " + facts + " sha256: " + fmt.Sprint(ref.Get("facts_sha256")), "source: " + source + " sha256: " + fmt.Sprint(ref.Get("source_sha256")), "specs: " + strings.Join(ids, ", ")}, nil
}
func asSpecArray(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}
func specIdentifier(id string) bool {
	if len(id) < 2 || id[0] != 'S' || id[1] < '1' || id[1] > '9' {
		return false
	}
	for _, c := range id[2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
