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
	owner    *TicketRunner
	index    ledger.CompleteIndex
	runIndex ledger.CompleteIndex
}

func (w *TicketRunner) cachedLedgerViews() ([]any, []ledger.Object, error) {
	return w.ledgerViews(false)
}
func (w *TicketRunner) cachedRunLedgerViews() ([]any, []ledger.Object, error) {
	return w.ledgerViews(true)
}
func (w *TicketRunner) ledgerViews(runOnly bool) ([]any, []ledger.Object, error) {
	workerLedgerCache.Lock()
	defer workerLedgerCache.Unlock()
	if workerLedgerCache.owner != w {
		workerLedgerCache.owner = w
		workerLedgerCache.index = ledger.CompleteIndex{}
		workerLedgerCache.runIndex = ledger.CompleteIndex{}
	}
	dir := filepath.Join(w.Home, ".code-forge", "ledger")
	var rows []any
	var objects []ledger.Object
	var err error
	if runOnly {
		rows, objects, err = workerLedgerCache.runIndex.RefreshRun(dir, w.Slug, w.RunID)
	} else {
		rows, objects, err = workerLedgerCache.index.Refresh(dir, w.Slug)
	}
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

// Run-only readers keep the injected full-reader seam compatible while the
// production index discards foreign rows before retaining the parsed views.
func (w *TicketRunner) readRunRows() ([]any, error) {
	if w.ReadRows == nil {
		rows, _, err := w.cachedRunLedgerViews()
		return rows, err
	}
	rows, err := w.ReadRows()
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, value := range rows {
		if row, ok := value.(map[string]any); ok && row["run"] == w.RunID {
			out = append(out, row)
		}
	}
	return out, nil
}
func (w *TicketRunner) readRunObjects() ([]ledger.Object, error) {
	if w.ReadRows == nil {
		_, objects, err := w.cachedRunLedgerViews()
		return objects, keepHandover(err)
	}
	rows, err := w.readRunRows()
	if err != nil {
		return nil, err
	}
	out := []ledger.Object{}
	for _, row := range rows {
		data, err := ledger.Stringify(row, false)
		if err != nil {
			return nil, unsupported("ledger row encode")
		}
		obj, err := ledger.ParseObject(data)
		if err != nil {
			return nil, unsupported("ledger row decode")
		}
		out = append(out, obj)
	}
	return out, nil
}
