package worker

import (
	"os"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/session"
)

// b1047CheckedFake adapts the old fake CLI to the required per-file checks.
// Missing/duplicate/wrong checks remain covered by TestB1047CheckedFiles.
func b1047CheckedFake(t *testing.T, w *TicketRunner, block string) {
	t.Helper()
	spawn := session.ReviewSpawn(w.sessionOpts(w.Cfg, block, defaultSessionTimeoutS), w.sessionDeps())
	w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
		res, err := spawn(o)
		if err != nil || res.Get("status") != "ok" || o.RowExtra.Get("review_scope") != "block_diff" {
			return res, err
		}
		data, err := os.ReadFile(o.PromptPath)
		if err != nil {
			return nil, err
		}
		answer := res.Get("answer").(ledger.Object)
		findings, _ := answer.Get("findings").([]any)
		checks := []any{}
		for _, line := range strings.Split(string(data), "\n") {
			if raw, ok := strings.CutPrefix(line, "file_check: "); ok {
				file, err := ledger.DecodeObject([]byte(raw))
				if err != nil {
					return nil, err
				}
				clean := true
				for _, finding := range findings {
					if finding.(ledger.Object).Get("file") == file.Get("file") {
						clean = false
					}
				}
				checks = append(checks, ledger.Object{{Key: "id", Value: file.Get("file")}, {Key: "resolved", Value: clean}, {Key: "why", Value: "checked this file"}, {Key: "current_lines", Value: file.Get("content_hash")}})
			}
		}
		answer.Set("resolved", checks)
		res.Set("answer", answer)
		return res, nil
	}
}
