package mvp

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// Module is an indivisible local delivery, ordered after all its dependencies.
type Module struct {
	Name   string   `json:"name"`
	Blocks []string `json:"blocks"`
}

type NoClockPlan struct {
	ScopeSHA string   `json:"scope_sha"`
	Modules  []Module `json:"modules"`
}

// WholePlan retains every story, including Could and Won't, without a time cut.
// A cycle between activities refuses even when individual blocks form a DAG:
// it cannot be delivered one complete activity at a time.
func WholePlan(blocks []Block, o CutOptions) (Scope, []Module, error) {
	s := Scope{Version: 1, Plan: o.Plan, PlanSHA: o.PlanSHA, DesignSHA: o.DesignSHA, Coders: o.Coders, In: []Story{}, Out: []Excluded{}, SkeletonOK: true, EstimateSource: "default"}
	if len(blocks) == 0 || o.Coders < 1 {
		return s, nil, fmt.Errorf("no-clock plan needs blocks and positive coders")
	}
	byID := map[string]Block{}
	names := []string{}
	groups := map[string][]Block{}
	for _, b := range blocks {
		if b.ID == "" || b.Lines <= 0 {
			return s, nil, fmt.Errorf("invalid block %q", b.ID)
		}
		if _, ok := byID[b.ID]; ok {
			return s, nil, fmt.Errorf("duplicate block %s", b.ID)
		}
		if b.Activity == "" {
			b.Activity = "General"
		}
		if _, ok := groups[b.Activity]; !ok {
			names = append(names, b.Activity)
		}
		groups[b.Activity] = append(groups[b.Activity], b)
		byID[b.ID] = b
	}
	modules := []Module{}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visitModule func(string) error
	visitModule = func(name string) error {
		if visiting[name] {
			return fmt.Errorf("module dependency cycle at %s", name)
		}
		if visited[name] {
			return nil
		}
		visiting[name] = true
		for _, b := range groups[name] {
			for _, dep := range b.DependsOn {
				d, ok := byID[dep]
				if !ok {
					return fmt.Errorf("missing dependency %s -> %s", b.ID, dep)
				}
				if d.Activity != name {
					if err := visitModule(d.Activity); err != nil {
						return err
					}
				}
			}
		}
		seen, active := map[string]bool{}, map[string]bool{}
		m := Module{Name: name, Blocks: []string{}}
		var visitBlock func(Block) error
		visitBlock = func(b Block) error {
			if active[b.ID] {
				return fmt.Errorf("block dependency cycle at %s", b.ID)
			}
			if seen[b.ID] {
				return nil
			}
			active[b.ID] = true
			for _, dep := range b.DependsOn {
				d := byID[dep]
				if d.Activity == name {
					if err := visitBlock(d); err != nil {
						return err
					}
				}
			}
			active[b.ID] = false
			seen[b.ID] = true
			m.Blocks = append(m.Blocks, b.ID)
			story := b.Story
			if story == "" {
				story = b.ID
			}
			s.In = append(s.In, Story{Block: b.ID, Story: story, Activity: name, Moscow: b.Moscow, EstimateMin: EstimateBlock(b.Lines, nil).Minutes, DependsOn: append([]string{}, b.DependsOn...)})
			return nil
		}
		for _, b := range groups[name] {
			if err := visitBlock(b); err != nil {
				return err
			}
		}
		visiting[name] = false
		visited[name] = true
		modules = append(modules, m)
		return nil
	}
	for _, name := range names {
		if err := visitModule(name); err != nil {
			return s, nil, err
		}
	}
	return s, modules, nil
}

func noClockObject(v any) ledger.Object {
	b, _ := json.Marshal(v)
	o, _ := ledger.ParseObject(b)
	return o
}

// NoClockApproved checks the module snapshot against signed evidence, scope and plan.
func NoClockApproved(home, run string, record ledger.Object) (Approval, NoClockPlan, error) {
	var p NoClockPlan
	a, err := Approved(home, run, record)
	if err != nil {
		return a, p, err
	}
	raw := obj(record.Get("mvp_no_clock"))
	b, _ := ledger.Stringify(raw, false)
	if json.Unmarshal(b, &p) != nil || p.ScopeSHA != a.ScopeSHA || len(p.Modules) == 0 || a.Target != "" || a.Scope.Hours != 0 {
		return a, p, fmt.Errorf("no-clock approval missing or invalid")
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return a, p, err
	}
	signed := false
	for _, r := range rows {
		if r["event"] == "mvp.approved" && r["no_clock"] == true {
			data, _ := json.Marshal(r)
			var candidate NoClockPlan
			_ = json.Unmarshal(data, &candidate)
			x, _ := json.Marshal(candidate)
			y, _ := json.Marshal(p)
			if string(x) == string(y) {
				signed = true
			}
		}
	}
	if !signed {
		return a, p, fmt.Errorf("no-clock modules have no matching signed evidence")
	}
	root := text(record.Get("workspace"))
	plan, err := os.ReadFile(filepath.Join(root, a.Scope.Plan))
	if err != nil || scopeHash(plan) != a.Scope.PlanSHA {
		return a, p, fmt.Errorf("no-clock plan sha mismatch")
	}
	return a, p, nil
}

func releasedModule(rows []map[string]any, sha, name string) bool {
	for _, r := range rows {
		if r["event"] == "mvp.released" && r["scope_sha"] == sha && r["module"] == name {
			return true
		}
	}
	return false
}
func nextModule(p NoClockPlan, rows []map[string]any) (Module, bool) {
	for _, m := range p.Modules {
		if !releasedModule(rows, p.ScopeSHA, m.Name) {
			return m, true
		}
	}
	return Module{}, false
}

// NoClockReady is the dispatch/land boundary: later modules wait for delivery,
// not merely for a predecessor's blocks to close or land.
func NoClockReady(home, run string, record ledger.Object, id string) error {
	if record.Get("mvp_no_clock") == nil {
		return nil
	}
	_, p, err := NoClockApproved(home, run, record)
	if err != nil {
		return err
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return err
	}
	m, ok := nextModule(p, rows)
	if ok {
		for _, b := range m.Blocks {
			if b == id {
				return nil
			}
		}
	}
	return fmt.Errorf("block %s waits for the current module's local release", id)
}

// NoClockRefresh publishes restart-safe progress without target/risk/overrun rows.
func NoClockRefresh(home, run string, now time.Time) error {
	return state.UpdateRun(home, run, func(record *ledger.Object) error {
		if record.Get("mvp_no_clock") == nil {
			return state.ErrUnchanged
		}
		a, p, err := NoClockApproved(home, run, *record)
		if err != nil {
			return err
		}
		rows, err := SignedRows(home, run, *record)
		if err != nil {
			return err
		}
		if _, pending := nextModule(p, rows); !pending {
			return state.ErrUnchanged
		}
		start, err := time.Parse(time.RFC3339Nano, a.StartedAt)
		if err != nil {
			return err
		}
		interval, _ := clockPolicy(*record)
		seen := map[int]bool{}
		done := 0
		landed := map[string]bool{}
		for _, r := range rows {
			if r["event"] == "mvp.report" && r["scope_sha"] == a.ScopeSHA {
				if n, ok := r["interval"].(float64); ok {
					seen[int(n)] = true
				}
			}
			id, _ := r["block"].(string)
			switch r["event"] {
			case "block.landed":
				landed[id] = true
			case "dispatch", "block.stopped":
				landed[id] = false
			}
		}
		for _, s := range a.Scope.In {
			if landed[s.Block] {
				done++
			}
		}
		for i := 1; i <= int(math.Floor(now.Sub(start).Hours()/interval)); i++ {
			if seen[i] {
				continue
			}
			row := ledger.Object{{Key: "event", Value: "mvp.report"}, {Key: "ts", Value: now.UTC().Format(time.RFC3339Nano)}, {Key: "scope_sha", Value: a.ScopeSHA}, {Key: "no_clock", Value: true}, {Key: "interval", Value: i}, {Key: "scheduled_at", Value: start.Add(time.Duration(float64(i) * interval * float64(time.Hour))).UTC().Format(time.RFC3339)}, {Key: "done", Value: done}, {Key: "total", Value: len(a.Scope.In)}}
			if _, err = state.WriteSigned(home, run, row); err != nil {
				return err
			}
		}
		return state.ErrUnchanged
	})
}

// NoClockDeliveryReady identifies a landed module awaiting its local release.
func NoClockDeliveryReady(home, run string, record ledger.Object) (Module, bool, error) {
	if record.Get("mvp_no_clock") == nil {
		return Module{}, false, nil
	}
	_, p, err := NoClockApproved(home, run, record)
	if err != nil {
		return Module{}, false, err
	}
	rows, err := SignedRows(home, run, record)
	if err != nil {
		return Module{}, false, err
	}
	m, ok := nextModule(p, rows)
	if !ok {
		return m, false, nil
	}
	landed := map[string]bool{}
	for _, r := range rows {
		id, _ := r["block"].(string)
		switch r["event"] {
		case "block.landed":
			landed[id] = true
		case "dispatch", "block.stopped":
			landed[id] = false
		}
	}
	for _, id := range m.Blocks {
		if !landed[id] {
			return m, false, nil
		}
	}
	return m, true, nil
}
