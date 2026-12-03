package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

func b847Fixture(t *testing.T) (string, string) {
	t.Helper()
	home, repo := b846Start(t, 24, []mvp.Story{{Block: "B1", Story: "Backbone", EstimateMin: 60, Moscow: "Must"}, {Block: "B2", Story: "Optional", EstimateMin: 60, Moscow: "Could"}, {Block: "B3", Story: "Dependent", EstimateMin: 60, Moscow: "Should", DependsOn: []string{"B2"}}, {Block: "B4", Story: "Transitive", EstimateMin: 60, Moscow: "Could", DependsOn: []string{"B3"}}})
	if c, o, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--mvp", "--delegate", "L2", "--allow", "close:routine", "--yes"); c != 0 {
		t.Fatalf("start %d %s %s", c, o, e)
	}
	return home, repo
}
func b847Scope(t *testing.T, repo string) mvp.Scope {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "scope.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s mvp.Scope
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s
}
func TestB847DropAndDependents(t *testing.T) {
	for _, ids := range []string{"B4", "B2"} {
		t.Run(ids, func(t *testing.T) {
			home, repo := b847Fixture(t)
			calls := 0
			autopilotConfirmPiped = func(prompt string) (humanask.Result, error) { calls++; return humanask.Confirmed, nil }
			c, o, e := runCaptured(t, "mvp", "drop", "--run", "r-design", "--block", ids, "--reason", "keep the timebox")
			if c != 0 || calls != 1 {
				t.Fatalf("drop %d %s %s confirms=%d", c, o, e, calls)
			}
			want := []string{"B4"}
			left := []string{"B1", "B2", "B3"}
			if ids == "B2" {
				want = []string{"B2", "B3", "B4"}
				left = []string{"B1"}
			}
			if !strings.Contains(o, "Drop: "+strings.Join(want, ", ")+"\n") {
				t.Fatalf("preview %s", o)
			}
			scope := b847Scope(t, repo)
			actual := []string{}
			for _, s := range scope.In {
				actual = append(actual, s.Block)
			}
			if !reflect.DeepEqual(actual, left) || len(scope.Out) != len(want) {
				t.Fatalf("scope %+v", scope)
			}
			for i, s := range scope.Out {
				if s.Block != want[i] || s.Phase != 2 || s.Why != "keep the timebox" {
					t.Fatalf("out %+v", scope.Out)
				}
			}
			md, err := os.ReadFile(filepath.Join(repo, "scope.md"))
			if err != nil || string(md) != scope.Markdown() {
				t.Fatalf("markdown %s %v", md, err)
			}
			r, err := state.ReadRun(home, "r-design")
			if err != nil {
				t.Fatal(err)
			}
			g, _ := r.Get("autopilot").(ledger.Object)
			if got := autopilot.Planned(r, g); !reflect.DeepEqual(got, left) {
				t.Fatalf("queue %v want %v", got, left)
			}
			rows := b844Rows(t, home, "mvp.scope_drop")
			if len(rows) != 1 || rows[0]["reason"] != "keep the timebox" {
				t.Fatalf("rows %v", rows)
			}
			raw, _ := json.Marshal(rows[0]["dropped"])
			wantRaw, _ := json.Marshal(want)
			if string(raw) != string(wantRaw) {
				t.Fatalf("dropped %s", raw)
			}
			// Signed owner drops never reset the original clock/approval.
			if len(b844Rows(t, home, "mvp.approved")) != 1 {
				t.Fatal("approval rewritten")
			}
			c, o, e = runCaptured(t, "mvp", "status", "--run", "r-design", "--json")
			var status struct {
				Total int `json:"total"`
			}
			_ = json.Unmarshal([]byte(o), &status)
			if c != 0 || status.Total != len(left) {
				t.Fatalf("status %d %s %s", c, o, e)
			}
		})
	}
}
func TestB847RefusalsWriteNothing(t *testing.T) {
	for _, mode := range []string{"non-tty", "delegate", "cancel", "unknown", "changed-during-confirm", "disconnected", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b847Fixture(t)
			args := []string{"mvp", "drop", "--run", "r-design", "--block", "B2", "--reason", "owner cut"}
			calls, wantCalls := 0, 0
			wantError := ""
			switch mode {
			case "non-tty":
				wantError = "owner drop requires a terminal"
				autopilotIsTTY = func() bool { return false }
			case "delegate":
				wantError = "a delegate cannot drop scope"
				t.Setenv("CODE_FORGE_RUN_ID", "r-design")
			case "cancel":
				wantError, wantCalls = "cancelled; nothing was written", 1
				autopilotConfirmPiped = func(string) (humanask.Result, error) { calls++; return humanask.Cancelled, nil }
			case "unknown":
				wantError = "block B999 is not In"
				args[5] = "B999"
			case "changed-during-confirm":
				wantError, wantCalls = "scope sha mismatch", 1
				autopilotConfirmPiped = func(string) (humanask.Result, error) {
					calls++
					f, err := os.OpenFile(filepath.Join(repo, "scope.json"), os.O_APPEND|os.O_WRONLY, 0600)
					if err != nil {
						t.Fatal(err)
					}
					_, _ = f.WriteString("\n")
					_ = f.Close()
					return humanask.Confirmed, nil
				}
			case "disconnected":
				wantError, wantCalls = "terminal disconnected", 1
				autopilotConfirmPiped = func(string) (humanask.Result, error) {
					calls++
					autopilotIsTTY = func() bool { return false }
					return humanask.Confirmed, nil
				}
			case "symlink":
				wantError = "scope output must be a regular file"
				if err := os.Symlink(filepath.Join(repo, "plan.md"), filepath.Join(repo, "scope.md")); err != nil {
					t.Fatal(err)
				}
			}
			ask := autopilotConfirmPiped
			if wantCalls == 0 {
				autopilotConfirmPiped = func(prompt string) (humanask.Result, error) { calls++; return ask(prompt) }
			}
			before, err := state.ReadRun(home, "r-design")
			if err != nil {
				t.Fatal(err)
			}
			beforeJSON, _ := ledger.Stringify(before, false)
			original, err := os.ReadFile(filepath.Join(repo, "scope.json"))
			if err != nil {
				t.Fatal(err)
			}
			planBefore, _ := os.ReadFile(filepath.Join(repo, "plan.md"))
			ledgerBefore, err := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			c, o, e := runCaptured(t, args...)
			if c != 1 || len(b844Rows(t, home, "mvp.scope_drop")) != 0 || !strings.Contains(e, wantError) || calls != wantCalls {
				t.Fatalf("refusal %d %s %s; want %s confirms=%d want %d", c, o, e, wantError, calls, wantCalls)
			}
			after, err := state.ReadRun(home, "r-design")
			if err != nil {
				t.Fatal(err)
			}
			afterJSON, _ := ledger.Stringify(after, false)
			if string(beforeJSON) != string(afterJSON) {
				t.Fatal("refusal changed run")
			}
			data, _ := os.ReadFile(filepath.Join(repo, "scope.json"))
			if mode != "changed-during-confirm" && string(data) != string(original) {
				t.Fatal("refusal changed scope")
			}
			ledgerAfter, err := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if string(ledgerBefore) != string(ledgerAfter) {
				t.Fatal("refusal changed ledger")
			}
			if mode == "symlink" {
				if target, err := os.Readlink(filepath.Join(repo, "scope.md")); err != nil || target != filepath.Join(repo, "plan.md") {
					t.Fatalf("refusal replaced symlink: %s %v", target, err)
				}
			} else if _, err := os.Lstat(filepath.Join(repo, "scope.md")); !os.IsNotExist(err) {
				t.Fatalf("refusal wrote Markdown: %v", err)
			}
			planAfter, _ := os.ReadFile(filepath.Join(repo, "plan.md"))
			if string(planAfter) != string(planBefore) {
				t.Fatal("refusal changed symlink target")
			}
		})
	}
}
func TestB847FixedDeny(t *testing.T) {
	b844Setup(t)
	c, o, e := runCaptured(t, "autopilot", "start", "--run", "r-design", "--until-done", "--delegate", "L2", "--allow", "scope:drop", "--yes")
	if c != 2 || !strings.Contains(e, "fixed deny list") {
		t.Fatalf("%d %s %s", c, o, e)
	}
}

func TestB847RevisionChainAndEmptyQueue(t *testing.T) {
	home, repo := b847Fixture(t)
	for i, id := range []string{"B4", "B2", "B1"} {
		c, o, e := runCaptured(t, "mvp", "drop", "--run", "r-design", "--block", id)
		if c != 0 || len(b844Rows(t, home, "mvp.scope_drop")) != i+1 {
			t.Fatalf("revision %d: %d %s %s", i, c, o, e)
		}
	}
	scope := b847Scope(t, repo)
	if len(scope.In) != 0 || len(scope.Out) != 4 {
		t.Fatalf("scope %+v", scope)
	}
	for _, s := range scope.Out {
		if s.Why != "Dropped by owner" || s.Phase != 2 {
			t.Fatalf("default reason %+v", s)
		}
	}
	c, o, e := runCaptured(t, "autopilot", "status", "--run", "r-design", "--json")
	if c != 0 || !strings.Contains(o, `"state":"none"`) {
		t.Fatalf("empty queue grant %d %s %s", c, o, e)
	}
	c, o, e = runCaptured(t, "mvp", "status", "--run", "r-design", "--json")
	var status struct {
		Total int  `json:"total"`
		Risk  bool `json:"at_risk"`
	}
	if c != 0 || json.Unmarshal([]byte(o), &status) != nil || status.Total != 0 || status.Risk {
		t.Fatalf("empty status %d %s %s", c, o, e)
	}
}
