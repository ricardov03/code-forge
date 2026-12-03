package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

// apfResolveWarnings is the unattended caller of the existing agent-waiver
// judge. It runs after FixLoopRound has saved the patch check's stop, never
// as another review round. A refusal remains stopped and becomes found work.
func apfResolveWarnings(home, run string, t worker.FixLoopTicket, r worker.FixLoopRequest, outcome ledger.Object) (ledger.Object, error) {
	findings, _ := outcome.Get("findings").([]any)
	if outcome.Get("status") != "stopped" || len(findings) == 0 || !review.LowRiskInput(r.Input) {
		return outcome, nil
	}
	for _, raw := range findings {
		f, ok := raw.(ledger.Object)
		if !ok || f.Get("severity") != "warning" || strings.TrimSpace(blockString(f.Get("id"))) == "" {
			return outcome, nil
		}
	}
	out := outcome.Clone()
	err := filelock.WithLock(worker.BlockLockKey(run, t.Block), func() error {
		rows, err := r.ReadRows()
		if err != nil {
			return err
		}
		loaded, err := worker.LoadState(worker.StateWhere{Home: home, RunRootDir: r.RunRootDir, RunID: run, Block: t.Block, File: t.File, ContentRoot: r.ContentRoot, Key: r.Key, Rows: rows}, false)
		if err != nil {
			return err
		}
		s := loaded.State
		cap := 2.0
		if v, ok := blockMap(r.Cfg["review"])["max_rounds_low_risk"].(float64); ok {
			cap = max(1, v)
		}
		round, _ := s.Get("round").(float64)
		next := blockObject(s.Get("next"))
		if loaded.Status != "ok" || s.Get("status") != "stopped" || s.Get("l3_rung_used") != true || round < cap || s.Get("stop_content_hash") != t.ContentHash || (next.Get("reason") != "l3_patch_exhausted" && next.Get("reason") != "review_cap") {
			return nil
		}
		findings, _ = s.Get("open").([]any)
		if len(findings) == 0 {
			return nil
		}
		for _, raw := range findings {
			f, ok := raw.(ledger.Object)
			if !ok || f.Get("severity") != "warning" || strings.TrimSpace(blockString(f.Get("id"))) == "" {
				return nil
			}
		}
		record, err := state.ReadRun(home, run)
		if err != nil {
			return err
		}
		if !stepGrantActive(record, autopilotNow()) {
			return nil
		}
		data, err := os.ReadFile(filepath.Join(r.ContentRoot, t.File))
		if err != nil {
			return err
		}
		hash, err := gitx.ContentHash(r.ContentRoot, t.File)
		if err != nil {
			return err
		}
		if hash != t.ContentHash || fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
			return nil
		}
		allWaived := true
		for _, raw := range findings {
			f := raw.(ledger.Object)
			id := blockString(f.Get("id"))
			in := apfInput{source: "review", from: t.Block, severity: apfSevNormal, title: "Remaining review warning: " + blockString(f.Get("claim")),
				evidence:    fmt.Sprintf("%s finding %s after the low-risk cap and one L3 patch: %s", t.File, id, blockString(f.Get("evidence"))),
				fingerprint: "post-patch-warning:" + run + ":" + t.Block + ":" + t.File + ":" + id + ":" + hash}
			fp := apfFingerprint(in, in.title, in.evidence)
			waived, unwaived := false, false
			var backlogRow ledger.Object
			for _, row := range rows {
				if row.Get("run") != run || !gatecheck.Verified(row.Map(), r.Key) {
					continue
				}
				if row.Get("event") == "autopilot.found" && row.Get("fingerprint") == fp {
					backlogRow = row
				}
				if row.Get("block") != t.Block || row.Get("file") != t.File || row.Get("finding") != id {
					continue
				}
				if row.Get("event") == "review.waived" && row.Get("content_hash") == hash && row.Get("by") == "agent" && row.Get("verdict") == "agree" {
					waived = true
				}
				if row.Get("event") == "review.unwaived" {
					unwaived = true
				}
			}
			// An explicit owner reversal cannot be undone by an automatic retry.
			if unwaived {
				return nil
			}
			if waived {
				continue
			}
			if backlogRow != nil {
				if warning := apfNextRelease(home, run, []apfResult{{entry: backlogRow}}, autopilotNow().Truncate(time.Millisecond)); warning != "" {
					return fmt.Errorf("%s", warning)
				}
				allWaived = false
				continue
			}
			reason := "The low-risk fix cap and the file's one L3 patch are exhausted; assess whether current code evidence justifies leaving this warning for now."
			packet := ledger.Object{{Key: "finding", Value: f}, {Key: "reason", Value: reason}, {Key: "file", Value: ledger.Object{{Key: "path", Value: t.File}, {Key: "content", Value: string(data)}}}, {Key: "content_hash", Value: hash}, {Key: "round", Value: round}, {Key: "l3_rung_used", Value: true}}
			p := blockPreview{home: home, run: run, id: t.Block, record: record}
			verdict, judgeReason, ok := p.bjJudge(r.Cfg, packet, bjWaiveLens)
			// The owner may stop the grant or edit the file while the judge runs.
			record, err = state.ReadRun(home, run)
			if err != nil {
				return err
			}
			current, err := gitx.ContentHash(r.ContentRoot, t.File)
			if err != nil {
				return err
			}
			if !stepGrantActive(record, autopilotNow()) || current != hash {
				return nil
			}
			if ok && verdict == "agree" {
				row := ledger.Object{{Key: "event", Value: "review.waived"}, {Key: "block", Value: t.Block}, {Key: "file", Value: t.File}, {Key: "content_hash", Value: hash}, {Key: "finding", Value: id}, {Key: "severity", Value: "warning"}, {Key: "by", Value: "agent"}, {Key: "verdict", Value: "agree"}, {Key: "reason", Value: reason}, {Key: "judge_reason", Value: judgeReason}}
				signed, err := state.WriteSigned(home, run, row)
				if err != nil {
					return err
				}
				rows = append(rows, signed)
				continue
			}
			allWaived = false
			in.evidence += "; L3 agent-waiver judge refused: " + judgeReason
			now := autopilotNow().Truncate(time.Millisecond)
			results, err := apfRecord(home, run, []apfInput{in}, now)
			if err != nil {
				return err
			}
			if warning := apfNextRelease(home, run, results, now); warning != "" {
				return fmt.Errorf("%s", warning)
			}
		}
		if allWaived {
			out.Set("status", "reviewed")
			out.Set("reason", "warnings-waived")
			out.Delete("stopped")
			out.Set("next", ledger.Object{{Key: "action", Value: "done"}, {Key: "reason", Value: "warnings-waived"}})
		} else {
			out.Set("reason", "warnings-backlogged")
		}
		return nil
	}, filelock.Options{})
	return out, err
}
