package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// This digest is the identity of solid-base-v1, including all task briefs,
// candidates and hidden acceptance tests. Changed bytes need a NEW baseline id.
const b1031SetSHA = "de7c160d97687cf2dc5961753adfdc3cfd2e54c737e93ba618a1bbf07f354fb9"

type b1031Task struct {
	ID         string `json:"id"`
	Risk       int    `json:"risk"`
	Brief      string `json:"brief"`
	TestName   string `json:"testName"`
	Before     string `json:"before"`
	After      string `json:"after"`
	HiddenTest string `json:"hiddenTest"`
	TaskSHA    string `json:"taskSha256"`
	HiddenSHA  string `json:"hiddenTestSha256"`
}

type b1031Measurement struct {
	Task          string          `json:"task"`
	Risk          int             `json:"risk"`
	TestName      string          `json:"testName"`
	WallMs        any             `json:"wallMs"`
	ReviewTimeMs  any             `json:"reviewTimeMs"`
	USD           any             `json:"totalUsd"`
	FixRounds     any             `json:"fixRounds"`
	ReReviewCount any             `json:"reReviewCount"`
	Report        json.RawMessage `json:"report"`
}

type b1031Baseline struct {
	ID           string             `json:"baselineId"`
	SetSHA       string             `json:"setSha256"`
	Mode         string             `json:"mode"`
	BinarySHA    string             `json:"binarySha256"`
	Platform     string             `json:"platform"`
	Gaps         []string           `json:"metricGaps"`
	RoundsByRisk map[string]any     `json:"roundsByRisk"`
	Tasks        []b1031Measurement `json:"tasks"`
}

func b1031SHA(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// TestB1031FrozenBaseline drives real git and the normal binary, worker, signed
// review, named Go gate, close and report. Only the provider's answers/candidate
// are scripted. The resulting timings measure orchestration, not model quality.
func TestB1031FrozenBaseline(t *testing.T) {
	// The caller supplies an isolated HOME; framework cleanup owns every flow directory.
	t.Setenv("TMPDIR", os.Getenv("HOME"))
	data, err := os.ReadFile("testdata/b1031/tasks.json")
	if err != nil {
		t.Fatalf("frozen baseline task set is required: %v", err)
	}
	if b1031SHA(data) != b1031SetSHA {
		t.Fatal("solid-base-v1 changed: create a new baseline id; never overwrite frozen tasks/tests")
	}
	var set struct {
		ID    string      `json:"baselineId"`
		Tasks []b1031Task `json:"tasks"`
	}
	if err := json.Unmarshal(data, &set); err != nil {
		t.Fatal(err)
	}
	if set.ID != "solid-base-v1" || len(set.Tasks) != 10 {
		t.Fatal("baseline must contain exactly the ten frozen tasks")
	}
	recording := os.Getenv("CODE_FORGE_BASELINE_OUT")
	if recording == "" {
		raw, err := os.ReadFile("testdata/b1031/solid-base-v1.json")
		if err != nil {
			t.Fatalf("committed baseline JSON required: %v", err)
		}
		var saved b1031Baseline
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		if saved.ID != set.ID || saved.SetSHA != b1031SetSHA || len(saved.Tasks) != 10 {
			t.Fatal("committed measurement does not identify the frozen ten-task set")
		}
		for i, measurement := range saved.Tasks {
			task := set.Tasks[i]
			var report struct {
				Costs     []map[string]any `json:"cost_per_block"`
				FixRounds any              `json:"fix_rounds"`
			}
			if err := json.Unmarshal(measurement.Report, &report); err != nil || len(report.Costs) != 1 {
				t.Fatal("committed measurement must retain its actual report JSON")
			}
			cost := report.Costs[0]
			if measurement.Task != task.ID || measurement.TestName != task.TestName || measurement.Risk != task.Risk || measurement.WallMs != cost["wallMs"] || measurement.ReviewTimeMs != cost["reviewTimeMs"] || measurement.USD != cost["totalUsd"] || !reflect.DeepEqual(measurement.FixRounds, report.FixRounds) || !reflect.DeepEqual(measurement.ReReviewCount, cost["reReviewCount"]) {
				t.Fatal("committed metrics must equal the report fields for their frozen task")
			}
		}
		rounds, gaps := b1031ReportGaps(saved.Tasks)
		if !reflect.DeepEqual(saved.RoundsByRisk, rounds) || !reflect.DeepEqual(saved.Gaps, gaps) {
			t.Fatal("committed metric gaps must match the retained report telemetry")
		}
	}
	bin := os.Getenv("CODE_FORGE_BASELINE_BINARY")
	if bin == "" {
		bin = b553Binary(t)
	}
	bin, err = filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	baseline := b1031Baseline{ID: set.ID, SetSHA: b1031SetSHA, Mode: "scripted-provider-normal-cli", BinarySHA: b1031SHA(binary), Platform: runtime.GOOS + "/" + runtime.GOARCH}
	for _, task := range set.Tasks {
		task := task
		t.Run(task.ID+"/"+task.TestName, func(t *testing.T) {
			if b1031SHA([]byte(task.Brief+"\n"+task.Before+task.After)) != task.TaskSHA || b1031SHA([]byte(task.HiddenTest)) != task.HiddenSHA {
				t.Fatal("task/hidden test hash mismatch")
			}
			baseline.Tasks = append(baseline.Tasks, b1031Flow(t, bin, task))
		})
	}
	if t.Failed() {
		return
	}
	baseline.RoundsByRisk, baseline.Gaps = b1031ReportGaps(baseline.Tasks)
	if recording != "" {
		output, err := json.MarshalIndent(baseline, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		// O_EXCL keeps every measurement immutable; reruns use a new result path.
		f, err := os.OpenFile(recording, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(append(output, '\n')); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Group only report-provided round values; missing values remain null.
func b1031ReportGaps(tasks []b1031Measurement) (map[string]any, []string) {
	grouped := map[string]map[string]any{}
	missingReReview, missingRounds, missingRisk := false, false, false
	for _, task := range tasks {
		risk := fmt.Sprint(task.Risk)
		if grouped[risk] == nil {
			grouped[risk] = map[string]any{}
		}
		var report map[string]any
		_ = json.Unmarshal(task.Report, &report)
		byRisk, _ := report["roundsByRisk"].(map[string]any)
		rounds, measured := byRisk[risk].(map[string]any)
		if !measured || len(rounds) == 0 {
			grouped[risk][task.Task] = nil
			missingRisk = true
		} else {
			grouped[risk][task.Task] = rounds
		}
		fixed, ok := task.FixRounds.(map[string]any)
		if !ok || len(fixed) == 0 {
			missingRounds = true
		}
		if task.ReReviewCount == nil {
			missingReReview = true
		}
	}
	byRisk := map[string]any{}
	for risk, tasks := range grouped {
		present := false
		for _, rounds := range tasks {
			if rounds != nil {
				present = true
			}
		}
		if present {
			byRisk[risk] = tasks
		} else {
			byRisk[risk] = nil
		}
	}
	gaps := []string{}
	if missingReReview {
		gaps = append(gaps, "report has no per-task reReviewCount; null is not zero")
	}
	if missingRisk {
		gaps = append(gaps, "risk is frozen task metadata; report has no rounds-by-risk field")
	}
	if missingRounds {
		gaps = append(gaps, "adaptive reviews yielded empty report.fix_rounds; rounds by risk unavailable")
	}
	return byRisk, gaps
}

func b1031Flow(t *testing.T, bin string, task b1031Task) b1031Measurement {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(root, "bin")
	repo := filepath.Join(root, "repo")
	for _, dir := range []string{fake, repo} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"claude": b553Claude, "gh": "#!/bin/sh\nprintf '[]\\n'\n", "security": "#!/bin/sh\nexit 1\n", "op": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(fake, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(fake, "mode"), []byte("approve\n"), 0644); err != nil {
		t.Fatal(err)
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	goBin, err = filepath.EvalSymlinks(goBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(goBin, filepath.Join(fake, "go")); err != nil {
		t.Fatal(err)
	}
	b1322HostGoCache(t)
	env := []string{}
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "HOME", "PATH", "CODE_FORGE_RUN_ID", "CODE_FORGE_BASELINE_OUT", "CODE_FORGE_TEST_RUN", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GOTOOLCHAIN", "GOFLAGS":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home, "PATH="+fake+":/usr/bin:/bin:/usr/sbin:/sbin", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GOTOOLCHAIN=local", "GOFLAGS=-trimpath", "CODE_FORGE_KEY_BACKEND=file", "CODE_FORGE_KEY_JEV=", "CODE_FORGE_TEST_QUEUE=off", "CODE_FORGE_NO_ERROR_LOG=1")
	call := func(program string, args ...string) ([]byte, error) {
		cmd := testexec.Command(t, program, args...)
		cmd.Dir, cmd.Env = repo, env
		return cmd.CombinedOutput()
	}
	must := func(program string, args ...string) []byte {
		t.Helper()
		out, err := call(program, args...)
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", program, args, err, out)
		}
		return out
	}
	write("go.mod", "module frozen/task\n\ngo 1.22\n")
	write("task.go", task.Before)
	write("task_test.go", task.HiddenTest)
	write(".gitignore", ".code-forge/\n")
	write(".code-forge.yml", fmt.Sprintf(`version: 1
project:
  slug: baseline-b1031
provider: anthropic
engine: auto
levels:
  L0: {model: claude-haiku-4-5-20251001}
  L1: {model: claude-sonnet-5}
  L2: {model: claude-opus-5-5}
  L3: {model: claude-fable-5-1}
system1:
  fallback: rules
review:
  min_tokens_out: 40
land:
  min_free_gb: 0
gates:
  test: [go, test, ., -run, '^%s$', -count=1, -p, '2']
  lint: null
  types: null
  format: null
`, task.TestName))
	must("git", "-c", "init.defaultBranch=baseline", "init", "-q")
	must("git", "config", "user.name", "Baseline")
	must("git", "config", "user.email", "baseline@example.invalid")
	must("git", "config", "commit.gpgsign", "false")
	must("git", "add", ".")
	must("git", "commit", "-qm", "frozen input")
	run := "r-b1031-" + strings.ToLower(task.ID)
	must(bin, "run", "start", "--cwd", ".", "--run", run, "--mode", "brief")
	ended := false
	t.Cleanup(func() {
		if !ended {
			if _, err := call(bin, "run", "end", "--run", run); err != nil {
				_, _ = call(bin, "block", "stop", "B1", "--run", run, "--reason", "baseline test cleanup")
				if out, err := call(bin, "run", "end", "--run", run); err != nil {
					t.Errorf("baseline cleanup: %v %s", err, out)
				}
			}
		}
	})
	if err := os.MkdirAll(filepath.Join(repo, ".code-forge"), 0755); err != nil {
		t.Fatal(err)
	}
	write(".code-forge/brief.md", task.Brief)
	acceptance, _ := json.Marshal([]map[string]any{{"clause": task.Brief, "tests": []string{"task_test.go:" + task.TestName}}})
	write(".code-forge/acceptance.json", string(acceptance))
	must(bin, "block", "open", "B1", "--run", run, "--level", "L1", "--owned", "task.go", "--acceptance", ".code-forge/acceptance.json", "--tests", "task_test.go")
	red, redErr := call(goBin, "test", ".", "-run", "^"+task.TestName+"$", "-count=1", "-p", "2")
	if redErr == nil || !strings.Contains(string(red), "--- FAIL: "+task.TestName) {
		t.Fatalf("frozen task must fail by assertion before candidate: %v\n%s", redErr, red)
	}
	must(bin, "spawn", "--level", "L1", "--role", "coder", "--brief", ".code-forge/brief.md", "--run", run, "--block", "B1")
	write("task.go", task.After)
	must(bin, "review-file", "task.go", "--block", "B1", "--run", run)
	reviewed := must(bin, "review-file", "--wait-block", "B1", "--run", run, "--max", "60s")
	if !strings.Contains(string(reviewed), `"outcome":"approved"`) {
		t.Fatalf("review not approved: %s", reviewed)
	}
	must(bin, "gates", "run", "--run", run, "--block", "B1")
	must(bin, "block", "close", "B1", "--run", run)
	must("git", "add", "task.go")
	must("git", "commit", "-qm", task.ID+": scripted candidate")
	must(bin, "run", "end", "--run", run)
	ended = true
	raw := must(bin, "report", "--slug", "baseline-b1031", "--json")
	var report struct {
		Costs     []map[string]any `json:"cost_per_block"`
		FixRounds any              `json:"fix_rounds"`
	}

	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("report JSON: %v\n%s", err, raw)
	}
	if len(report.Costs) != 1 {
		t.Fatalf("expected one reported task: %s", raw)
	}
	cost := report.Costs[0]
	if cost["completed"] != true || cost["wallMs"] == nil || cost["reviewTimeMs"] == nil || cost["totalUsd"] == nil {
		t.Fatalf("required actual report metrics missing: %s", raw)
	}
	t.Logf("%s red→green; wallMs=%v reviewTimeMs=%v totalUsd=%v", task.TestName, cost["wallMs"], cost["reviewTimeMs"], cost["totalUsd"])
	return b1031Measurement{Task: task.ID, Risk: task.Risk, TestName: task.TestName, WallMs: cost["wallMs"], ReviewTimeMs: cost["reviewTimeMs"], USD: cost["totalUsd"], FixRounds: report.FixRounds, ReReviewCount: cost["reReviewCount"], Report: json.RawMessage(raw)}
}
