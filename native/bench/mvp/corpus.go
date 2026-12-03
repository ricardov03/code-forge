// Package mvp runs frozen MVP briefs with acceptance hidden from the coding driver.
package mvp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var caseID = regexp.MustCompile(`^[a-z][a-z0-9-]*-[a-f0-9]{12}$`)
var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[a-zA-Z0-9.-]+)?$`)

// Manifest pins both inputs. IDs contain the first twelve brief digest characters.
type Manifest struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	BriefSHA256   string `json:"brief_sha256"`
	SuiteSHA256   string `json:"suite_sha256"`
}

type frozenCase struct {
	manifest                    Manifest
	brief, suite, manifestBytes []byte
	root                        string
}

func digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one JSON object")
	}
	return nil
}

// regular reads a bounded regular file and rejects symlinks, including parent symlinks.
func regular(root, name string) ([]byte, error) {
	p := filepath.Join(root, name)
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil, err
	}
	if real != p {
		return nil, fmt.Errorf("frozen input must not be a symlink: %s", name)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, fmt.Errorf("invalid frozen input: %s", name)
	}
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if len(b) > 1<<20 {
		return nil, fmt.Errorf("frozen input too large")
	}
	return b, err
}

func load(corpus, id string) (f frozenCase, err error) {
	if !caseID.MatchString(id) {
		return f, fmt.Errorf("invalid benchmark id %q", id)
	}
	root, err := filepath.Abs(corpus)
	if err != nil {
		return f, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return f, err
	}
	f.root = root
	f.manifestBytes, err = regular(root, filepath.Join(id, "manifest.json"))
	if err != nil {
		return f, err
	}
	if err = strictJSON(f.manifestBytes, &f.manifest); err != nil {
		return f, err
	}
	m := f.manifest
	if m.SchemaVersion != 1 || m.ID != id || len(m.BriefSHA256) != 64 || len(m.SuiteSHA256) != 64 || !strings.HasSuffix(id, "-"+m.BriefSHA256[:12]) {
		return f, fmt.Errorf("invalid frozen manifest for %s", id)
	}
	f.brief, err = regular(root, filepath.Join(id, "brief.md"))
	if err != nil {
		return f, err
	}
	f.suite, err = regular(root, filepath.Join(id, "hidden", "accept.go"))
	if err != nil {
		return f, err
	}
	if digest(f.brief) != m.BriefSHA256 || digest(f.suite) != m.SuiteSHA256 {
		return f, fmt.Errorf("frozen SHA mismatch for %s; a changed brief needs a new id", id)
	}
	return f, nil
}

// IDs lists validated cases in stable directory order, never silently skipping a bad case.
func IDs(corpus string) ([]string, error) {
	entries, err := os.ReadDir(corpus)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			if _, err := load(corpus, e.Name()); err != nil {
				return nil, err
			}
			ids = append(ids, e.Name())
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("benchmark corpus has no cases")
	}
	return ids, nil
}
