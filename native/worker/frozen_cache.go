package worker

import (
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
)

// A frozen approval has a batch identity, never the identity of an ordinary
// per-file review. All members, unchanged owned context and exact packet policy
// must match before any member can reuse the approval.
func (w *TicketRunner) frozenCacheFields(p *frozenPlan, snapshot frozenSnapshot, files []string, hashes, ownedHashes []watchHash) (reviewcache.Fields, bool) {
	packet, fits, err := review.PrepareFrozen(review.LightInput{RepoRoot: snapshot.root, CheckRoot: p.root, Files: files, Base: *p.e.base, Cfg: p.cfg, WorkDir: p.workDir, FactsExcerpt: p.facts, RulesDigest: p.digest}, strings.Repeat("0", 40), strings.Repeat("0", 24))
	if err != nil || !fits || len(hashes) == 0 {
		return reviewcache.Fields{}, false
	}
	diffs := map[string]string{}
	owned := map[string]string{}
	for _, h := range ownedHashes {
		owned[h.file] = h.hash
	}
	for _, h := range hashes {
		d, err := review.ReadFileDiff(snapshot.root, h.file, *p.e.base)
		if err != nil {
			return reviewcache.Fields{}, false
		}
		diffs[h.file] = d.DiffText
	}
	lens, err := review.LoadLens("full")
	if err != nil {
		return reviewcache.Fields{}, false
	}
	rec, syntax, err := w.readRecord()
	if err != nil || syntax {
		return reviewcache.Fields{}, false
	}
	blocks, _ := rec.Get("blocks").(ledger.Object)
	entry, _ := blocks.Get(p.t.Get("block").(string)).(ledger.Object)
	return reviewcache.Fields{Content: hashes[0].hash, Hunks: config.Hash(diffs), Lens: config.Hash(lens), Reviewer: config.Hash(p.cfg), Context: config.Hash([]any{"block_diff", p.e.kind, files, owned, packet.PacketHash(), entry.Get("test_files")}), Acceptance: config.Hash([]any{entry.Get("acceptance"), entry.Get("acceptance_revision")})}, true
}

func (w *TicketRunner) storeFrozenApproval(fields reviewcache.Fields, block, file, tree, session string) {
	rows, err := w.readRunObjects()
	if err != nil {
		return
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row.Get("event") == "review.approved" && row.Get("run") == w.RunID && row.Get("block") == block && row.Get("file") == file && row.Get("content_hash") == fields.Content && row.Get("tree_sha") == tree && row.Get("review_session") == session {
			_ = (reviewcache.Store{Root: w.RepoRoot}).Put(fields, row.Map(), w.Key)
			return
		}
	}
}
