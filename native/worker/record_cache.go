package worker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/ricardov03/code-forge/native/state"
)

var bigRecordLog struct {
	sync.Mutex
	warned bool
}

func (w *TicketRunner) cachedRecordValue() (any, bool, error) {
	if w.Warn != nil || w.SessionDeps.Stderr != nil {
		bigRecordLog.Lock()
		if !bigRecordLog.warned {
			if line := state.BigRecordWarning(w.Home, w.RunID); line != "" {
				bigRecordLog.warned = true
				if w.SessionDeps.Stderr != nil {
					fmt.Fprintln(w.SessionDeps.Stderr, line)
				}
				if w.Warn != nil {
					w.Warn("large_run_record", line)
				}
			}
		}
		bigRecordLog.Unlock()
	}
	return state.ReadRecordValue(filepath.Join(w.Home, ".code-forge", "runs", w.RunID+".json"))
}

func watchReadRecordJSON(path string) (any, error) {
	v, valid, err := state.ReadRecordValue(path)
	if isRecordPathError(err) {
		return nil, nil
	}
	if !valid {
		return nil, &watchUnported{"JSON bytes Node decodes with replacements"}
	}
	if err != nil {
		return nil, nil
	}
	return v, nil
}

func isRecordPathError(err error) bool {
	var pathErr *os.PathError
	return errors.As(err, &pathErr)
}
