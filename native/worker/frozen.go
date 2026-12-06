package worker

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
	"github.com/ricardov03/code-forge/native/session"
)

type frozenPlan struct {
	t                            ledger.Object
	e                            blockEntry
	cfg                          map[string]any
	root, digest, facts, workDir string
	timeout                      float64
	risk                         float64
}

// frozenFiles expands ownership, including unchanged owned peers, before
// assessing risk. Exclusions cannot hide a sensitive file from this guard.
func frozenFiles(e blockEntry, root string) (changed, allOwned []string, err error) {
	if e.base == nil {
		return nil, nil, fmt.Errorf("no block base")
	}
	files, ok, err := computeFileSet(root, *e.base)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, fmt.Errorf("no changed file set")
	}
	listed, err := gitx.Run(root, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	add := func(f string) {
		if f != "" && !seen[f] && owned.OwnsFile(e.owned, e.ownedKinds, f) {
			seen[f] = true
			allOwned = append(allOwned, f)
		}
	}
	for _, f := range splitNul(listed) {
		add(f)
	}
	for _, f := range files {
		if owned.OwnsFile(e.owned, e.ownedKinds, f) {
			changed = append(changed, f)
			add(f)
		}
	}
	for _, raw := range e.owned {
		if f, ok := raw.(string); ok && !globChar.MatchString(f) && e.ownedKinds.Get(f) != "dir" {
			add(f)
		}
	}
	gitx.SortStrings(changed)
	gitx.SortStrings(allOwned)
	return changed, allOwned, nil
}

func (w *TicketRunner) frozenEligible(p *frozenPlan) ([]string, bool, error) {
	if p.e.kind != "light" && p.e.kind != "trivial" && !p.e.featureReview {
		return nil, false, nil
	}
	files, all, err := frozenFiles(p.e, p.root)
	if err != nil {
		return nil, false, err
	}
	file, _ := p.t.Get("file").(string)
	in := review.Input{RepoRoot: p.root, File: file, Base: *p.e.base, Cfg: p.cfg, Kind: p.e.kind, OwnedFiles: all, ChangedFiles: files}
	if len(files) == 0 || !p.e.featureReview && !review.LowRiskInput(in) {
		return nil, false, nil
	}
	risk, known := 0.0, true
	if !p.e.featureReview {
		risk, known = w.frozenRisk(p.root, *p.e.base, all, p.cfg)
	}
	if !known || risk >= 1 {
		return nil, false, nil
	}
	p.risk = risk

	for _, f := range files {
		rule, err := w.exclusion(f, p.cfg)
		if err != nil {
			return nil, false, err
		}
		if rule != "" {
			return nil, false, nil
		}
	}
	_, fits, err := review.PrepareFrozen(review.LightInput{RepoRoot: p.root, Files: files, Base: *p.e.base, Cfg: p.cfg, WorkDir: p.workDir, FactsExcerpt: p.facts, RulesDigest: p.digest}, strings.Repeat("0", 40), strings.Repeat("0", 24))
	if p.e.featureReview && !fits && err == nil {
		return nil, false, fmt.Errorf("full feature diff exceeds review budget; increase full_in before a new MVP run")
	}
	return files, fits, err
}

func (w *TicketRunner) planFrozen(t ledger.Object, e blockEntry, cfg map[string]any, root, digest, facts string, timeout float64) (*frozenPlan, error) {
	id, _ := t.Get("ticket").(string)
	block, _ := t.Get("block").(string)
	retired, err := w.frozenRetired(block)
	if err != nil {
		return nil, err
	}
	if retired {
		return nil, nil
	}
	p := &frozenPlan{t: t, e: e, cfg: cfg, root: root, digest: digest, facts: facts, timeout: timeout, workDir: filepath.Join(w.RunRootDir, "packets", id)}
	_, ok, err := w.frozenEligible(p)
	if err != nil || !ok {
		return nil, err
	}
	for _, c := range review.LightSpawnChecks(cfg) {
		o := w.sessionOpts(c.Cfg, block, timeout)
		if err := session.CheckReview(o, c.Level, c.Role); err != nil {
			return nil, unsupported(err.Error())
		}
	}
	return p, nil
}

func (w *TicketRunner) runFrozen(p *frozenPlan) (out ledger.Object, ordinary bool, err error) {
	block, _ := p.t.Get("block").(string)
	err = filelock.WithLock(BlockLockKey(w.RunID, block), func() error {
		var inner error
		out, ordinary, inner = w.frozenLocked(p)
		return inner
	}, filelock.Options{})
	return out, ordinary, err
}

func (w *TicketRunner) frozenLocked(p *frozenPlan) (ledger.Object, bool, error) {
	block, _ := p.t.Get("block").(string)
	file, _ := p.t.Get("file").(string)
	id, _ := p.t.Get("ticket").(string)
	retired, err := w.frozenRetired(block)
	if err != nil {
		return nil, false, err
	}
	if retired {
		return nil, true, nil
	}
	files, eligible, err := w.frozenEligible(p)
	if err != nil {
		return nil, false, err
	}
	if !eligible {
		return nil, true, nil
	}

	_, allOwned, err := frozenFiles(p.e, p.root)
	if err != nil {
		return nil, false, err
	}
	ownedHashes := []watchHash{}
	for _, f := range allOwned {
		h, err := gitx.ContentHash(p.root, f)
		if err != nil {
			return nil, false, err
		}
		ownedHashes = append(ownedHashes, watchHash{f, h})
	}
	hashes := []watchHash{}
	for _, f := range files {
		h, err := gitx.ContentHash(p.root, f)
		if err != nil {
			return nil, false, err
		}
		hashes = append(hashes, watchHash{f, h})
	}
	current := false
	for _, h := range hashes {
		if h.file == file && h.hash == p.t.Get("content_hash") {
			current = true
		}
	}
	if !current {
		return ledger.Object{{Key: "status", Value: "stale"}, {Key: "approved", Value: false}}, false, nil
	}
	snapshot, err := freezeBlock(p.root, *p.e.base, p.workDir, hashes)
	if err != nil {
		return nil, true, nil
	}
	fields, identified := w.frozenCacheFields(p, snapshot, files, hashes, ownedHashes)
	cacheable := !p.e.featureReview && identified && reviewOf(p.cfg)["cache"] != false
	rows, err := w.readRunObjects()
	if err != nil {
		return nil, false, err
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Get("run") == w.RunID && r.Get("block") == block && r.Get("event") == "review.frozen_result" && r.Get("tree_sha") == snapshot.sha && identified && r.Get("cache_key") == fields.Key() && verified(r, w.Key) {
			results, _ := r.Get("outcomes").(ledger.Object)
			if cached, ok := results.Get(file).(ledger.Object); ok {
				if cached.Get("per_file") == true {
					return nil, true, nil
				}
				return cached, false, nil
			}
		}
	}
	// The first ticket id cites the session shared by every file. A cache
	// hit still passes the independent audit and live-content guards below.
	write := func(row ledger.Object) error { return w.writeBlockRow(block, row) }
	var from map[string]any
	hit := false
	if cacheable {
		from, hit = (reviewcache.Store{Root: w.RepoRoot}).Get(fields)
	}
	round := 0
	var res ledger.Object
	if hit {
		res = ledger.Object{{Key: "status", Value: "reviewed"}, {Key: "approved", Value: true}, {Key: "review_scope", Value: "block_diff"}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "review_session", Value: id}, {Key: "source", Value: "cache"}, {Key: "from", Value: from}, {Key: "cache_key", Value: fields.Key()}, {Key: "sessions", Value: []any{}}, {Key: "findings", Value: []any{}}}
	} else {
		// Preserve B545's reservation and crash/restart cap for model calls.
		light := &lightPlan{t: p.t, block: block, file: file, hash: p.t.Get("content_hash").(string), id: id, e: p.e, cfg: p.cfg, contentRoot: p.root}
		st, err := w.lightDecide(light)
		if err != nil {
			return nil, false, err
		}
		if st.outcome != nil {
			return st.outcome, false, nil
		}
		if st.ordinary {
			return nil, true, nil
		}
		round = st.round
		batch, fits, err := review.PrepareFrozen(review.LightInput{RepoRoot: snapshot.root, CheckRoot: p.root, Files: files, Base: *p.e.base, Cfg: p.cfg, WorkDir: p.workDir, FactsExcerpt: p.facts, RulesDigest: p.digest}, snapshot.sha, id)
		if err != nil {
			return nil, false, err
		}
		if !fits {
			return nil, true, nil
		}
		if err := write(ledger.Object{{Key: "event", Value: "review.light_batch"}, {Key: "round", Value: float64(round)}, {Key: "signature", Value: st.signature}}); err != nil {
			return nil, false, err
		}
		if err := write(ledger.Object{{Key: "event", Value: "review.frozen"}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "review_session", Value: id}, {Key: "files", Value: files}}); err != nil {
			return nil, false, err
		}
		deps := review.Deps{Spawn: w.pooled(id, p.cfg, w.reviewSpawn(w.sessionOpts(p.cfg, block, p.timeout), w.sessionDeps())), WriteRow: write, Warn: w.Warn, ReadRows: w.readRows, Found: w.foundFor(block)}
		res, err = batch.Run(deps)
		if err != nil {
			return nil, false, err
		}
	}

	auditFindings := []any{}
	if res.Get("status") == "reviewed" && !p.e.featureReview && frozenAuditSample(w.RunID, block) {
		var auditOK bool
		auditFindings, auditOK, err = w.auditFrozen(p, snapshot, files, id, write)
		if err != nil {
			return nil, false, err
		}
		if !auditOK {
			return ledger.Object{{Key: "status", Value: "unavailable"}, {Key: "approved", Value: false}, {Key: "reason", Value: "block-diff-audit"}}, false, nil
		}
	}
	// No partial approval when any member moved while the session ran.
	nowFiles, nowOwned, err := frozenFiles(p.e, p.root)
	if err != nil || strings.Join(files, "\x00") != strings.Join(nowFiles, "\x00") || strings.Join(allOwned, "\x00") != strings.Join(nowOwned, "\x00") {
		return ledger.Object{{Key: "status", Value: "stale"}, {Key: "approved", Value: false}, {Key: "reason", Value: "frozen-tree-moved"}}, false, nil
	}
	for _, h := range ownedHashes {
		now, err := gitx.ContentHash(p.root, h.file)
		if err != nil || now != h.hash {
			return ledger.Object{{Key: "status", Value: "stale"}, {Key: "approved", Value: false}, {Key: "reason", Value: "frozen-tree-moved"}}, false, nil
		}
	}
	if res.Get("status") != "reviewed" {
		return res, false, nil
	}
	findings, _ := res.Get("findings").([]any)
	findings = append(append([]any{}, findings...), auditFindings...)
	for _, raw := range findings {
		f, ok := raw.(ledger.Object)
		matched := false
		if ok {
			for _, h := range hashes {
				if f.Get("file") == h.file {
					matched = true
					break
				}
			}
		}
		if !matched {
			return ledger.Object{{Key: "status", Value: "unavailable"}, {Key: "approved", Value: false}, {Key: "reason", Value: "frozen-finding-file"}}, false, nil
		}
	}

	outcomes := ledger.Object{}
	wt := &Watch{Runner: w, Clock: w.now}
	for _, h := range hashes {
		own := []any{}
		blocking := false
		for _, raw := range findings {
			f, _ := raw.(ledger.Object)
			if f.Get("file") == h.file {
				own = append(own, raw)
				blocking = true
			}
		}
		outcome := res.Clone()
		outcome.Set("findings", own)
		outcome.Set("approved", !blocking)
		outcome.Set("round", float64(round))
		if blocking {
			outcome.Set("reason", "findings-open")
			outcome.Set("next", ledger.Object{{Key: "action", Value: "fix"}, {Key: "level", Value: p.e.level}})
		} else {
			outcome.Set("next", ledger.Object{{Key: "action", Value: "complete"}})
		}
		if blocking {
			outcome.Set("per_file", true)
			outcomes.Set(h.file, outcome)
			if err := write(ledger.Object{{Key: "event", Value: "review.frozen_fallback"}, {Key: "file", Value: h.file}, {Key: "content_hash", Value: h.hash}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "review_session", Value: id}, {Key: "findings", Value: own}}); err != nil {
				return nil, false, err
			}
			continue
		}
		outcomes.Set(h.file, outcome)
		if !hit {
			if err := write(ledger.Object{{Key: "event", Value: "review.round"}, {Key: "file", Value: h.file}, {Key: "content_hash", Value: h.hash}, {Key: "round", Value: float64(round)}, {Key: "risk", Value: p.risk}, {Key: "kind", Value: "full"}, {Key: "level", Value: p.e.level}, {Key: "open_after", Value: float64(len(own))}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "review_session", Value: id}}); err != nil {
				return nil, false, err
			}
		}
		if !blocking {
			approval := ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "file", Value: h.file}, {Key: "content_hash", Value: h.hash}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "review_session", Value: id}}
			if hit {
				approval.Set("source", "cache")
				approval.Set("from", from)
				approval.Set("cache_key", fields.Key())
			}
			// B1248: the signed review context lets a normal commit of
			// these bytes skip the reviewer (B1235); without it the row
			// proves nothing there.
			base := "HEAD"
			if p.e.base != nil {
				base = *p.e.base
			}
			if context, err := review.BlockProofContext(p.root, base, h.file); err == nil {
				approval.Set("review_context", context)
			}
			if err := write(approval); err != nil {
				return nil, false, err
			}
		}
		var tree *string
		if s, ok := p.t.Get("tree").(string); ok {
			tree = &s
		}
		plan, err := wt.plan(block, h, tree)
		if err != nil {
			return nil, false, err
		}
		if err := wt.enqueue(QueueDir(w.RepoRoot), plan); err != nil {
			return nil, false, err
		}
		if plan.excluded {
			continue
		}
		result := outcome.Clone()
		result.Set("block", block)
		result.Set("file", h.file)
		result.Set("content_hash", h.hash)
		result.Set("open", own)
		result.Set("worker", w.Worker)
		row := result.Clone()
		row.Set("event", "review.result")
		row.Set("ticket", plan.id)
		if err := write(row); err != nil {
			return nil, false, err
		}
		if err := w.writeResultFor(plan.id, result); err != nil {
			return nil, false, err
		}
	}
	if err := write(ledger.Object{{Key: "event", Value: "review.frozen_result"}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "outcomes", Value: outcomes}, {Key: "cache_key", Value: fields.Key()}}); err != nil {
		return nil, false, err
	}
	if cacheable && !hit && len(findings) == 0 && res.Get("approved") == true {
		// Store only after every file check, audit and content guard succeeded.
		w.storeFrozenApproval(fields, block, hashes[0].file, snapshot.sha, id)
	}
	outcome, _ := outcomes.Get(file).(ledger.Object)
	if outcome.Get("per_file") == true {
		return nil, true, nil
	}
	return outcome, false, nil
}

// A batch finding retires the optimization for this block. Content changes
// must enter the existing per-file state, not restart a clean batch round.
func (w *TicketRunner) frozenRetired(block string) (bool, error) {
	rows, err := w.readRunObjects()
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.Get("run") == w.RunID && row.Get("block") == block && row.Get("event") == "review.frozen_fallback" && verified(row, w.Key) {
			return true, nil
		}
	}
	return false, nil
}
