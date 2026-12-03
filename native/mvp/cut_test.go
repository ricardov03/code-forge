package mvp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB843CutClosureCapsSkeleton(t *testing.T) {
	blocks := []Block{
		{ID: "B1", Story: "Login", Activity: "Access", Moscow: "Must", Lines: 200},
		{ID: "B2", Story: "Read", Activity: "Read", Moscow: "Should", Lines: 200, DependsOn: []string{"B4"}},
		{ID: "B3", Story: "Pay", Activity: "Pay", Moscow: "Must", Lines: 400},
		{ID: "B4", Story: "Store", Activity: "Data", Moscow: "Could", Lines: 80},
		{ID: "B5", Story: "Export", Activity: "Export", Moscow: "Should", Lines: 300, DependsOn: []string{"B3"}},
	}
	s, err := Cut(blocks, nil, CutOptions{Hours: 1, Coders: 2})
	if err != nil {
		t.Fatal(err)
	}
	if s.CapacityMin != 90 || s.EstimateSource != "default" {
		t.Fatalf("capacity/source: %+v", s)
	}
	included := map[string]bool{}
	total, must := 0, 0
	for _, b := range s.In {
		included[b.Block] = true
		total += b.EstimateMin
		if b.Moscow == "Must" {
			must += b.EstimateMin
		}
	}
	if !included["B1"] || !included["B2"] || !included["B4"] || included["B3"] || included["B5"] {
		t.Fatalf("cut: %+v", s)
	}
	for _, b := range s.In {
		for _, dep := range b.DependsOn {
			if !included[dep] {
				t.Fatalf("open dependency: %s", dep)
			}
		}
	}
	if must*100 > s.CapacityMin*60 || total*100 > s.CapacityMin*80 {
		t.Fatalf("caps: %+v", s)
	}
	if s.SkeletonOK || !strings.Contains(strings.Join(s.Risks, "\n"), "walking_skeleton_missing: Pay") {
		t.Fatalf("skeleton: %+v", s)
	}
	if len(s.Out) != 2 || s.Out[0].Why != "time: Must cap (60%)" || s.Out[0].Phase != 2 {
		t.Fatalf("out: %+v", s.Out)
	}
}
func TestB843ScopeStable(t *testing.T) {
	blocks := []Block{{ID: "B1", Story: "Read", Activity: "Browse", Moscow: "Should", Lines: 80}}
	s, err := Cut(blocks, nil, CutOptions{Plan: "plans/demo.md", PlanSHA: "abc", DesignSHA: "def", Hours: 24, Coders: 4})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.JSON()
	if err != nil || len(first) == 0 {
		t.Fatalf("JSON: %v %s", err, first)
	}
	var decoded Scope
	if err = json.Unmarshal(first, &decoded); err != nil || decoded.Version != 1 {
		t.Fatalf("contract JSON: %v %s", err, first)
	}
	for i := 0; i < 3; i++ {
		again, err := Cut(blocks, nil, CutOptions{Plan: "plans/demo.md", PlanSHA: "abc", DesignSHA: "def", Hours: 24, Coders: 4})
		if err != nil {
			t.Fatal(err)
		}
		data, err := again.JSON()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, data) {
			t.Fatal("unstable JSON")
		}
	}
	if !s.SkeletonOK || s.Version != 1 || len(s.In) != 1 || len(s.Out) != 0 || s.In[0].DependsOn == nil {
		t.Fatalf("contract: %+v", s)
	}
	out := filepath.Join(t.TempDir(), "mvp-scope.md")
	if err = WriteScope(out, s); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(strings.TrimSuffix(out, ".md") + ".json")
	if err != nil || !bytes.Equal(data, first) {
		t.Fatalf("JSON artifact: %v %s", err, data)
	}
	md, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(md), "0.75 utilisation") || !strings.Contains(string(md), "Serial land queue") || !strings.Contains(string(md), "## Out") {
		t.Fatalf("Markdown: %v %s", err, md)
	}
	// Large coder pools still have a single land queue.
	if s.CapacityMin != 2304 {
		t.Fatalf("serial cap: %d", s.CapacityMin)
	}
}
func TestB843InvalidGraphsAndWonT(t *testing.T) {
	for _, blocks := range [][]Block{
		{{ID: "B1", Lines: 80, DependsOn: []string{"missing"}}},
		{{ID: "B1", Lines: 80, DependsOn: []string{"B2"}}, {ID: "B2", Lines: 80, DependsOn: []string{"B1"}}},
		{{ID: "B1", Lines: 80}, {ID: "B1", Lines: 80}},
	} {
		if _, err := Cut(blocks, nil, CutOptions{Hours: 24, Coders: 4}); err == nil {
			t.Fatalf("accepted bad graph: %+v", blocks)
		}
	}
	s, err := Cut([]Block{{ID: "B1", Lines: 80, Moscow: "Must", DependsOn: []string{"B2"}}, {ID: "B2", Lines: 80, Moscow: "Won't"}}, nil, CutOptions{Hours: 24, Coders: 4})
	if err != nil || len(s.In) != 0 || len(s.Out) != 2 || !strings.Contains(s.Out[0].Why, "dependency") {
		t.Fatalf("Won't dependency: %+v %v", s, err)
	}
}
