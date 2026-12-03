package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/canon"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

func b850Setup(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	home, repo, _ := b844Setup(t)
	plan := "| id | owned_files | lines | acceptance | activity | depends_on | page | moscow |\n|---|---|---|---|---|---|---|---|\n| B3 | browse.go | 80 | works | Browse | B2 | login | Won't |\n| B1 | core.go | 80 | works | Core | — | login | Must |\n| B2 | account.go | 80 | works | Account | B1 | settings | Could |\n"
	writeHomeFile(t, repo, "plan.md", plan)
	sha := fmt.Sprintf("%x", sha256.Sum256([]byte(plan)))
	for _, skill := range []string{"plan", "harden"} {
		if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "outcome.recorded"}, {Key: "skill", Value: skill}, {Key: "status", Value: "approved"}, {Key: "step", Value: sha}}); err != nil {
			t.Fatal(err)
		}
	}
	cfg := ledger.Object{{Key: "mvp", Value: ledger.Object{{Key: "run_check", Value: ledger.Object{{Key: "command", Value: "test -f CHANGELOG.md"}, {Key: "timeout", Value: "1s"}}}}}, {Key: "gates", Value: ledger.Object{{Key: "test", Value: []any{"sh", "-c", "true"}}}}}
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Set("config", ledger.Object{{Key: "hash", Value: "test"}, {Key: "snapshots", Value: ledger.Object{{Key: "test", Value: cfg}}}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return home, repo
}
func b850Start(t *testing.T) (string, string) {
	t.Helper()
	home, repo := b850Setup(t)
	if c, o, e := runCaptured(t, "mvp", "start", "--no-clock", "--plan", "plan.md", "--run", "r-design"); c != 0 {
		t.Fatalf("no-clock start: %d %s %s", c, o, e)
	}
	return home, repo
}
func b850Record(t *testing.T, home string) ledger.Object {
	t.Helper()
	r, e := state.ReadRun(home, "r-design")
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestB850WholePlanOrder(t *testing.T) {
	home, _ := b850Start(t)
	r := b850Record(t, home)
	a, p, err := mvp.NoClockApproved(home, "r-design", r)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Modules) != 3 || p.Modules[0].Name != "Core" || p.Modules[1].Name != "Account" || p.Modules[2].Name != "Browse" {
		t.Fatalf("module dependency order: %+v", p.Modules)
	}
	ids := []string{}
	for _, s := range a.Scope.In {
		ids = append(ids, s.Block)
	}
	if strings.Join(ids, ",") != "B1,B2,B3" || len(a.Scope.Out) != 0 || a.Target != "" || a.Scope.Hours != 0 {
		t.Fatalf("whole scope: %+v", a)
	}
	grant, _ := r.Get("autopilot").(ledger.Object)
	if grant.Get("status") != "active" || grant.Get("until") != nil || grant.Get("until_done") != true || strings.Join(autopilotStrings(grant.Get("planned_blocks")), ",") != "B1,B2,B3" {
		t.Fatalf("whole-plan grant: %v", grant)
	}
	if err = mvp.NoClockReady(home, "r-design", r, "B1"); err != nil {
		t.Fatal(err)
	}
	if err = mvp.NoClockReady(home, "r-design", r, "B2"); err == nil {
		t.Fatal("later module can dispatch before first release")
	}
}

func TestB850StartBoundaries(t *testing.T) {
	for _, mode := range []string{"tty", "cancel", "grant", "harden", "architecture", "design", "changed", "disconnected"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b850Setup(t)
			want := ""
			switch mode {
			case "tty":
				autopilotIsTTY = func() bool { return false }
				want = "terminal"
			case "cancel":
				autopilotConfirmPiped = func(string) (humanask.Result, error) { return humanask.Cancelled, nil }
				want = "cancelled"
			case "grant":
				b1066Grant(t, home)
				want = "owner-only"
			case "harden":
				data, _ := os.ReadFile(filepath.Join(repo, "plan.md"))
				sha := fmt.Sprintf("%x", sha256.Sum256(data))
				_, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "outcome.recorded"}, {Key: "skill", Value: "harden"}, {Key: "step", Value: sha}, {Key: "status", Value: "rejected"}})
				if err != nil {
					t.Fatal(err)
				}
				want = "harden approval"
			case "architecture":
				if err := os.Remove(filepath.Join(repo, "docs/architecture.md")); err != nil {
					t.Fatal(err)
				}
				want = "architecture"
			case "design":
				writeHomeFile(t, repo, "design/screens/login/v1.html", "changed")
				want = "design"
			case "changed":
				autopilotConfirmPiped = func(string) (humanask.Result, error) {
					writeHomeFile(t, repo, "plan.md", "changed")
					return humanask.Confirmed, nil
				}
				want = "plan sha"
			case "disconnected":
				autopilotConfirmPiped = func(string) (humanask.Result, error) {
					autopilotIsTTY = func() bool { return false }
					return humanask.Confirmed, nil
				}
				want = "disconnected"
			}
			c, o, e := runCaptured(t, "mvp", "start", "--no-clock", "--plan", "plan.md", "--run", "r-design")
			if c != 1 || !strings.Contains(o+e, want) || len(b844Rows(t, home, "mvp.approved")) != 0 || b850Record(t, home).Get("mvp_no_clock") != nil {
				t.Fatalf("%s: %d %s %s", mode, c, o, e)
			}
		})
	}
}

func TestB850ApprovalRecovery(t *testing.T) {
	home, _ := b850Start(t)
	first := b844Rows(t, home, "mvp.approved")[0]
	// Simulate signing succeeding but the run snapshot save being interrupted.
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Delete("mvp_approval")
		r.Delete("mvp_no_clock")
		r.Delete("autopilot")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	autopilotNow = func() time.Time { return autopilotTestNow.Add(time.Hour) }
	if c, o, e := runCaptured(t, "mvp", "start", "--no-clock", "--plan", "plan.md", "--run", "r-design"); c != 0 {
		t.Fatalf("recover approval: %d %s %s", c, o, e)
	}
	rows := b844Rows(t, home, "mvp.approved")
	a, _, err := mvp.NoClockApproved(home, "r-design", b850Record(t, home))
	if err != nil || len(rows) != 1 || a.StartedAt != first["started_at"] {
		t.Fatalf("approval recovery changed signed start: %+v %v rows=%v", a, err, rows)
	}
}

func TestB850DependencyRefusals(t *testing.T) {
	for i, blocks := range [][]mvp.Block{
		{{ID: "B1", Activity: "A", Lines: 80, DependsOn: []string{"missing"}}},
		{{ID: "B1", Activity: "A", Lines: 80, DependsOn: []string{"B2"}}, {ID: "B2", Activity: "A", Lines: 80, DependsOn: []string{"B1"}}},
		{{ID: "B1", Activity: "A", Lines: 80}, {ID: "B2", Activity: "B", Lines: 80, DependsOn: []string{"B1"}}, {ID: "B3", Activity: "A", Lines: 80, DependsOn: []string{"B2"}}},
		{{ID: "B1", Activity: "A", Lines: 80}, {ID: "B1", Activity: "A", Lines: 80}},
	} {
		want := []string{"missing dependency", "block dependency cycle", "module dependency cycle", "duplicate block"}[i]
		if _, _, err := mvp.WholePlan(blocks, mvp.CutOptions{Coders: 1}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("invalid dependency graph %+v: got %v, want %s", blocks, err, want)
		}
	}
}

func TestB850ReportsWithoutTarget(t *testing.T) {
	home, _ := b850Start(t)
	now := autopilotTestNow.Add(12 * time.Hour)
	for i := 0; i < 2; i++ {
		if _, err := mvp.RefreshClock(home, "r-design", now); err != nil {
			t.Fatal(err)
		}
	}
	reports := b844Rows(t, home, "mvp.report")
	if len(reports) != 3 {
		t.Fatalf("want three four-hour reports after restart, got %v", reports)
	}
	for i, r := range reports {
		if r["interval"] != float64(i+1) || r["no_clock"] != true || r["target"] != nil || r["total"] != float64(3) {
			t.Fatalf("report %d: %v", i, r)
		}
	}
	for _, event := range []string{"mvp.at_risk", "mvp.overrun"} {
		if rows := b844Rows(t, home, event); len(rows) != 0 {
			t.Fatalf("no-clock wrote %s: %v", event, rows)
		}
	}
}

func TestB850LifecycleBoundaries(t *testing.T) {
	for _, verb := range []string{"open", "land", "batch-land"} {
		t.Run(verb, func(t *testing.T) {
			home, _ := b850Start(t)
			args := []string{"block", "land", "B2", "--run", "r-design", "--report", "unused", "--transcript", "unused"}
			if verb == "open" {
				args = []string{"block", "open", "B2", "--run", "r-design", "--level", "L2", "--owned", "account.go", "--acceptance", "unused"}
			} else if verb == "batch-land" {
				args = []string{"block", "land", "B1", "B2", "--run", "r-design"}
			}
			code, out, stderr := runCaptured(t, args...)
			if code != 1 || !strings.Contains(out+stderr, "block B2 waits for the current module's local release") {
				t.Fatalf("%s must enforce module delivery: %d %s %s", verb, code, out, stderr)
			}
			if len(blockObject(b850Record(t, home).Get("blocks"))) != 0 || len(b844Rows(t, home, "block.landed")) != 0 || len(b844Rows(t, home, "mvp.released")) != 0 {
				t.Fatal("refused dispatch/land changed blocks or delivery")
			}
		})
	}
}

func TestB850GrantWaitsForDelivery(t *testing.T) {
	home, _ := b850Start(t)
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		blocks := ledger.Object{}
		for _, id := range []string{"B1", "B2", "B3"} {
			blocks.Set(id, ledger.Object{{Key: "status", Value: "closed"}})
		}
		r.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := b850Record(t, home)
	grant := blockObject(r.Get("autopilot"))
	if autopilot.RunDone(r, grant) {
		t.Fatal("closed blocks expired no-clock grant before module delivery")
	}
	if result, err := autopilot.CheckExpiry(home, "r-design", autopilotTestNow.Add(24*time.Hour)); err != nil || result.State != "active" || result.ExpiredNow || len(b844Rows(t, home, "autopilot.expire")) != 0 {
		t.Fatalf("grant must remain active until delivery: %+v %v", result, err)
	}
	r.Set("mvp_no_clock_done", true)
	if !autopilot.RunDone(r, grant) {
		t.Fatal("final module delivery did not complete no-clock run")
	}
}

func TestB850LandContinuesDelivery(t *testing.T) {
	for _, mode := range []string{"success", "gate-failed", "config-drift"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b850Start(t)
			command := "true"
			if mode != "success" {
				command = "false"
			}
			writeHomeFile(t, repo, ".code-forge.yml", "project:\n  slug: repo\ngates:\n  test: [sh, -c, '"+command+"']\n")
			b850GitSetup(t, repo)
			// A failed current-module land must not run delivery.
			if c, o, e := runCaptured(t, "block", "land", "B1", "--run", "r-design", "--report", "unused", "--transcript", "unused"); c != 1 || !strings.Contains(o+e, "unknown block") || len(b844Rows(t, home, "mvp.released")) != 0 {
				t.Fatalf("failed land attempted delivery: %d %s %s", c, o, e)
			}
			// Recover a completed land through the normal closed-block retry path.
			b850Land(t, home, repo, "B1")
			tip := b848Git(t, repo, "rev-parse", "HEAD")
			branch := b848Git(t, repo, "symbolic-ref", "--short", "HEAD")
			entry := ledger.Object{{Key: "status", Value: "closed"}, {Key: "owned_files", Value: []any{"B1.txt"}}, {Key: "base_branch", Value: branch}, {Key: "worktree", Value: ledger.Object{{Key: "path", Value: repo}, {Key: "branch", Value: branch}, {Key: "base_sha", Value: tip}}}}
			if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
				r.Set("blocks", ledger.Object{{Key: "B1", Value: entry}})
				r.Set("orphans", []any{})
				cfg := blockObject(blockObject(r.Get("config")).Get("snapshots")).Get("test")
				if mode == "gate-failed" {
					object := blockObject(cfg)
					object.Set("gates", ledger.Object{{Key: "test", Value: []any{"sh", "-c", "false"}}})
					cfg = object
				}
				data, err := canon.Marshal(cfg)
				if err != nil {
					return err
				}
				hash := fmt.Sprintf("%x", sha256.Sum256(data))
				r.Set("config", ledger.Object{{Key: "hash", Value: hash}, {Key: "snapshots", Value: ledger.Object{{Key: hash, Value: cfg}}}})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			writeHomeFile(t, home, ".code-forge/runs/r-design/blocks/B1.done.json", fmt.Sprintf(`{"status":"closed","commit":%q}`, tip))
			c, o, e := runCaptured(t, "block", "land", "B1", "--run", "r-design", "--report", "unused", "--transcript", "unused")
			if mode != "success" {
				want := `"allOk":false`
				if mode == "config-drift" {
					want = "workspace gates differ"
				}
				if c != 1 || !strings.Contains(o+e, want) || len(b844Rows(t, home, "mvp.released")) != 0 || len(b844Rows(t, home, "gate.done")) != 0 || b848Git(t, repo, "tag", "--list") != "" {
					t.Fatalf("unsafe delivery: %d %s %s", c, o, e)
				}
				return
			}
			if c != 0 {
				t.Fatalf("land continuation: %d %s %s", c, o, e)
			}
			rows := b844Rows(t, home, "mvp.released")
			if len(rows) != 1 || rows[0]["module"] != "Core" || rows[0]["tag"] != "mvp-1.0.0-module-1" {
				t.Fatalf("land did not release exactly the completed module: %v", rows)
			}
			if len(b844Rows(t, home, "gate.done")) != 1 {
				t.Fatal("land continuation did not run the module's full gate")
			}
			if err := mvp.NoClockReady(home, "r-design", b850Record(t, home), "B2"); err != nil {
				t.Fatalf("land delivery did not unlock the next module: %v", err)
			}
		})
	}
}

func b850Green(t *testing.T, home, repo string) {
	t.Helper()
	configured := map[string]any{"test": []any{"sh", "-c", "true"}}
	p, _ := gates.Resolve(repo, configured)
	stamp := gatesFullStamp(gates.TreeStamp(repo), p, configured, nil)
	if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "scope", Value: "full"}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}, {Key: "full_stamp", Value: stamp}}}}}); err != nil {
		t.Fatal(err)
	}
}
func b850GitSetup(t *testing.T, repo string) {
	t.Helper()
	b848Git(t, repo, "init", "-q", "--initial-branch=fixture")
	b848Git(t, repo, "config", "user.name", "Fixture")
	b848Git(t, repo, "config", "user.email", "fixture@example.invalid")
	writeHomeFile(t, repo, ".gitignore", ".code-forge/\n")
	writeHomeFile(t, repo, "CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n\n- Pending.\n")
	b848Git(t, repo, "add", ".")
	b848Git(t, repo, "commit", "-qm", "plan approved")
}
func b850Land(t *testing.T, home, repo, id string) {
	t.Helper()
	writeHomeFile(t, repo, id+".txt", "working")
	b848Git(t, repo, "add", id+".txt")
	b848Git(t, repo, "commit", "-qm", id+": working module")
	if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "block.landed"}, {Key: "block", Value: id}, {Key: "main", Value: b848Git(t, repo, "rev-parse", "HEAD")}}); err != nil {
		t.Fatal(err)
	}
}
func TestB850ModuleReleaseAndGrantEnd(t *testing.T) {
	home, repo := b850Start(t)
	b850GitSetup(t, repo)
	for i, id := range []string{"B1", "B2", "B3"} {
		if err := mvp.NoClockReady(home, "r-design", b850Record(t, home), id); err != nil {
			t.Fatal(err)
		}
		b850Land(t, home, repo, id)
		module, ready, err := mvp.NoClockDeliveryReady(home, "r-design", b850Record(t, home))
		if err != nil || !ready || len(module.Blocks) != 1 || module.Blocks[0] != id {
			t.Fatalf("landed module readiness: %+v ready=%t err=%v", module, ready, err)
		}
		// Landing alone cannot unlock a later module.
		if i < 2 {
			next := fmt.Sprintf("B%d", i+2)
			if err := mvp.NoClockReady(home, "r-design", b850Record(t, home), next); err == nil {
				t.Fatalf("%s unlocked before %s release", next, id)
			}
		}
		grant, _ := b850Record(t, home).Get("autopilot").(ledger.Object)
		if grant.Get("status") != "active" {
			t.Fatalf("grant ended before module %d release: %v", i+1, grant)
		}
		b850Green(t, home, repo)
		if c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design", "--json"); c != 0 {
			t.Fatalf("module %d release: %d %s %s", i+1, c, o, e)
		}
		rows := b844Rows(t, home, "mvp.released")
		if len(rows) != i+1 {
			t.Fatalf("module %d release count: %v", i+1, rows)
		}
		wantName := []string{"Core", "Account", "Browse"}[i]
		if rows[i]["module"] != wantName || rows[i]["tag"] != fmt.Sprintf("mvp-1.0.0-module-%d", i+1) {
			t.Fatalf("release %d: %v", i+1, rows[i])
		}
	}
	r := b850Record(t, home)
	grant, _ := r.Get("autopilot").(ledger.Object)
	if grant.Get("status") != "expired" || r.Get("mvp_no_clock_done") != true || len(b844Rows(t, home, "autopilot.expire")) != 1 {
		t.Fatalf("grant not ended at last delivery: %v", grant)
	}
	if c, _, _ := runCaptured(t, "mvp", "release", "--run", "r-design"); c != 1 || len(b844Rows(t, home, "mvp.released")) != 3 {
		t.Fatal("repeated delivery wrote duplicate evidence")
	}
	if err := mvp.NoClockRefresh(home, "r-design", autopilotTestNow.Add(20*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(b844Rows(t, home, "mvp.report")) != 0 {
		t.Fatal("reports continued after final delivery")
	}
}
func TestB850FinalReleaseRecovery(t *testing.T) {
	home, repo := b850Start(t)
	b850GitSetup(t, repo)
	for _, id := range []string{"B1", "B2", "B3"} {
		b850Land(t, home, repo, id)
		b850Green(t, home, repo)
		if c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design"); c != 0 {
			t.Fatalf("release %d %s %s", c, o, e)
		}
	}
	tip := b848Git(t, repo, "rev-parse", "HEAD")
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Delete("mvp_no_clock_done")
		g, _ := r.Get("autopilot").(ledger.Object)
		g.Set("status", "active")
		g.Set("done_at", nil)
		g.Set("expired_at", nil)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design", "--json"); c != 0 || !strings.Contains(o, tip) {
		t.Fatalf("completion recovery %d %s %s", c, o, e)
	}
	r := b850Record(t, home)
	g, _ := r.Get("autopilot").(ledger.Object)
	if g.Get("status") != "expired" || r.Get("mvp_no_clock_done") != true || b848Git(t, repo, "rev-parse", "HEAD") != tip || len(b844Rows(t, home, "mvp.released")) != 3 || len(b844Rows(t, home, "autopilot.expire")) != 1 {
		t.Fatal("completion recovery changed delivery or duplicated signed rows")
	}
}

func TestB850ModuleReleaseGuards(t *testing.T) {
	for _, mode := range []string{"unlanded", "no-full-gate", "check-failed", "dirty", "scope-changed"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b850Start(t)
			b850GitSetup(t, repo)
			if mode != "unlanded" {
				b850Land(t, home, repo, "B1")
			}
			if mode != "no-full-gate" {
				b850Green(t, home, repo)
			}
			switch mode {
			case "check-failed":
				if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
					c, _ := r.Get("config").(ledger.Object)
					s, _ := c.Get("snapshots").(ledger.Object)
					cfg, _ := s.Get("test").(ledger.Object)
					m, _ := cfg.Get("mvp").(ledger.Object)
					ch, _ := m.Get("run_check").(ledger.Object)
					ch.Set("command", "exit 7")
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			case "dirty":
				writeHomeFile(t, repo, "pending.txt", "pending")
				b850Green(t, home, repo)
			case "scope-changed":
				writeHomeFile(t, repo, ".code-forge/mvp/no-clock-scope.json", "{}")
			}
			before := b848Git(t, repo, "rev-parse", "HEAD")
			want := map[string]string{"unlanded": "has not landed", "no-full-gate": "current full green gate", "check-failed": "run_check", "dirty": "clean, unchanged", "scope-changed": "scope sha mismatch"}[mode]
			if c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design"); c != 1 || !strings.Contains(o+e, want) {
				t.Fatalf("%s: %d %s %s; want %s", mode, c, o, e, want)
			}
			if len(b844Rows(t, home, "mvp.released")) != 0 || b848Git(t, repo, "rev-parse", "HEAD") != before || b848Git(t, repo, "tag", "--list") != "" {
				t.Fatal("refused module release changed delivery")
			}
		})
	}
}
