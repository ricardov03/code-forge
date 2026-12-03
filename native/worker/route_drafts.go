package worker

import (
	reviewbench "github.com/ricardov03/code-forge/native/bench/review"
	"github.com/ricardov03/code-forge/native/sign"
)

// captureBenchDrafts observes history at routing refreshes. Approval and gate
// evidence must authenticate; scan-git's unsigned outcome rows remain usable.
func (w *TicketRunner) captureBenchDrafts(rows []any) {
	var trusted []any
	for _, raw := range rows {
		row, ok := obj(raw)
		if !ok {
			continue
		}
		if run, _ := row["run"].(string); run != "" && run != w.RunID {
			continue
		}
		switch row["event"] {
		case "review.approved", "gate.red", "gate.done", "review.reverted":
			if row["run"] != w.RunID {
				continue
			}
			v, e := sign.VerifyRow(row, w.Key)
			valid := e == nil && v.OK
			if valid {
				trusted = append(trusted, row)
			}
		case "outcome":
			if row["outcome"] == "reverted" && row["outcome_source"] == "git" {
				trusted = append(trusted, row)
			}
		}
	}
	if _, err := reviewbench.CaptureDrafts(w.RepoRoot, trusted); err != nil && w.Warn != nil {
		w.Warn("review_bench_drafts", err.Error())
	}
}
