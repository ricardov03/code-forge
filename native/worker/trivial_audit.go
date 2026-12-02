package worker

import (
	"os"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
)

// FullTrivialAudit uses the configured reviewer routes with the existing full
// batch lens. It does not enter or alter the worker's fix loop or round cap.
func FullTrivialAudit(in review.LightInput, deps review.Deps) (ledger.Object, error) {
	lines := 0
	for _, file := range in.Files {
		data, err := os.ReadFile(filepath.Join(in.RepoRoot, file))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		lines += countLines(data)
	}
	routed, err := explicitRoutes(in.Cfg, lines, false, defaultSessionTimeoutS)
	if err != nil {
		return nil, err
	}
	in.Cfg = routed.cfg
	in.Quick = false
	for _, row := range routed.rows {
		if deps.WriteRow != nil {
			if err := deps.WriteRow(row); err != nil {
				return nil, err
			}
		}
	}
	batch, err := review.PrepareLight(in)
	if err != nil {
		return nil, err
	}
	return batch.Run(deps)
}
