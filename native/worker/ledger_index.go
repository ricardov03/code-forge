package worker

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/ricardov03/code-forge/native/ledger"
)

// One worker process serves one run. Keep at most one ledger cache per process,
// rather than a global registry retaining every runner created by a caller.
// The mutex also makes concurrent first reads and test runners safe. Switching
// runners releases the previous cache; it never accumulates project histories.
var workerLedgerCache struct {
	sync.Mutex
	owner *TicketRunner
	index ledger.CompleteIndex
}

func (w *TicketRunner) cachedLedgerViews() ([]any, []ledger.Object, error) {
	workerLedgerCache.Lock()
	defer workerLedgerCache.Unlock()
	if workerLedgerCache.owner != w {
		workerLedgerCache.owner = w
		workerLedgerCache.index = ledger.CompleteIndex{}
	}
	dir := filepath.Join(w.Home, ".code-forge", "ledger")
	rows, objects, err := workerLedgerCache.index.Refresh(dir, w.Slug)
	if err != nil {
		op := "open"
		if pe, ok := err.(*os.PathError); ok && pe.Path == dir {
			op = "scandir"
		}
		if ne := nodeOpenError(err, op); ne != nil {
			return nil, nil, ne
		}
		return nil, nil, unsupported(err.Error())
	}
	return rows, objects, nil
}
