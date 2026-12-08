package mvp

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

// Index preserves ReadAllRows semantics, including a valid unterminated value
// and a tolerated malformed last line. Completed row identities survive appends;
// unchanged file stats also preserve a partial last row without reparsing it.
var signedRowsCache struct {
	sync.Mutex
	home, project, run, key string
	index                   ledger.Index
	verified                map[reflect.Value]bool
	files                   map[string]os.FileInfo
	rows                    []map[string]any
}
var signedRowVerifications atomic.Uint64

// SignedRowVerifications counts HMAC checks made by the incremental MVP reader.
func SignedRowVerifications() uint64 { return signedRowVerifications.Load() }

func indexedSignedRows(home, project, run string, key []byte) ([]map[string]any, error) {
	c := &signedRowsCache
	c.Lock()
	defer c.Unlock()
	if c.home != home || c.project != project || c.run != run || c.key != string(key) {
		c.index = ledger.Index{}
		c.files, c.rows = nil, nil
		c.verified = nil
		c.home, c.project, c.run, c.key = home, project, run, string(key)
	}
	dir := filepath.Join(home, ".code-forge", "ledger")
	files, err := signedLedgerFiles(dir, project)
	if err != nil {
		return nil, err
	}
	if sameSignedLedgerFiles(files, c.files) {
		return copySignedRows(c.rows), nil
	}
	rows, err := c.index.Refresh(dir, project)
	if err != nil {
		return nil, err
	}
	next := make(map[reflect.Value]bool, len(rows))
	out := []map[string]any{}
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok || row["run"] != run {
			continue
		}
		identity := reflect.ValueOf(row)
		valid, seen := c.verified[identity]
		if !seen {
			signedRowVerifications.Add(1)
			v, e := sign.VerifyRow(row, key)
			valid = e == nil && v.OK
		}
		next[identity] = valid
		if valid {
			out = append(out, row)
		}
	}
	c.verified, c.files, c.rows = next, files, out
	return copySignedRows(out), nil
}

func copySignedRow(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = copySignedRow(v)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = copySignedRow(v)
		}
		return out
	default:
		return v
	}
}

func copySignedRows(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, copySignedRow(row).(map[string]any))
	}
	return out
}

func signedLedgerFiles(dir, project string) (map[string]os.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	files := map[string]os.FileInfo{}
	for _, entry := range entries {
		name := entry.Name()
		if name != project+".jsonl" && !(strings.HasPrefix(name, project+".") && strings.HasSuffix(name, ".jsonl")) {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		files[name] = info
	}
	return files, nil
}

func sameSignedLedgerFiles(a, b map[string]os.FileInfo) bool {
	if b == nil || len(a) != len(b) {
		return false
	}
	for name, info := range a {
		old := b[name]
		if old == nil || !os.SameFile(info, old) || info.Size() != old.Size() || !info.ModTime().Equal(old.ModTime()) || info.Mode() != old.Mode() {
			return false
		}
	}
	return true
}
