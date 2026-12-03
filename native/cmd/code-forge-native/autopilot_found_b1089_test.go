package main

import (
	"io"
	"strings"
	"testing"
)

func TestB1089AutomaticFoundPersistsOnce(t *testing.T) {
	f := b950Run(t, map[string]any{})
	in := apfInput{source: "gate", title: "lint check reports an unused value", evidence: "lint.go:12 unused value", severity: apfSevNormal, fingerprint: "b1089-automatic-gate"}
	for i := 0; i < 2; i++ {
		apfAuto(io.Discard, f.home, "r-test", in)
	}
	found := b800Found(t, f)
	if len(found) != 1 || found[0]["state"] != "backlog" || found[0]["seen"] != float64(2) {
		t.Fatalf("automatic found = %v, want one backlog finding seen twice", found)
	}
	plan := b984Plan(t, f)
	if strings.Count(plan, "\n- [ ] ") != 1 || strings.Count(plan, "<!-- cf-found "+found[0]["fingerprint"].(string)+" -->") != 1 || !strings.Contains(plan, "· gate · 2026-11-19: "+in.title+" — "+in.evidence) {
		t.Fatalf("next-release plan = %q, want exactly one automatic gate finding", plan)
	}
}
