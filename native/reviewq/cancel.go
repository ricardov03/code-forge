package reviewq

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/queue"
)

var cancelTicketName = regexp.MustCompile(`^[0-9a-f]{24}\.json$`)

// CancelExcluded removes queued tickets of run that the new config excludes.
// It shares the worker's ticket claim: a running review is never interrupted.
// Returned ids include successful cancellations before an I/O failure.
func CancelExcluded(root, run string, cfg map[string]any) ([]string, error) {
	dropped := []string{}
	if root == "" {
		return dropped, nil
	}
	dir := filepath.Join(root, ".code-forge", "queue")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return dropped, nil
	}
	if err != nil {
		return dropped, err
	}
	for _, entry := range entries {
		if !cancelTicketName.MatchString(entry.Name()) {
			continue
		}
		id := entry.Name()[:24]
		claim, err := filelock.TryLock("ticket\x00"+run+"\x00"+id, filelock.Options{})
		if err != nil {
			return dropped, err
		}
		if !claim.OK {
			continue
		}
		cancelled, err := cancelExcludedTicket(dir, root, run, id, cfg)
		claim.Release()
		if cancelled {
			dropped = append(dropped, id)
		}
		if err != nil {
			return dropped, err
		}
	}
	return dropped, nil
}

func cancelExcludedTicket(dir, root, run, id string, cfg map[string]any) (bool, error) {
	done := filepath.Join(dir, id+".done")
	if _, err := os.Lstat(done); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	// A fresh/retry operation owns this ticket's completion marker.
	claims, err := filepath.Glob(filepath.Join(dir, id+".done.*.fresh"))
	if err != nil {
		return false, err
	}
	if len(claims) > 0 {
		return false, nil
	}
	name := filepath.Join(dir, id+".json")
	if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() {
		return false, nil
	}
	t, err := queue.ReadTicket(dir, id)
	// Leave malformed entries to the worker's ordinary refusal path.
	if err != nil || t["run"] != run {
		return false, nil
	}
	tree := root
	if value, ok := t["tree"].(string); ok {
		tree = value
	}
	rule := ""
	for _, key := range []string{"file", "by_file"} {
		file, ok := t[key].(string)
		if !ok {
			continue
		}
		matched, supported := ExclusionAt(cfg, tree, file)
		if !supported {
			return false, fmt.Errorf("invalid review.exclude")
		}
		if matched != "" {
			rule = matched
			break
		}
	}
	if rule == "" {
		return false, nil
	}
	// Keep a tombstone: a worker with a stale pending list checks this after
	// acquiring the claim, before it starts a model session.
	data, err := json.Marshal(map[string]any{"ticket": id, "status": "cancelled", "reason": "review.exclude", "rule": rule})
	if err != nil {
		return false, err
	}
	marker, err := os.OpenFile(done, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, writeErr := marker.Write(append(data, '\n'))
	closeErr := marker.Close()
	if writeErr != nil {
		return false, writeErr
	}
	if closeErr != nil {
		return false, closeErr
	}
	if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
		return true, err
	}
	return true, nil
}
