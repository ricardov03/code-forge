package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func b1278Land(commands ...string) map[string]any {
	checks := []any{}
	for i, command := range commands {
		checks = append(checks, map[string]any{"name": fmt.Sprintf("check-%d", i+1), "run": command})
	}
	return map[string]any{"local_checks": map[string]any{"parallel": float64(2), "commands": checks}}
}

func TestB1290LocalChecksKeepBothStreams(t *testing.T) {
	if os.Getenv("CODE_FORGE_B1290_LOG_CHILD") == "1" {
		// Model splice's stale shared-offset update deterministically: stdout
		// snapshots its position before stderr writes, then restores it.
		position, err := os.Stdout.Seek(0, io.SeekCurrent)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintln(os.Stderr, "stderr"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stdout.Seek(position, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintln(os.Stdout, "stdout"); err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	}
	t.Setenv("CODE_FORGE_B1290_LOG_CHILD", "1")
	root := t.TempDir()
	tip := strings.Repeat("a", 40)
	log := filepath.Join(root, ".code-forge/tmp/land-checks", tip[:12], "check-1.log")
	if err := os.MkdirAll(filepath.Dir(log), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte("previous run\n"), 0600); err != nil {
		t.Fatal(err)
	}
	command := closeCommand([]string{os.Args[0], "-test.run=^TestB1290LocalChecksKeepBothStreams$"})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var output strings.Builder
	if err := landLocalChecks(ctx, map[string]any{"land": b1278Land(command)}, root, root, tip, &output, false, nil); err != nil {
		t.Fatalf("local check: %v; %s", err, &output)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "stderr\nstdout\n"; got != want {
		t.Fatalf("command log=%q, want both streams and no previous output %q", got, want)
	}
}

func TestB1278LocalChecksRunBeforeMain(t *testing.T) {
	for _, jsonOutput := range []bool{false, true} {
		t.Run(fmt.Sprint(jsonOutput), func(t *testing.T) {
			out := t.TempDir()
			command := `printf '%s\n' "$CODE_FORGE_LAND_TIP" "$PWD"; cat main.txt block.txt; git -C "$(cat "$HOME/b1278-main-path")" rev-parse HEAD; echo stdout; echo stderr >&2`
			checks := []string{}
			for i := 1; i <= 2; i++ {
				checks = append(checks, "{ "+command+"; } | tee -a "+closeCommand([]string{filepath.Join(out, fmt.Sprint(i))}))
			}
			f := newB795Single(t, map[string]string{"main.txt": "main content\n"}, map[string]string{"block.txt": "block content\n"}, b1278Land(checks...))
			f.must(os.WriteFile(filepath.Join(f.home, "b1278-main-path"), []byte(f.repo), 0600))
			before := f.git(f.repo, "rev-parse", "main")
			// Each command also records main before it moves.
			code, output, handed := f.land(map[string]any{"merge": true, "json": jsonOutput})
			if code != 0 || handed != "" {
				t.Fatalf("land exit=%d handed=%q: %s", code, handed, output)
			}
			head := f.git(f.repo, "rev-parse", "main")
			if head == before {
				t.Fatal("main never moved")
			}
			for i := 1; i <= 2; i++ {
				data, err := os.ReadFile(filepath.Join(out, fmt.Sprint(i)))
				f.must(err)
				lines := strings.Split(strings.TrimSpace(string(data)), "\n")
				if len(lines) != 6 || lines[0] != head || lines[1] == f.repo || lines[2] != "main content" || lines[3] != "block content" || lines[4] != before || lines[5] != "stdout" {
					t.Fatalf("check %d observations=%q, main=%s", i, data, head)
				}
				if _, err := os.Stat(lines[1]); !os.IsNotExist(err) {
					t.Errorf("temporary worktree remains: %s (%v)", lines[1], err)
				}
				name := fmt.Sprintf("check-%d", i)
				log := filepath.Join(f.repo, ".code-forge/tmp/land-checks", head[:12], name+".log")
				logged, err := os.ReadFile(log)
				f.must(err)
				if !strings.Contains(string(logged), "stdout") || !strings.Contains(string(logged), "stderr") {
					t.Errorf("missing command output in %s: %s", log, logged)
				}
				if !strings.Contains(output, log) {
					t.Errorf("output missing log %s: %s", log, output)
				}
				if !jsonOutput && strings.Count(output, "local check "+name+": ok exit=0") != 1 {
					t.Errorf("check must report once: %s", output)
				}
			}
			if jsonOutput {
				events := 0
				for _, line := range strings.Split(output, "\n") {
					var row map[string]any
					if json.Unmarshal([]byte(line), &row) == nil && row["event"] == "local_check" {
						events++
						if row["tip"] != head || row["exit"] != float64(0) {
							t.Errorf("event=%v", row)
						}
					}
				}
				if events != 2 {
					t.Errorf("local check events=%d, want 2: %s", events, output)
				}
			}
		})
	}
}

func TestB1278LocalCheckFailureKeepsMain(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			command := "echo failed-out; exit 3"
			if timeout {
				command = "echo waiting; sleep 30"
			}
			f := newB795Single(t, map[string]string{"main.txt": "main\n"}, map[string]string{"block.txt": "block\n"}, b1278Land(command))
			bare := t.TempDir()
			f.git(bare, "init", "--bare", "-q")
			f.git(f.repo, "remote", "add", "origin", bare)
			f.git(f.repo, "push", "-q", "origin", "main")
			before := f.git(f.repo, "rev-parse", "main")
			flags := map[string]any{"merge": true, "push": true}
			if timeout {
				flags["max"] = "5s"
			}
			code, output, handed := f.land(flags)
			if code != 1 || handed != "" {
				t.Fatalf("land exit=%d handed=%q: %s", code, handed, output)
			}
			for _, want := range []string{"stopped at local-checks:", "check-1", ".log"} {
				if !strings.Contains(output, want) {
					t.Errorf("missing %q: %s", want, output)
				}
			}
			logs, err := filepath.Glob(filepath.Join(f.repo, ".code-forge/tmp/land-checks/*/check-1.log"))
			f.must(err)
			if len(logs) != 1 {
				t.Fatalf("failure logs=%v", logs)
			}
			data, err := os.ReadFile(logs[0])
			f.must(err)
			wantLogOutput := "failed-out"
			if timeout {
				wantLogOutput = "waiting"
			}
			if !strings.Contains(output, logs[0]) || !strings.Contains(string(data), wantLogOutput) {
				t.Fatalf("failure output must name its log %s with %q: %s; %s", logs[0], wantLogOutput, data, output)
			}
			if !timeout && !strings.Contains(output, "exit=3") {
				t.Errorf("missing exit code: %s", output)
			}
			if f.git(f.repo, "rev-parse", "main") != before || f.git(bare, "rev-parse", "main") != before {
				t.Fatal("local or remote main moved")
			}
			if len(f.rows("block.landed")) != 0 {
				t.Fatal("failed block recorded landed")
			}
			record, err := state.ReadRun(f.home, f.run)
			f.must(err)
			if blockObject(blockObject(record.Get("blocks")).Get("B1")).Get("landed") != nil {
				t.Fatal("failed block marked landed")
			}
			trees := f.git(f.repo, "worktree", "list", "--porcelain")
			if strings.Contains(trees, "land-local-") || strings.Contains(trees, ".merge-gate-") {
				t.Fatalf("temporary worktree remains: %s", trees)
			}
		})
	}
}

func TestB1278LocalChecksParallel(t *testing.T) {
	f := newLandBatchFixture(t, 0)
	out := t.TempDir()
	commands := []string{}
	for i := 1; i <= 4; i++ {
		// Shell noclobber avoids mkdir implementations that incorrectly report
		// success to two contenders. Keep the barrier independent of find races.
		commands = append(commands, fmt.Sprintf(`cd %s
while ! (set -C; : > lock) 2>/dev/null; do sleep 0.01; done
printf 'start %d\n' >> events
: > started-%d
unlink lock
n=0
while { [ ! -f started-1 ] || [ ! -f started-2 ]; } && [ "$n" -lt 200 ]; do sleep 0.01; n=$((n+1)); done
sleep 0.02
while ! (set -C; : > lock) 2>/dev/null; do sleep 0.01; done
printf 'end %d\n' >> events
unlink lock`, closeCommand([]string{out}), i, i, i))
	}
	f.b960Snapshot(b1278Land(commands...))
	code, output := f.land("B1", "B2")
	if code != 0 {
		t.Fatalf("land exit=%d: %s", code, output)
	}
	data, err := os.ReadFile(filepath.Join(out, "events"))
	if err != nil {
		t.Fatalf("checks never recorded events: %v; %s", err, output)
	}
	active, max := 0, 0
	starts, ends := map[string]int{}, map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("invalid event %q", line)
		}
		if fields[0] == "start" {
			active++
			starts[fields[1]]++
		} else {
			active--
			ends[fields[1]]++
		}
		if active < 0 || active > 2 {
			t.Fatalf("active=%d: %s", active, data)
		}
		if active > max {
			max = active
		}
	}
	for i := 1; i <= 4; i++ {
		id := strconv.Itoa(i)
		if starts[id] != 1 || ends[id] != 1 {
			t.Errorf("command %s starts=%d ends=%d", id, starts[id], ends[id])
		}
	}
	if active != 0 || max != 2 {
		t.Errorf("active=%d max=%d, want 0 and 2", active, max)
	}
	t.Logf("measured maximum concurrency=%d; commands=%d", max, len(starts))
}

func TestB1278BatchLandLocalChecks(t *testing.T) {
	for _, ci := range []bool{false, true} {
		t.Run(fmt.Sprint(ci), func(t *testing.T) {
			f := newLandBatchFixture(t, 0)
			command := `printf '%s\n' "$CODE_FORGE_LAND_TIP" >> "$HOME/checked-tip"; cat src/B1.mjs >> "$HOME/checked-tree"; if [ -f src/B2.mjs ]; then cat src/B2.mjs >> "$HOME/checked-tree"; fi; git -C ` + closeCommand([]string{f.repo}) + ` rev-parse HEAD >> "$HOME/main-before"`
			land := b1278Land(command)
			if ci {
				land["require_ci"] = "github"
				f.bareRemote()
				landCIFakeGhSeq(t, map[string]string{"runs-other.json": landCIGreen})
				landCIFakeClock(t)
			}
			f.b960Snapshot(land)
			code, output := f.land("B1", "B2")
			if code != 0 {
				t.Fatalf("land exit=%d: %s", code, output)
			}
			head := f.git(f.repo, "rev-parse", "main")
			tips := f.lines("checked-tip")
			want := 1
			tree := "green B1 green B2"
			// B803 lands a CI-proved prefix before waiting for a rebased suffix.
			// Each round checks its own exact tip once, even when B980 skips the suite.
			if ci {
				want = 2
				tree = "green B1 green B1 green B2"
			}
			if len(tips) != want || tips[len(tips)-1] != head {
				t.Fatalf("checked tips=%v, want %d ending %s: %s", tips, want, head, output)
			}
			if got := strings.Join(f.lines("checked-tree"), " "); got != tree {
				t.Errorf("combined tree=%q, want %q", got, tree)
			}
			before := f.lines("main-before")
			if len(before) != want || before[0] != f.base {
				t.Fatalf("main before checks=%v, want %s first", before, f.base)
			}
			if ci && (before[1] != tips[0] || tips[0] == tips[1] || !strings.Contains(output, "(B980)")) {
				t.Errorf("CI rounds tips=%v before=%v: %s", tips, before, output)
			}
		})
	}
}

func TestB1278LocalChecksConfig(t *testing.T) {
	defaults := blockObject(initNewKeys(nil).Get("land")).Get("local_checks")
	local := blockObject(defaults)
	if local.Get("parallel") != float64(2) || len(local.Get("commands").([]any)) != 0 {
		t.Fatalf("init local checks defaults=%v", defaults)
	}
	kept := ledger.Object{{Key: "parallel", Value: float64(1)}, {Key: "commands", Value: []any{ledger.Object{{Key: "name", Value: "check"}, {Key: "run", Value: "true"}}}}}
	if got := blockObject(initNewKeys(ledger.Object{{Key: "land", Value: ledger.Object{{Key: "local_checks", Value: kept}}}}).Get("land")).Get("local_checks"); fmt.Sprint(got) != fmt.Sprint(kept) {
		t.Fatalf("init changed configured checks: %v", got)
	}
	fixed := cfxRun("fixture.yml", "version: 1\nland:\n  local_checks:\n    parallel: 1\n    commands: [{name: check, run: 'true'}]\nmvp:\n  report_hours: 4\n  at_risk_factor: 1.2\n")
	if fixed.unsafe != "" || len(fixed.applied) != 0 || !strings.Contains(fixed.after, "local_checks:") {
		t.Fatalf("config fix changed optional local checks: %+v", fixed)
	}
	cases := []struct {
		name                 string
		value                any
		valid                bool
		issuePath, issueText string
	}{
		{"valid", b1278Land("echo ok")["local_checks"], true, "", ""},
		{"default parallel", map[string]any{"commands": []any{map[string]any{"name": "ok", "run": "true"}}}, true, "", ""},
		{"zero", map[string]any{"parallel": float64(0), "commands": []any{map[string]any{"name": "ok", "run": "true"}}}, false, "/land/local_checks/parallel", ">= 1"},
		{"missing run", map[string]any{"commands": []any{map[string]any{"name": "bad"}}}, false, "/land/local_checks/commands/0", "required property 'run'"},
		{"unsafe name", map[string]any{"commands": []any{map[string]any{"name": "../bad", "run": "true"}}}, false, "/land/local_checks/commands/0/name", "pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			issues := []config.SchemaIssue{}
			for _, issue := range config.SchemaIssues(map[string]any{"land": map[string]any{"local_checks": tc.value}}, "1") {
				if strings.HasPrefix(issue.Path, "/land") {
					issues = append(issues, issue)
				}
			}
			if !tc.valid {
				matched := false
				for _, issue := range issues {
					if issue.Path == tc.issuePath && strings.Contains(fmt.Sprint(issue), tc.issueText) {
						matched = true
					}
				}
				if !matched {
					t.Fatalf("want issue at %s naming %q: %v", tc.issuePath, tc.issueText, issues)
				}
			}
			if (len(issues) == 0) != tc.valid {
				t.Fatalf("valid=%v issues=%v", tc.valid, issues)
			}
		})
	}
}
