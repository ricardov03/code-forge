package mvp

import (
	"fmt"
	"math"
	"strings"
)

type Block struct {
	ID, Story, Activity, Moscow string
	Lines                       int
	DependsOn                   []string
}
type CutOptions struct {
	Plan, PlanSHA, DesignSHA string
	Hours                    float64
	Coders                   int
}

// Cut ranks Must before Should in plan order; Could/Won't are deferred unless
// a selected story needs a Could dependency. Every attempted addition is closed
// over dependencies and admitted as a whole, including the Must effort cap.
func Cut(blocks []Block, samples []Sample, o CutOptions) (Scope, error) {
	s := Scope{Version: 1, Plan: o.Plan, PlanSHA: o.PlanSHA, DesignSHA: o.DesignSHA, Hours: o.Hours, Coders: o.Coders, In: []Story{}, Out: []Excluded{}, Risks: []string{}, SkeletonOK: true}
	if o.Hours <= 0 || math.IsNaN(o.Hours) || math.IsInf(o.Hours, 0) || o.Hours > 8760 || o.Coders < 1 || o.Coders > 1024 {
		return s, fmt.Errorf("mvp_capacity: hours must be finite in (0,8760], coders in [1,1024]")
	}
	if len(blocks) == 0 {
		return s, fmt.Errorf("mvp_plan: no blocks")
	}
	byID := map[string]int{}
	stories := make([]Story, len(blocks))
	sum := 0
	for i, b := range blocks {
		if b.ID == "" {
			return s, fmt.Errorf("mvp_plan: empty block id")
		}
		if _, ok := byID[b.ID]; ok {
			return s, fmt.Errorf("mvp_plan: duplicate block %s", b.ID)
		}
		byID[b.ID] = i
		priority := strings.ToLower(strings.TrimSpace(b.Moscow))
		switch priority {
		case "", "should":
			priority = "Should"
		case "must":
			priority = "Must"
		case "could":
			priority = "Could"
		case "won't", "wont":
			priority = "Won't"
		default:
			return s, fmt.Errorf("mvp_plan: invalid MoSCoW %q", b.Moscow)
		}
		if b.Lines <= 0 {
			return s, fmt.Errorf("mvp_plan: %s needs positive forecast lines", b.ID)
		}
		e := EstimateBlock(b.Lines, samples)
		s.EstimateSource = e.Source
		sum += e.Minutes
		story, activity := b.Story, b.Activity
		if story == "" {
			story = b.ID
		}
		if activity == "" {
			activity = "General"
		}
		stories[i] = Story{b.ID, story, activity, priority, e.Minutes, append([]string{}, b.DependsOn...)}
	}
	// Validate the entire graph, including deferred stories, before proposing a cut.
	state := make([]int, len(blocks))
	var visit func(int) error
	visit = func(i int) error {
		if state[i] == 1 {
			return fmt.Errorf("mvp_dependency_cycle: %s", blocks[i].ID)
		}
		if state[i] == 2 {
			return nil
		}
		state[i] = 1
		for _, id := range blocks[i].DependsOn {
			j, ok := byID[id]
			if !ok {
				return fmt.Errorf("mvp_dependency_missing: %s -> %s", blocks[i].ID, id)
			}
			if err := visit(j); err != nil {
				return err
			}
		}
		state[i] = 2
		return nil
	}
	for i := range blocks {
		if err := visit(i); err != nil {
			return s, err
		}
	}
	s.CapacityMin = int(math.Floor(math.Min(o.Hours*60*float64(o.Coders)*0.75, o.Hours*60*float64(sum)/float64(len(blocks))/5)))
	selected := map[int]bool{}
	reasons := map[int]string{}
	total, must := 0, 0
	for _, priority := range []string{"Must", "Should"} {
		for i, story := range stories {
			if story.Moscow != priority || selected[i] {
				continue
			}
			addition := map[int]bool{}
			blocked := false
			var gather func(int)
			gather = func(j int) {
				if selected[j] || addition[j] {
					return
				}
				addition[j] = true
				if stories[j].Moscow == "Won't" {
					blocked = true
				}
				for _, id := range stories[j].DependsOn {
					gather(byID[id])
				}
			}
			gather(i)
			cost, mcost := 0, 0
			for j := range addition {
				cost += stories[j].EstimateMin
				if stories[j].Moscow == "Must" {
					mcost += stories[j].EstimateMin
				}
			}
			why := ""
			switch {
			case blocked:
				why = "dependency: Won't story"
			case (must+mcost)*100 > s.CapacityMin*60:
				why = "time: Must cap (60%)"
			case (total+cost)*100 > s.CapacityMin*80:
				why = "time: In cap (80%)"
			}
			if why != "" {
				reasons[i] = why
				continue
			}
			for j := range addition {
				selected[j] = true
			}
			total += cost
			must += mcost
		}
	}
	activities := []string{}
	seen := map[string]bool{}
	covered := map[string]bool{}
	for i, story := range stories {
		if !seen[story.Activity] {
			seen[story.Activity] = true
			activities = append(activities, story.Activity)
		}
		if selected[i] {
			s.In = append(s.In, story)
			covered[story.Activity] = true
			continue
		}
		why := reasons[i]
		if why == "" {
			why = "low priority: reserved buffer"
		}
		s.Out = append(s.Out, Excluded{story.Block, story.Story, why, 2})
		if story.Moscow == "Must" {
			s.Risks = append(s.Risks, "must_out: "+story.Block+" ("+why+")")
		}
	}
	if s.EstimateSource == "default" {
		s.Risks = append(s.Risks, "unknown_estimates: fewer than five usable closed project blocks")
	}
	for _, a := range activities {
		if !covered[a] {
			s.SkeletonOK = false
			s.Risks = append(s.Risks, "walking_skeleton_missing: "+a)
		}
	}
	return s, nil
}
