package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

func b844Setup(t *testing.T) (string, string, mvp.Scope) {
	t.Helper()
	home, repo := b1066Project(t)
	b1066Terminal(t, true, func(string) (humanask.Result, error) { return humanask.Confirmed, nil })
	if c, o, e := runCaptured(t, "design", "approve", "login@v1", "settings@v1"); c != 0 {
		t.Fatalf("design %d %s %s", c, o, e)
	}
	plan := "# Full plan\n| status | hardened |\n"
	writeHomeFile(t, repo, "plan.md", plan)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(plan)))
	for _, skill := range []string{"plan", "harden"} {
		_, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "outcome.recorded"}, {Key: "skill", Value: skill}, {Key: "status", Value: "approved"}, {Key: "step", Value: hash}})
		if err != nil {
			t.Fatal(err)
		}
	}
	writeHomeFile(t, repo, "docs/architecture.md", "## Backend\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A1 | backend | Go | 2026-12-02 | accepted | simple | no |\n## Commands\n- go test\n")
	scope := mvp.Scope{Version: 1, Plan: "plan.md", PlanSHA: hash, DesignSHA: design.Check(filepath.Join(repo, "design")).InputHash, Hours: 24, Coders: 1, In: []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}}, SkeletonOK: true}
	data, _ := scope.JSON()
	writeHomeFile(t, repo, "scope.json", string(data))
	old := autopilotNow
	autopilotNow = func() time.Time { return autopilotTestNow }
	t.Cleanup(func() { autopilotNow = old })
	return home, repo, scope
}
func b844Rows(t *testing.T, home, event string) []map[string]any {
	t.Helper()
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), "repo")
	if err != nil {
		t.Fatal(err)
	}
	out := []map[string]any{}
	for _, v := range rows {
		r, ok := v.(map[string]any)
		if !ok || r["event"] != event {
			continue
		}
		verified, e := sign.VerifyRow(r, []byte(strings.Repeat("k", 32)))
		if e != nil || !verified.OK {
			t.Fatalf("unsigned %v %v", r, e)
		}
		out = append(out, r)
	}
	return out
}
func TestB844ApproveClockAndBoundaries(t *testing.T) {
	for _, mode := range []string{"approve", "non-terminal", "architecture", "design", "plan", "harden", "grant", "cancel", "stale-plan", "stale-design"} {
		t.Run(mode, func(t *testing.T) {
			home, repo, _ := b844Setup(t)
			want := ""
			switch mode {
			case "non-terminal":
				autopilotIsTTY = func() bool { return false }
				want = "terminal"
			case "architecture":
				if e := os.Remove(filepath.Join(repo, "docs/architecture.md")); e != nil {
					t.Fatal(e)
				}
				want = "architecture:"
			case "design":
				if e := os.Remove(filepath.Join(repo, "design/outcome.json")); e != nil {
					t.Fatal(e)
				}
				want = "design approval missing or stale"
			case "plan", "harden":
				data, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
				lines := []string{}
				for _, l := range strings.Split(string(data), "\n") {
					var r map[string]any
					_ = json.Unmarshal([]byte(l), &r)
					if r["skill"] != mode {
						lines = append(lines, l)
					}
				}
				writeHomeFile(t, home, ".code-forge/ledger/repo.jsonl", strings.Join(lines, "\n"))
				want = mode + " approval missing"
			case "grant":
				b1066Grant(t, home)
				want = "mvp:approve"
			case "cancel":
				autopilotConfirmPiped = func(string) (humanask.Result, error) { return humanask.Cancelled, nil }
				want = "cancelled"
			case "stale-plan":
				writeHomeFile(t, repo, "plan.md", "changed")
				want = "plan sha mismatch"
			case "stale-design":
				writeHomeFile(t, repo, "design/screens/login/v1.html", "changed")
				want = "design approval missing or stale"
			}
			c, o, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json")
			rows := b844Rows(t, home, "mvp.approved")
			if want != "" {
				if c != 1 || !strings.Contains(o+e, want) || len(rows) != 0 {
					t.Fatalf("%d %s %s rows=%v want %s", c, o, e, rows, want)
				}
				return
			}
			if c != 0 || len(rows) != 1 {
				t.Fatalf("approve %d %s %s rows=%v", c, o, e, rows)
			}
			data, _ := os.ReadFile(filepath.Join(repo, "scope.json"))
			r := rows[0]
			if r["scope_sha"] != fmt.Sprintf("%x", sha256.Sum256(data)) || r["started_at"] != autopilotStamp(autopilotTestNow) || r["target"] != autopilotStamp(autopilotTestNow.Add(24*time.Hour)) {
				t.Fatalf("clock row %v", r)
			}
			if c, _, _ := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 1 || len(b844Rows(t, home, "mvp.approved")) != 1 {
				t.Fatal("approval reset the clock")
			}
			if err := state.UpdateRun(home, "r-design", func(record *ledger.Object) error { record.Delete("mvp_approval"); return nil }); err != nil {
				t.Fatal(err)
			}
			if c, _, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 1 || !strings.Contains(e, "clock cannot be reset") || len(b844Rows(t, home, "mvp.approved")) != 1 {
				t.Fatalf("lost snapshot reset clock: %d %s", c, e)
			}
		})
	}
}
func TestB844AutopilotScopeBoundary(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(fmt.Sprint(edited), func(t *testing.T) {
			home, repo, _ := b844Setup(t)
			if c, o, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 0 {
				t.Fatalf("approve %d %s %s", c, o, e)
			}
			if edited {
				f, e := os.OpenFile(filepath.Join(repo, "scope.json"), os.O_APPEND|os.O_WRONLY, 0600)
				if e != nil {
					t.Fatal(e)
				}
				_, _ = f.WriteString("\n")
				_ = f.Close()
			}
			c, o, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--mvp", "--until-done", "--delegate", "L2", "--allow", "close:routine", "--yes")
			rows := b844Rows(t, home, "autopilot.grant")
			if edited {
				if c != 1 || !strings.Contains(e, "sha mismatch") || len(rows) != 0 {
					t.Fatalf("edited %d %s %s rows %v", c, o, e, rows)
				}
			} else if c != 0 || len(rows) != 1 {
				t.Fatalf("valid %d %s %s", c, o, e)
			}
		})
	}
}
func TestB844DelegateCannotApprove(t *testing.T) {
	b844Setup(t)
	c, _, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--until-done", "--delegate", "L2", "--allow", "mvp:approve", "--yes")
	if c != 2 || !strings.Contains(e, "fixed deny list") {
		t.Fatalf("%d %s", c, e)
	}
}
