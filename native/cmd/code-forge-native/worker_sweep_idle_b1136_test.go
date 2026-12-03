package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

func TestB1136SweepWorkerIdleAgreement(t *testing.T) {
	for _, tc := range []struct {
		name    string
		policy  map[string]any
		minutes float64
	}{
		{"minutes only", map[string]any{"idle_exit_minutes": float64(3)}, 3},
		{"minutes precedence", map[string]any{"idle_exit_minutes": float64(3), "idle_exit_hours": float64(24)}, 3},
		{"minutes opt out", map[string]any{"idle_exit_minutes": float64(0), "idle_exit_hours": float64(1)}, 0},
		{"default", map[string]any{}, 15},
		{"hours only", map[string]any{"idle_exit_hours": float64(2)}, 120},
		{"hours opt out", map[string]any{"idle_exit_hours": float64(0)}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, repo := b486Repo(t, "")
			began := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			cfg := map[string]any{"worker": tc.policy}
			hash := config.Hash(cfg)
			raw, err := json.Marshal(map[string]any{"run_id": "r-idle", "status": "active", "workspace": repo, "project": "unit", "started_at": began.Format(time.RFC3339Nano), "blocks": map[string]any{"B1": map[string]any{"status": "closed"}}, "config": map[string]any{"hash": hash, "snapshots": map[string]any{hash: cfg}}})
			if err != nil {
				t.Fatal(err)
			}
			record, err := ledger.ParseObject(raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := state.SaveRun(home, record); err != nil {
				t.Fatal(err)
			}
			runner := &worker.TicketRunner{Home: home, RunID: "r-idle", RepoRoot: repo, Cfg: cfg}
			hours, err := worker.NewLaneIdle(runner).Hours()
			if err != nil || hours*60 != tc.minutes {
				t.Fatalf("worker timeout=%v hours err=%v want %v minutes", hours, err, tc.minutes)
			}
			oldNow := sweepNowMs
			t.Cleanup(func() { sweepNowMs = oldNow })
			boundary := began.Add(time.Duration(tc.minutes * float64(time.Minute)))
			samples := []time.Time{boundary.Add(-time.Millisecond), boundary, boundary.Add(time.Minute)}
			if tc.minutes == 0 {
				samples = []time.Time{began.Add(48 * time.Hour)}
			}
			for _, at := range samples {
				sweepNowMs = func() float64 { return float64(at.UnixMilli()) }
				idle, reason := sweepIdle(home, record)
				want := tc.minutes > 0 && !at.Before(boundary)
				if reason != 0 || idle != want {
					t.Errorf("sweep at %s: idle=%v reason=%v want=%v (worker timeout %v minutes)", at, idle, reason, want, tc.minutes)
				}
				code, out, stderr, handed := b486Call(t, "--json")
				var doc struct {
					Items []struct {
						PID  int    `json:"pid"`
						Kind string `json:"kind"`
					} `json:"items"`
				}
				if code != 0 || handed != nil || stderr != "" || json.Unmarshal([]byte(out), &doc) != nil {
					t.Fatalf("sweep CLI: %d %s %s %v", code, out, stderr, handed)
				}
				count := 0
				if want {
					count = 1
				}
				if len(doc.Items) != count || (count == 1 && (doc.Items[0].PID != 900040 || doc.Items[0].Kind != "worker")) {
					t.Fatalf("sweep CLI at %s: items=%s want %d idle workers", at, fmt.Sprint(doc.Items), count)
				}
			}
		})
	}
}
