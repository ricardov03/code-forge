package mvp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/state"
)

// NextBlock preserves the full plan's normal workflow inputs, not the MVP lane.
type NextBlock struct {
	ID          string   `json:"id"`
	Level       string   `json:"level"`
	Kind        string   `json:"kind"`
	Owned       []string `json:"owned_files"`
	DependsOn   []string `json:"depends_on"`
	Cases       int      `json:"cases"`
	Lines       int      `json:"lines"`
	Acceptance  string   `json:"acceptance"`
	TestCommand string   `json:"test_command"`
}
type NextDebt struct {
	Source      string            `json:"source"`
	ReviewBlock string            `json:"review_block"`
	TreeSHA     string            `json:"tree_sha"`
	Hashes      map[string]string `json:"hashes"`
}
type NextResult struct {
	Plan     string      `json:"plan"`
	Pipeline []NextBlock `json:"pipeline"`
	Debt     []NextDebt  `json:"debt"`
}

func nextObject(v any, out any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// NextHighRisk retains configured and built-in risk floors in the normal workflow.
func NextHighRisk(files []any, kinds ledger.Object, high []any) bool {
	for _, raw := range files {
		file := text(raw)
		if protected(file) || owned.OwnsFile(high, nil, file) {
			return true
		}
	}
	for _, raw := range high {
		if owned.OwnsFile(files, kinds, text(raw)) {
			return true
		}
	}
	return false
}

// Next is serialized with block operations. Signed promotion evidence makes
// retries recover the same pipeline even if publication was interrupted.
func Next(home, run, root string, plan []NextBlock, high []any) (NextResult, error) {
	result := NextResult{}
	err := state.UpdateRun(home, run, func(record *ledger.Object) error {
		ws, e := filepath.EvalSymlinks(text(record.Get("workspace")))
		canonical, ce := filepath.EvalSymlinks(root)
		if e != nil || ce != nil || ws != canonical || record.Get("status") != "active" {
			return fmt.Errorf("next requires this active run's workspace")
		}
		rows, err := SignedRows(home, run, *record)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row["event"] == "mvp.next" {
				if err := nextObject(row["next"], &result); err != nil {
					return err
				}
				entries, _ := row["review_blocks"].(map[string]any)
				blocks := obj(record.Get("blocks"))
				for id, raw := range entries {
					if blocks.Get(id) == nil {
						data, err := json.Marshal(raw)
						if err != nil {
							return err
						}
						entry, err := ledger.ParseObject(data)
						if err != nil {
							return err
						}
						blocks.Set(id, entry)
					}
				}
				record.Set("blocks", blocks)
				record.Set("mvp_next", nextResultObject(result))
				record.Set("mode", "plan")
				return writeNextPlan(root, result)
			}
		}
		a, err := Approved(home, run, *record)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(root, a.Scope.Plan))
		if err != nil || scopeHash(data) != a.Scope.PlanSHA {
			return fmt.Errorf("plan sha mismatch or missing plan")
		}
		released := false
		for _, row := range rows {
			if row["event"] == "mvp.released" && row["scope_sha"] == a.ScopeSHA {
				commit, _ := row["commit"].(string)
				_, e := gitx.Run(root, "merge-base", "--is-ancestor", commit, "HEAD")
				if commit != "" && e == nil {
					released = true
					break
				}
			}
		}
		if !released {
			return fmt.Errorf("release the approved MVP before mvp next")
		}
		result = NextResult{Plan: filepath.ToSlash(filepath.Join(".code-forge", "mvp-next", run, "pipeline.md")), Pipeline: []NextBlock{}, Debt: []NextDebt{}}
		byID := map[string]NextBlock{}
		for _, b := range plan {
			if _, dup := byID[b.ID]; dup {
				return fmt.Errorf("duplicate plan block %s", b.ID)
			}
			byID[b.ID] = b
		}
		selected := map[string]bool{}
		for _, out := range a.Scope.Out {
			b, ok := byID[out.Block]
			if !ok || selected[out.Block] || !(b.Level == "L0" || b.Level == "L1" || b.Level == "L2" || b.Level == "L3") || len(b.Owned) == 0 || b.Lines < 1 {
				return fmt.Errorf("invalid Out plan block %s", out.Block)
			}
			b.Kind = "code"
			result.Pipeline = append(result.Pipeline, b)
			selected[b.ID] = true
		}
		// Dependencies retain their original ids, including already delivered In work.
		known := map[string]bool{}
		for _, b := range a.Scope.In {
			known[b.Block] = true
		}
		for id := range selected {
			known[id] = true
		}
		for _, b := range result.Pipeline {
			for _, dep := range b.DependsOn {
				if !known[dep] {
					return fmt.Errorf("unknown phase 2 dependency %s -> %s", b.ID, dep)
				}
			}
		}
		visiting, done := map[string]bool{}, map[string]bool{}
		var visit func(string) error
		visit = func(id string) error {
			if visiting[id] {
				return fmt.Errorf("phase 2 dependency cycle: %s", id)
			}
			if done[id] || !selected[id] {
				return nil
			}
			visiting[id] = true
			for _, dep := range byID[id].DependsOn {
				if err := visit(dep); err != nil {
					return err
				}
			}
			visiting[id] = false
			done[id] = true
			return nil
		}
		for _, b := range result.Pipeline {
			if err := visit(b.ID); err != nil {
				return err
			}
		}
		blocks := obj(record.Get("blocks"))
		for _, item := range blocks {
			b := obj(item.Value)
			// Only delivered MVP work can create debt; review-only entries are excluded.
			if b.Get("level") != "L1" || b.Get("status") != "closed" || b.Get("feature_review") == true {
				continue
			}
			files, _ := b.Get("owned_files").([]any)
			if !NextHighRisk(files, obj(b.Get("owned_kinds")), high) {
				continue
			}
			debt, entry, err := nextSnapshot(*record, b, item.Key)
			if err != nil {
				return err
			}
			if blocks.Get(debt.ReviewBlock) != nil {
				return fmt.Errorf("debt review id already in use: %s", debt.ReviewBlock)
			}
			blocks.Set(debt.ReviewBlock, entry)
			result.Debt = append(result.Debt, debt)
		}
		record.Set("blocks", blocks)
		for _, feature := range obj(record.Get("mvp_features")) {
			group := obj(feature.Value)
			id := text(group.Get("review_block"))
			if id == "" {
				return fmt.Errorf("feature %s waits for all declared parts to close", feature.Key)
			}
			debt, err := nextDebt(*record, feature.Key, id)
			if err != nil {
				return err
			}
			if !nextDebtReviewed(*record, debt, rows) {
				result.Debt = append(result.Debt, debt)
			}
		}
		// Pin normal levels for block open in the promoted plan-mode run.
		for _, b := range result.Pipeline {
			if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "autopilot.level"}, {Key: "block", Value: b.ID}, {Key: "level", Value: b.Level}, {Key: "source", Value: "mvp.next"}}); err != nil {
				return err
			}
		}
		reviewEntries := ledger.Object{}
		for _, debt := range result.Debt {
			reviewEntries.Set(debt.ReviewBlock, blocks.Get(debt.ReviewBlock))
		}
		value := nextResultObject(result)
		if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "mvp.next"}, {Key: "scope_sha", Value: a.ScopeSHA}, {Key: "next", Value: value}, {Key: "review_blocks", Value: reviewEntries}}); err != nil {
			return err
		}
		record.Set("mvp_next", value)
		record.Set("mode", "plan")
		return writeNextPlan(root, result)
	})
	if err == nil {
		err = PublishNext(home, run)
	}
	return result, err
}
func nextResultObject(result NextResult) ledger.Object {
	data, _ := json.Marshal(result)
	o, _ := ledger.ParseObject(data)
	return o
}
func writeNextPlan(root string, result NextResult) error {
	var b strings.Builder
	b.WriteString("# Phase 2\n\nstatus: hardened\n\n## Wave 1\n\n| id | level | owned_files | cases | lines | acceptance | depends_on | test_command |\n|---|---|---|---|---|---|---|---|\n")
	for _, p := range result.Pipeline {
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %s | %s | %s |\n", mvpCell(p.ID), p.Level, mvpCell(strings.Join(p.Owned, ", ")), p.Cases, p.Lines, mvpCell(p.Acceptance), mvpCell(strings.Join(p.DependsOn, ", ")), mvpCell(p.TestCommand))
	}
	b.WriteString("\n## Hardening debt\n\nFull L2 approvals required before phase 2 land:\n\n")
	for _, d := range result.Debt {
		fmt.Fprintf(&b, "- %s: %s\n", mvpCell(d.Source), d.ReviewBlock)
	}
	path := filepath.Join(root, result.Plan)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".next-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(b.String())
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
