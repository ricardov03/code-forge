package worker

import (
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
	"github.com/ricardov03/code-forge/native/sign"
)

// Cache the complete successful review, including every lens and peer context.
// Refusals, answer tickets and batch reviews cannot seed this cache.
func (w *TicketRunner) approvalCacheFields(p *enginePlan) (reviewcache.Fields, bool) {
	if p == nil || p.answers != nil || p.light != nil || p.frozen != nil || !p.ordinary || reviewOf(p.input.Cfg)["cache"] == false {
		return reviewcache.Fields{}, false
	}
	in := p.input
	diff, err := review.ReadFileDiff(in.RepoRoot, in.File, in.Base)
	if err != nil {
		return reviewcache.Fields{}, false
	}
	lenses := map[string]string{}
	for _, lens := range review.Lenses {
		text, err := review.LoadLens(lens)
		if err != nil {
			return reviewcache.Fields{}, false
		}
		lenses[lens] = text
	}
	peers := map[string]string{}
	for _, file := range in.Peers {
		d, err := review.ReadFileDiff(in.RepoRoot, file, in.Base)
		if err != nil {
			return reviewcache.Fields{}, false
		}
		peers[file] = d.DiffText
	}
	// File path is deliberate: identical bytes at another path have different semantics.
	rec, syntax, err := w.readRecord()
	if err != nil || syntax {
		return reviewcache.Fields{}, false
	}
	blocks, _ := rec.Get("blocks").(ledger.Object)
	entry, _ := blocks.Get(p.ticket.Block).(ledger.Object)
	context := []any{in.File, in.RulesDigest, in.FactsExcerpt, peers, in.OwnedFiles, in.TestFiles, diff.Kind, diff.Related, diff.Definitions}
	return reviewcache.Fields{Content: p.ticket.ContentHash, Hunks: config.Hash(diff.DiffText), Lens: config.Hash(lenses), Reviewer: config.Hash(in.Cfg), Context: config.Hash(context), Acceptance: config.Hash([]any{entry.Get("acceptance"), entry.Get("acceptance_revision")})}, true
}

func (w *TicketRunner) storeApproval(p *enginePlan, fields reviewcache.Fields) {
	rows, err := w.readRunRows()
	if err != nil {
		return
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row, ok := rows[i].(map[string]any)
		if !ok {
			continue
		}
		if row["run"] != w.RunID || row["block"] != p.ticket.Block || row["file"] != p.ticket.File || row["content_hash"] != p.ticket.ContentHash {
			continue
		}
		if row["event"] == "review.approved" {
			if !review.ApprovalHasLegacyStale(rows, row) {
				_ = (reviewcache.Store{Root: w.RepoRoot}).Put(fields, row, w.Key)
			}
			return
		}
	}
}

func (w *TicketRunner) recordRepeat(p *enginePlan) {
	rows, err := w.readRunObjects()
	if err != nil {
		return
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row.Get("run") != w.RunID || row.Get("block") != p.ticket.Block || row.Get("file") != p.ticket.File || row.Get("event") != "review.result" {
			continue
		}
		valid, e := sign.VerifyRow(row.Map(), w.Key)
		if e != nil || !valid.OK {
			continue
		}
		out, e := w.signObject(ledger.Object{{Key: "run", Value: w.RunID}, {Key: "event", Value: "review.repeat"}, {Key: "block", Value: p.ticket.Block}, {Key: "file", Value: p.ticket.File}, {Key: "content_hash", Value: p.ticket.ContentHash}, {Key: "ticket", Value: p.input.Ticket}})
		if e == nil {
			_ = w.writeRow(out)
		}
		return
	}
}

// A hit creates evidence in this run, never a copied source-run signature.
func (w *TicketRunner) reuseApproval(p *enginePlan, fields reviewcache.Fields) (ledger.Object, bool) {
	// Get verifies the repository-key MAC over the entire envelope and fields.
	// The old run key is deliberately not loaded or replaced by this run key.
	from, ok := (reviewcache.Store{Root: w.RepoRoot}).Get(fields)
	if !ok {
		return nil, false
	}
	rows, err := w.readRows()
	if err != nil || review.ApprovalHasLegacyStale(rows, from) {
		return nil, false
	}
	row, err := w.signObject(ledger.Object{{Key: "run", Value: w.RunID}, {Key: "event", Value: "review.approved"}, {Key: "block", Value: p.ticket.Block}, {Key: "file", Value: p.ticket.File}, {Key: "content_hash", Value: p.ticket.ContentHash}, {Key: "ticket", Value: p.input.Ticket}, {Key: "source", Value: "cache"}, {Key: "from", Value: from}, {Key: "cache_key", Value: fields.Key()}})
	if err != nil || w.writeRow(row) != nil {
		return nil, false
	}
	return ledger.Object{{Key: "event", Value: "review.result"}, {Key: "block", Value: p.ticket.Block}, {Key: "file", Value: p.ticket.File}, {Key: "content_hash", Value: p.ticket.ContentHash}, {Key: "status", Value: "reviewed"}, {Key: "approved", Value: true}, {Key: "engine", Value: "cache"}, {Key: "source", Value: "cache"}, {Key: "sessions", Value: []any{}}}, true
}
