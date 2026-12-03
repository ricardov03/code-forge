package ledger

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"
)

// CompleteIndex is the worker's strict, complete-line ledger view. Like Index,
// it follows byte offsets and inodes across rotation. Unlike Refresh, it never
// exposes an unterminated value or tolerates malformed complete JSON. Returned
// values are read-only; the result slices belong to the caller.
// Every call requests history, so rotations are loaded on the first call only.
type CompleteIndex struct {
	mu        sync.Mutex
	files     map[string]*completeTail
	bytesRead int64
}

type completeTail struct {
	tail
	rows    []any
	objects []Object
}

// BytesRead reports physical bytes consumed, including incomplete lines.
func (idx *CompleteIndex) BytesRead() int64 {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.bytesRead
}

// Refresh returns the same complete values, in numeric rotation order then
// live-file order, as the worker's full reader. It retains both JSON views so
// repeated ticket reads do no parsing. Non-object values appear only in rows.
func (idx *CompleteIndex) Refresh(dir, slug string) ([]any, []Object, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	names, err := ledgerNames(dir, slug)
	if err != nil {
		return nil, nil, err
	}
	next := make(map[string]*completeTail)
	used := make(map[*completeTail]bool)
	rows, objects := []any{}, []Object{}
	for _, name := range names {
		path := filepath.Join(dir, name)
		// Open even a cached inode: permission and replacement failures must remain
		// observable, as they are in a full read.
		f, err := os.Open(path)
		if os.IsNotExist(err) && name == slug+".jsonl" {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, nil, err
		}
		if !info.Mode().IsRegular() {
			f.Close()
			return nil, nil, fmt.Errorf("ledger is not a regular file")
		}
		var state *completeTail
		for _, old := range idx.files {
			if !used[old] && os.SameFile(old.info, info) {
				state = old
				break
			}
		}
		if state == nil || info.Size() < state.offset || (info.Size() == state.offset && !info.ModTime().Equal(state.info.ModTime())) {
			state = &completeTail{tail: tail{info: info}}
		}
		if info.Size() > state.offset {
			_, err = f.Seek(state.offset, io.SeekStart)
			var data []byte
			if err == nil {
				data, err = io.ReadAll(io.LimitReader(f, info.Size()-state.offset))
			}
			if err != nil {
				f.Close()
				return nil, nil, err
			}
			idx.bytesRead += int64(len(data))
			data = append(bytes.Clone(state.partial), data...)
			end := bytes.LastIndexByte(data, '\n') + 1
			if !utf8.Valid(data[:end]) {
				f.Close()
				return nil, nil, fmt.Errorf("ledger bytes Node would decode with replacements")
			}
			// Stage the update: a bad line must fail again on the next refresh.
			added, ordered := []any{}, []Object{}
			for _, line := range bytes.Split(data[:end], []byte{'\n'}) {
				if len(line) == 0 {
					continue
				}
				value, err := ParseOrdered(line)
				if err != nil {
					f.Close()
					return nil, nil, fmt.Errorf("ledger line JSON.parse throws on: %w", err)
				}
				added = append(added, completePlainValue(value))
				if obj, ok := value.(Object); ok {
					ordered = append(ordered, obj)
				}
			}
			state.rows = append(state.rows, added...)
			state.objects = append(state.objects, ordered...)
			state.offset = info.Size()
			state.partial = bytes.Clone(data[end:])
		}
		f.Close()
		state.info = info
		used[state], next[path] = true, state
		rows = append(rows, state.rows...)
		objects = append(objects, state.objects...)
	}
	idx.files = next
	return rows, objects, nil
}

// The two views share immutable strings and scalar values, rather than holding
// a second copy of every ledger payload. Objects and arrays keep their shapes.
func completePlainValue(value any) any {
	switch v := value.(type) {
	case Object:
		m := make(map[string]any, len(v))
		for _, f := range v {
			m[f.Key] = completePlainValue(f.Value)
		}
		return m
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = completePlainValue(x)
		}
		return out
	default:
		return value
	}
}
