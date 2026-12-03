package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

func b845Start(t *testing.T, hours float64, stories []mvp.Story) (string, string) {
	t.Helper()
	home, repo, s := b844Setup(t)
	s.Hours = hours
	s.In = stories
	data, _ := s.JSON()
	writeHomeFile(t, repo, "scope.json", string(data))
	if c, o, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 0 {
		t.Fatalf("approve %d %s %s", c, o, e)
	}
	if c, o, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--mvp", "--delegate", "L2", "--allow", "close:routine", "--yes"); c != 0 {
		t.Fatalf("start %d %s %s", c, o, e)
	}
	return home, repo
}
func b845Status(t *testing.T) string {
	t.Helper()
	c, o, e := runCaptured(t, "autopilot", "status", "--run", "r-design", "--json")
	if c != 0 {
		t.Fatalf("status %d %s %s", c, o, e)
	}
	return o
}
func TestB845ReportsRestartAndBurn(t *testing.T) {
	home, _ := b845Start(t, 24, []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}, {Block: "B2", Moscow: "Could", EstimateMin: 60}})
	autopilotNow = func() time.Time { return autopilotTestNow.Add(9 * time.Hour) }
	_ = b845Status(t)
	rows := b844Rows(t, home, "mvp.report")
	if len(rows) != 2 || rows[0]["interval"] != float64(1) || rows[1]["interval"] != float64(2) {
		t.Fatalf("nine hour reports %v", rows)
	}
	// Simulate a restart/lost materialized snapshot: the signed intervals survive.
	if e := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Delete("mvp_clock")
		r.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "closed"}}}})
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	out := b845Status(t)
	if len(b844Rows(t, home, "mvp.report")) != 2 {
		t.Fatal("restart repeated reports")
	}
	var result struct {
		Clock struct {
			Done     int      `json:"done"`
			Expected float64  `json:"expected_done"`
			Left     []string `json:"blocks_left"`
		} `json:"mvp_clock"`
	}
	if e := json.Unmarshal([]byte(out), &result); e != nil {
		t.Fatal(e)
	}
	if result.Clock.Done != 1 || result.Clock.Expected != 0.75 || !reflect.DeepEqual(result.Clock.Left, []string{"B2"}) {
		t.Fatalf("burn %s", out)
	}
}
func TestB845RiskOverrunAndScope(t *testing.T) {
	for _, minutes := range []int{540, 600} {
		t.Run(strconv.Itoa(minutes), func(t *testing.T) {
			home, repo := b845Start(t, 17, []mvp.Story{{Block: "B1", Moscow: "Should", EstimateMin: minutes - 120}, {Block: "B2", Moscow: "Could", EstimateMin: 120}})
			autopilotNow = func() time.Time { return autopilotTestNow.Add(9 * time.Hour) }
			out := b845Status(t)
			risk := b844Rows(t, home, "mvp.at_risk")
			if minutes == 540 {
				if len(risk) != 0 || strings.HasPrefix(out, `{"at_risk"`) {
					t.Fatalf("unexpected risk %s %v", out, risk)
				}
			} else {
				if len(risk) != 1 || !strings.HasPrefix(out, `{"at_risk"`) {
					t.Fatalf("risk first %s %v", out, risk)
				}
				drops, _ := risk[0]["proposed_drop"].([]any)
				if !reflect.DeepEqual(drops, []any{"B2", "B1"}) {
					t.Fatalf("drop order %v", drops)
				}
				c, o, e := runCaptured(t, "autopilot", "binnacle", "--run", "r-design", "--markdown")
				if c != 0 {
					t.Fatalf("binnacle %d %s %s", c, o, e)
				}
				body, err := os.ReadFile(strings.TrimSpace(o))
				if err != nil {
					t.Fatal(err)
				}
				text := string(body)
				if !strings.Contains(text, "Scope at risk") || !strings.Contains(text, "## MVP clock") || strings.Index(text, "Scope at risk") > strings.Index(text, "Result") {
					t.Fatalf("binnacle %s", text)
				}
			}
			// A delegate cannot substitute a shorter queue, even while work continues.
			if c, o, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--mvp", "--blocks", "B1", "--delegate", "L2", "--allow", "close:routine", "--yes"); c != 1 || !strings.Contains(e, "only the owner may drop scope") {
				t.Fatalf("drop boundary %d %s %s", c, o, e)
			}
			autopilotNow = func() time.Time { return autopilotTestNow.Add(18 * time.Hour) }
			out = b845Status(t)
			over := b844Rows(t, home, "mvp.overrun")
			if len(over) != 1 || len(over[0]["blocks_left"].([]any)) != 2 || over[0]["eta"] == nil || !strings.Contains(out, `"state":"active"`) {
				t.Fatalf("overrun stopped grant %s %v", out, over)
			}
			_ = b845Status(t)
			if len(b844Rows(t, home, "mvp.overrun")) != 1 {
				t.Fatal("duplicate overrun")
			}
			data, _ := os.ReadFile(filepath.Join(repo, "scope.json"))
			var s mvp.Scope
			_ = json.Unmarshal(data, &s)
			if len(s.In) != 2 {
				t.Fatal("clock cut scope")
			}
		})
	}
}
func TestB845TargetAndConfig(t *testing.T) {
	t.Run("target", func(t *testing.T) {
		home, _, _ := b844Setup(t)
		c, o, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--until-done", "--target", autopilotStamp(autopilotTestNow.Add(time.Hour)), "--blocks", "B1", "--delegate", "L2", "--allow", "close:routine", "--yes")
		if c != 0 {
			t.Fatalf("soft target %d %s %s", c, o, e)
		}
		autopilotNow = func() time.Time { return autopilotTestNow.Add(2 * time.Hour) }
		if out := b845Status(t); !strings.Contains(out, `"state":"active"`) || len(b844Rows(t, home, "mvp.overrun")) != 1 {
			t.Fatalf("target expired grant %s", out)
		}
	})
	t.Run("config", func(t *testing.T) {
		t.Setenv("CODE_FORGE_RUN_ID", "")
		defaults := initNewKeys(nil)
		section, _ := defaults.Get("mvp").(ledger.Object)
		if section.Get("report_hours") != float64(4) || section.Get("at_risk_factor") != 1.2 {
			t.Fatalf("init MVP defaults %v", section)
		}
		old := strings.Replace(b791Fixed, "mvp:\n  report_hours: 4\n  at_risk_factor: 1.2\n", "", 1)
		if old == b791Fixed || strings.Contains(old, "report_hours") {
			t.Fatal("upgrade fixture already contains clock defaults")
		}
		fixed := cfxRun("old.yml", old)
		if fixed.unsafe != "" || fixed.loadErr != "" || fixed.after == old || !strings.Contains(fixed.after, "report_hours: 4") || !strings.Contains(fixed.after, "at_risk_factor: 1.2") {
			t.Fatalf("fixer %v", fixed)
		}
		flow := old + "harnesses: [claude] # preserve flow spacing\n"
		flowFixed := cfxRun("flow.yml", flow)
		if flowFixed.unsafe != "" || flowFixed.loadErr != "" || !strings.HasPrefix(flowFixed.after, flow) {
			t.Fatalf("clock defaults rewrote unrelated lines: %v", flowFixed)
		}
		cfg, _, e := config.ParseTextOrdered(fixed.after, "old.yml")
		if e != nil {
			t.Fatal(e)
		}
		if e = config.ValidateSchema(cfg, ""); e != nil {
			t.Fatal(e)
		}
		keep := cfxRun("old.yml", fixed.after)
		if keep.after != fixed.after {
			t.Fatal("fixer not idempotent")
		}
		custom := strings.ReplaceAll(strings.ReplaceAll(fixed.after, "report_hours: 4", "report_hours: 2"), "at_risk_factor: 1.2", "at_risk_factor: 1.5")
		if kept := cfxRun("custom.yml", custom); kept.after != custom || kept.unsafe != "" || kept.loadErr != "" {
			t.Fatal("fixer changed explicit clock policy")
		}
		side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
		if side.code != 0 {
			t.Fatalf("init %d %s", side.code, side.stderr)
		}
		template := strings.Split(b939Config(t, side), "\nhome:\n")[0]
		if !strings.Contains(template, "mvp:\n  report_hours: 4\n  at_risk_factor: 1.2") {
			t.Fatalf("missing init clock defaults: %s", template)
		}
		generated, _, err := config.ParseTextOrdered(template, ".code-forge.yml")
		if err != nil {
			t.Fatal(err)
		}
		if err := config.ValidateSchema(generated, ""); err != nil {
			t.Fatalf("init template: %v", err)
		}
		cfg["mvp"] = generated["mvp"]
		if e = config.ValidateSchema(cfg, ""); e != nil {
			t.Fatalf("init clock template: %v", e)
		}
		for _, field := range []string{"report_hours", "at_risk_factor"} {
			cfg["mvp"].(map[string]any)[field] = float64(0)
			if config.ValidateSchema(cfg, "") == nil {
				t.Fatalf("zero %s accepted", field)
			}
			cfg["mvp"].(map[string]any)[field] = float64(2)
		}
	})
	t.Run("clock-error-keeps-approvals", func(t *testing.T) {
		home, _ := b845Start(t, 24, []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}})
		if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "mvp.approved"}, {Key: "scope_sha", Value: "corrupt-clock-fixture"}, {Key: "started_at", Value: "invalid"}, {Key: "target", Value: "invalid"}}); err != nil {
			t.Fatal(err)
		}
		checked := false
		loop := &worker.Loop{Runner: &worker.TicketRunner{Home: home, RunID: "r-design"}, Now: func() time.Time { return autopilotTestNow }, CheckApprovals: func(time.Time) (bool, error) { checked = true; return false, nil }}
		err := loop.ExpiryCheck()
		if err == nil || !strings.Contains(err.Error(), "MVP clock start") || !checked {
			t.Fatalf("clock error blocked approval maintenance: checked=%v err=%v", checked, err)
		}
	})
}

func TestB845CloseAndWorkerClock(t *testing.T) {
	t.Run("worker-no-clock", func(t *testing.T) {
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
		loop := &worker.Loop{Runner: &worker.TicketRunner{Home: home, RunID: "r-design"}, Now: func() time.Time { return autopilotTestNow.Add(9 * time.Hour) }}
		for i := 0; i < 2; i++ {
			if err := loop.ExpiryCheck(); err != nil {
				t.Fatal(err)
			}
		}
		rows := b844Rows(t, home, "mvp.report")
		if len(rows) != 2 {
			t.Fatalf("no-clock worker must publish exactly two intervals: %v", rows)
		}
		for i, row := range rows {
			if row["interval"] != float64(i+1) || row["no_clock"] != true || row["target"] != nil || row["total"] != float64(3) {
				t.Fatalf("no-clock worker report %d: %v", i, row)
			}
		}
		grant := blockObject(b850Record(t, home).Get("autopilot"))
		if grant.Get("status") != "active" || len(b844Rows(t, home, "autopilot.expire")) != 0 || len(b844Rows(t, home, "mvp.at_risk")) != 0 || len(b844Rows(t, home, "mvp.overrun")) != 0 {
			t.Fatalf("worker clock ended or alerted a no-clock run: %v", grant)
		}
	})
	t.Run("close", func(t *testing.T) {
		home, _ := b845Start(t, 24, []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}, {Block: "B2", Moscow: "Could", EstimateMin: 60}})
		if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
			r.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "open"}}}})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		result, err := blockclose.Close(home, "r-design", "B1", nil)
		if err != nil || !result.OK {
			t.Fatalf("close %v %v", result, err)
		}
		r, err := state.ReadRun(home, "r-design")
		if err != nil {
			t.Fatal(err)
		}
		clock, _ := r.Get("mvp_clock").(ledger.Object)
		if clock.Get("done") != float64(1) || clock.Get("total") != float64(2) {
			t.Fatalf("close did not update burn line: %v", clock)
		}
	})
	t.Run("worker", func(t *testing.T) {
		home, _ := b845Start(t, 24, []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}})
		now := autopilotTestNow.Add(9 * time.Hour)
		loop := &worker.Loop{Runner: &worker.TicketRunner{Home: home, RunID: "r-design"}, Now: func() time.Time { return now }}
		for i := 0; i < 2; i++ {
			if err := loop.ExpiryCheck(); err != nil {
				t.Fatal(err)
			}
		}
		if rows := b844Rows(t, home, "mvp.report"); len(rows) != 2 {
			t.Fatalf("worker must publish two intervals without status reads: %v", rows)
		}
		now = autopilotTestNow.Add(25 * time.Hour)
		if err := loop.ExpiryCheck(); err != nil {
			t.Fatal(err)
		}
		r, err := state.ReadRun(home, "r-design")
		if err != nil {
			t.Fatal(err)
		}
		grant, _ := r.Get("autopilot").(ledger.Object)
		if len(b844Rows(t, home, "mvp.overrun")) != 1 || grant.Get("status") != "active" {
			t.Fatalf("worker stopped soft grant: %v", grant)
		}
		if reports := b844Rows(t, home, "mvp.report"); len(reports) != 6 || reports[5]["interval"] != float64(6) {
			t.Fatalf("overrun must keep four-hour reports: %v", reports)
		}
		if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
			r.Set("blocks", ledger.Object{{Key: "B1", Value: ledger.Object{{Key: "status", Value: "closed"}}}})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		now = autopilotTestNow.Add(29 * time.Hour)
		if err := loop.ExpiryCheck(); err != nil {
			t.Fatal(err)
		}
		if reports := b844Rows(t, home, "mvp.report"); len(reports) != 6 {
			t.Fatalf("delivered scope kept scheduling reports: %v", reports)
		}
	})
}
