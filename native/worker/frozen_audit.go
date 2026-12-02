package worker

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"

	"github.com/ricardov03/code-forge/native/jev"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
)

// The sample is stable for a run and block, independent of edits and retries.
func frozenAuditSample(run, block string) bool {
	sum := sha256.Sum256([]byte(run + "\x00" + block))
	return binary.BigEndian.Uint64(sum[:8])%10 == 0
}

func (w *TicketRunner) frozenRisk(root, base string, files []string, cfg map[string]any) (float64, bool) {
	ask := w.jevAsk()
	if ask == nil {
		return 0, true
	}
	q, ok := jev.RiskPayload(cfg)
	if !ok {
		return 1, false
	}
	highest := 0.0
	for _, f := range files {
		diff, err := review.ReadFileDiff(root, f, base)
		if err != nil {
			return 1, false
		}
		result, err := ask(ledger.Object{{Key: "paths", Value: []any{f}}, {Key: "diff_stat", Value: fmt.Sprintf("+%d -%d", diff.PlusCount, diff.MinusCount)}}, q)
		if err != nil || !result.OK {
			return 1, false
		}
		answers, _ := result.Answers.(map[string]any)
		answer, _ := answers["risk"].(map[string]any)
		score, ok := answer["score"].(float64)
		if !ok || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 3 {
			return 1, false
		}
		highest = max(highest, score)
	}
	return highest, true
}

// auditFrozen forces a full lens on each file of the same immutable commit.
// A failed audit prevents every batch approval; any finding routes its file
// through the ordinary fix loop. The audit never grants its own approval.
func (w *TicketRunner) auditFrozen(p *frozenPlan, snapshot frozenSnapshot, files []string, id string, write func(ledger.Object) error) ([]any, bool, error) {
	block, _ := p.t.Get("block").(string)
	all := []any{}
	for _, file := range files {
		risk := 1.0
		in := review.Input{RepoRoot: snapshot.root, File: file, Base: *p.e.base, Cfg: p.cfg, Risk: &risk, Kind: "code", WorkDir: filepath.Join(p.workDir, "audit-"+shaPath(file)), RulesDigest: p.digest, FactsExcerpt: p.facts}
		spawn := w.pooled(id, p.cfg, w.reviewSpawn(w.sessionOpts(p.cfg, block, p.timeout), w.sessionDeps()))
		deps := review.Deps{WriteRow: write, Warn: w.Warn, ReadRows: w.readRows, Found: w.foundFor(block), Spawn: func(o review.SpawnOpts) (ledger.Object, error) {
			if o.RowExtra == nil {
				o.RowExtra = ledger.Object{}
			}
			o.RowExtra.Set("review_scope", "block_diff_audit")
			o.RowExtra.Set("tree_sha", snapshot.sha)
			o.RowExtra.Set("review_session", id)
			o.RowExtra.Set("file", file)
			return spawn(o)
		}}
		res, err := review.File(in, deps)
		if err != nil {
			return nil, false, err
		}
		if res.Get("status") != "reviewed" {
			return nil, false, nil
		}
		findings, _ := res.Get("findings").([]any)
		for _, raw := range findings {
			f, ok := raw.(ledger.Object)
			if !ok || f.Get("file") != file {
				return nil, false, nil
			}
		}
		all = append(all, findings...)
		if err := write(ledger.Object{{Key: "event", Value: "review.frozen_audit"}, {Key: "file", Value: file}, {Key: "tree_sha", Value: snapshot.sha}, {Key: "review_session", Value: id}, {Key: "findings", Value: findings}, {Key: "approved", Value: len(findings) == 0}}); err != nil {
			return nil, false, err
		}
	}
	return all, true, nil
}

func shaPath(file string) string {
	sum := sha256.Sum256([]byte(file))
	return fmt.Sprintf("%x", sum[:8])
}
