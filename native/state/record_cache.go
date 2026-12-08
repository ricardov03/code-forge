package state

import (
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Keep one record per process. A worker serves one run; switching paths releases
// the previous record rather than retaining every run visited by status.
var recordCache struct {
	sync.Mutex
	path  string
	info  os.FileInfo
	value any
	utf8  bool
	err   error
}
var recordParses atomic.Uint64

// RecordParses counts physical record parses, including diagnostic uncached reads.
func RecordParses() uint64 { return recordParses.Load() }

// ReadRecordValue shares a parse across state and worker readers. SameFile
// compares device and inode; size and nanosecond mtime complete the identity.
// Every caller owns a deep copy, including nested objects and arrays. Strings
// are immutable and shared. An open descriptor binds bytes to the stat used as
// the key; an in-place change during the read is never cached.
func ReadRecordValue(path string) (any, bool, error) {
	recordCache.Lock()
	defer recordCache.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	on := os.Getenv("CODE_FORGE_RECORD_CACHE") != "0"
	if on && recordCache.path == path && sameRecord(info, recordCache.info) {
		return copyRecordValue(recordCache.value), recordCache.utf8, recordCache.err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, false, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, false, err
	}
	recordParses.Add(1)
	value, parseErr := ledger.ParseOrdered(data)
	valid := utf8.Valid(data)
	after, statErr := f.Stat()
	if on && statErr == nil && sameRecord(info, after) {
		recordCache.path, recordCache.info = path, info
		recordCache.value, recordCache.utf8, recordCache.err = value, valid, parseErr
	} else {
		recordCache.path, recordCache.info, recordCache.value = "", nil, nil
	}
	return copyRecordValue(value), valid, parseErr
}

func sameRecord(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func copyRecordValue(v any) any {
	switch x := v.(type) {
	case ledger.Object:
		out := make(ledger.Object, len(x))
		for i, f := range x {
			out[i] = ledger.Field{Key: f.Key, Value: copyRecordValue(f.Value)}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = copyRecordValue(v)
		}
		return out
	default:
		return v
	}
}

// BigRecordWarning is shared by status and the worker's once-per-process log.
func BigRecordWarning(home, run string) string {
	path, err := recordPath(home, run)
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 8*1024*1024 {
		return ""
	}
	return fmt.Sprintf("warning: run %s record is %.1f MB; run end --run %s and start a new run", run, float64(info.Size())/(1024*1024), run)
}
