package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

func b846Start(t *testing.T, hours float64, stories []mvp.Story) (string, string) {
	t.Helper()
	home, repo, scope := b844Setup(t)
	scope.Hours, scope.In, scope.EstimateSource = hours, stories, "pace"
	data, _ := scope.JSON()
	if err := os.WriteFile(filepath.Join(repo, "scope.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if c, o, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 0 {
		t.Fatalf("approve %d %s %s", c, o, e)
	}
	return home, repo
}

func TestB846StatusTextAndJSON(t *testing.T) {
	home, _ := b846Start(t, 24, []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}, {Block: "B2", Moscow: "Could", EstimateMin: 240}})
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "closed"}}}})
		// Materialized clock state is not evidence.
		r.Set("mvp_clock", ledger.Object{{Key: "done", Value: float64(999)}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	autopilotNow = func() time.Time { return autopilotTestNow.Add(22 * time.Hour) }
	code, out, stderr := runCaptured(t, "mvp", "status", "--run", "r-design")
	eta := autopilotTestNow.Add(26 * time.Hour).UTC().Format(time.RFC3339)
	want := "At risk: yes · proposed drop: B2\nElapsed: 22 / 24 h\nBlocks: 1 / 2 In\nBurn: expected 1.83 · actual 1\nETA: " + eta + "\nEstimate source: pace\n"
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("status %d\n%s\n%s\nwant %s", code, out, stderr, want)
	}
	code, out, stderr = runCaptured(t, "mvp", "status", "--run", "r-design", "--json")
	var facts struct {
		Run      string   `json:"run"`
		Elapsed  float64  `json:"elapsed_hours"`
		Hours    float64  `json:"target_hours"`
		Done     int      `json:"done"`
		Total    int      `json:"total"`
		Expected float64  `json:"expected_done"`
		Risk     bool     `json:"at_risk"`
		Drop     []string `json:"proposed_drop"`
		ETA      string   `json:"eta"`
		Source   string   `json:"estimate_source"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &facts) != nil || facts.Run != "r-design" || facts.Elapsed != 22 || facts.Hours != 24 || facts.Done != 1 || facts.Total != 2 || facts.Expected != 22.0/12 || !facts.Risk || strings.Join(facts.Drop, ",") != "B2" || facts.ETA != eta || facts.Source != "pace" {
		t.Fatalf("json %d %s %s", code, out, stderr)
	}
}

func TestB846StatusRequiresSignedMVP(t *testing.T) {
	home, _, _ := b844Setup(t)
	// A cached approval without its signed row must not turn a run into an MVP.
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Set("mvp_approval", ledger.Object{{Key: "scope_sha", Value: "fake"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runCaptured(t, "mvp", "status", "--run", "r-design", "--json")
	if code != 1 || out != "" || stderr != "mvp status: not an MVP run\n" {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}

func TestB846StatusUsageAndOnTrack(t *testing.T) {
	b846Start(t, 24, []mvp.Story{{Block: "B1", EstimateMin: 60}})
	code, out, stderr := runCaptured(t, "mvp", "status", "--run", "r-design")
	if code != 0 || !strings.HasPrefix(out, "At risk: no\nElapsed: 0 / 24 h\n") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	for _, args := range [][]string{{}, {"--run"}, {"--run", "r-design", "--run", "r-design"}, {"--run", "r-design", "--json", "--json"}, {"--run", "r-design", "--yes"}} {
		code, _, _ := runCaptured(t, append([]string{"mvp", "status"}, args...)...)
		if code != 2 {
			t.Fatalf("args=%v exit=%d", args, code)
		}
	}
}
