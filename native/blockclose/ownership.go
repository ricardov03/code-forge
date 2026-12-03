package blockclose

import (
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/ledger"
)

// AccountedRecord keeps scope and the orphan registry consistent without
// claiming another run's files or mutating its record.
func AccountedRecord(home, run, top, base string, record ledger.Object, changed []string) (ledger.Object, []string) {
	files := []string{}
	prefix := gatecheck.Prefix(top, text(record.Get("workspace")))
	blocks := object(record.Get("blocks"))
	for _, file := range changed {
		ownedHere := false
		for _, entry := range blocks {
			ownedHere = ownedHere || gatecheck.Owns(prefix, object(entry.Value), file)
		}
		if !ownedHere {
			files = append(files, file)
		}
	}
	orphans, _ := record.Get("orphans").([]any)
	for _, v := range orphans {
		files = append(files, text(v))
	}
	accounted := gatecheck.ClosedChanges(home, top, base, run, record, files)
	remaining := []string{}
	for _, file := range changed {
		if !accounted[file] {
			remaining = append(remaining, file)
		}
	}
	kept := []any{}
	for _, v := range orphans {
		if !accounted[text(v)] {
			kept = append(kept, v)
		}
	}
	copy := record.Clone()
	copy.Set("orphans", kept)
	return copy, remaining
}
