package state

import (
	"encoding/json"
	"io"
	"os"
	"strings"
)

// recordHeadLimit is how much of a record ReadRecordHead reads at most.
const recordHeadLimit = 64 * 1024

// RecordHead is the status and workspace found in the first part of a record.
type RecordHead struct {
	Status, Workspace       string
	HasStatus, HasWorkspace bool
}

// ReadRecordHead reads the top-level status and workspace from the first 64 KB
// of a run record, so a listing can pass over a record without decoding it
// (B1398). A value it cannot give for sure is "not found", never an error: the
// caller then reads the whole record. It is not a record parse, leaves the
// record cache alone and writes nothing. It stops at status "ended".
func ReadRecordHead(home, runID string) (head RecordHead) {
	path, err := recordPath(home, runID)
	if err != nil {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, recordHeadLimit))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return
		}
		// A value is taken whole, so a nested key is never read as the run's.
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return
		}
		switch key {
		case "status":
			head.Status, head.HasStatus = headString(value)
		case "workspace":
			head.Workspace, head.HasWorkspace = headString(value)
		}
		if head.HasStatus && (head.Status == "ended" || head.HasWorkspace) {
			return
		}
	}
	return
}

// headString is value as a string. U+FFFD may stand for a lone surrogate the
// decoder replaced, which only the full parse keeps.
func headString(value json.RawMessage) (string, bool) {
	var text any
	if json.Unmarshal(value, &text) != nil {
		return "", false
	}
	s, ok := text.(string)
	if !ok || strings.ContainsRune(s, '\uFFFD') {
		return "", false
	}
	return s, true
}
