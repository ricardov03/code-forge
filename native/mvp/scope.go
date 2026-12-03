package mvp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Scope is the versioned machine contract consumed by the later MVP commands.
type Scope struct {
	Version        int        `json:"version"`
	Plan           string     `json:"plan"`
	PlanSHA        string     `json:"plan_sha"`
	DesignSHA      string     `json:"design_sha"`
	Hours          float64    `json:"hours"`
	Coders         int        `json:"coders"`
	EstimateSource string     `json:"estimate_source"`
	CapacityMin    int        `json:"capacity_min"`
	In             []Story    `json:"in"`
	Out            []Excluded `json:"out"`
	Risks          []string   `json:"risks"`
	SkeletonOK     bool       `json:"skeleton_ok"`
}
type Story struct {
	Block       string   `json:"block"`
	Story       string   `json:"story"`
	Activity    string   `json:"activity"`
	Moscow      string   `json:"moscow"`
	EstimateMin int      `json:"estimate_min"`
	DependsOn   []string `json:"depends_on"`
}
type Excluded struct {
	Block string `json:"block"`
	Story string `json:"story"`
	Why   string `json:"why"`
	Phase int    `json:"phase"`
}

func (s Scope) JSON() ([]byte, error) {
	b, err := json.MarshalIndent(s, "", "  ")
	return append(b, '\n'), err
}
func mvpCell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ").Replace(s)
}
func (s Scope) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# MVP scope\n\nPlan: %s\nPlan SHA: %s\nDesign SHA: %s\nHours: %g · Coders: %d · Estimate source: %s\n\n## In\n\n| Block | Story | Activity | MoSCoW | Estimate min | Depends on |\n|---|---|---|---|---|---|\n", mvpCell(s.Plan), s.PlanSHA, s.DesignSHA, s.Hours, s.Coders, s.EstimateSource)
	must, total := 0, 0
	for _, v := range s.In {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %s |\n", mvpCell(v.Block), mvpCell(v.Story), mvpCell(v.Activity), v.Moscow, v.EstimateMin, mvpCell(strings.Join(v.DependsOn, ", ")))
		total += v.EstimateMin
		if v.Moscow == "Must" {
			must += v.EstimateMin
		}
	}
	b.WriteString("\n## Out\n\n| Block | Story | Why | Phase |\n|---|---|---|---|\n")
	for _, v := range s.Out {
		fmt.Fprintf(&b, "| %s | %s | %s | %d |\n", mvpCell(v.Block), mvpCell(v.Story), mvpCell(v.Why), v.Phase)
	}
	fmt.Fprintf(&b, "\nCapacity = min(hours × 60 × coders × 0.75 utilisation, hours × 60 / 5 × mean block estimate) = %d min. Serial land queue: one block / 5 min. Must %d ≤ 60%%; total In %d ≤ 80%%; remaining capacity is buffer.\n\nWalking skeleton: %t\n\n## Risks\n\n", s.CapacityMin, must, total, s.SkeletonOK)
	if len(s.Risks) == 0 {
		b.WriteString("- None identified.\n")
	}
	for _, r := range s.Risks {
		fmt.Fprintf(&b, "- %s\n", r)
	}
	return b.String()
}

// WriteScope publishes same-stem Markdown and JSON, without timestamps or paths
// from the host environment. Each file is replaced by rename from a sibling temp.
func WriteScope(out string, s Scope) error {
	if filepath.Ext(out) != ".md" {
		return fmt.Errorf("mvp_output: --out must end in .md")
	}
	data, err := s.JSON()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	paths := []string{out, strings.TrimSuffix(out, ".md") + ".json"}
	bodies := [][]byte{[]byte(s.Markdown()), data}
	temps := []string{}
	defer func() {
		for _, p := range temps {
			_ = os.Remove(p)
		}
	}()
	for i, p := range paths {
		if st, e := os.Lstat(p); e == nil && !st.Mode().IsRegular() {
			return fmt.Errorf("mvp_output: %s is not a regular file", p)
		} else if e != nil && !os.IsNotExist(e) {
			return e
		}
		f, e := os.CreateTemp(filepath.Dir(p), ".mvp-scope-*")
		if e != nil {
			return e
		}
		temps = append(temps, f.Name())
		_, e = f.Write(bodies[i])
		ce := f.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if e = os.Chmod(f.Name(), 0644); e != nil {
			return e
		}
	}
	for i, p := range paths {
		if err = os.Rename(temps[i], p); err != nil {
			return err
		}
	}
	return nil
}
