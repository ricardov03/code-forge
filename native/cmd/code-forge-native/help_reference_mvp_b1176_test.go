package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/mvp"
)

// Each example gets its own signed fixture. Owner-only commands use the same
// terminal seam as their behavioural tests; no approval is bypassed in product.
func helpRefMVPExample(t *testing.T, args string) (code int, stdout, stderr string) {
	t.Helper()
	t.Run("signed "+args, func(t *testing.T) {
		t.Setenv("CODE_FORGE_RUN_ID", "")
		fields := strings.Fields(strings.ReplaceAll(args, "{run}", "r-design"))
		var home, repo, event string
		switch fields[1] {
		case "release":
			home, repo, _ = b848Setup(t, "test -f CHANGELOG.md")
			event = "mvp.released"
		case "next":
			home, repo = b849Setup(t)
			event = "mvp.next"
		case "status", "drop":
			home, repo = b846Start(t, 24, []mvp.Story{{Block: "B1", Moscow: "Must", EstimateMin: 60}, {Block: "B2", Moscow: "Could", EstimateMin: 240}})
			event = "mvp.approved"
			if fields[1] == "drop" {
				event = "mvp.scope_drop"
			}
		case "start":
			home, repo = b850Setup(t)
			event = "mvp.approved"
		case "cut":
			home, repo = b850Setup(t)
		case "approve":
			home, repo, _ = b844Setup(t)
			event = "mvp.approved"
		default:
			t.Fatalf("unknown MVP fixture: %s", args)
		}
		code, stdout, stderr = runCaptured(t, fields...)
		if code != 0 || stderr != "" {
			t.Fatalf("success example: exit %d stdout=%s stderr=%s", code, stdout, stderr)
		}
		if event != "" && len(b844Rows(t, home, event)) != 1 {
			t.Fatalf("expected one signed %s row", event)
		}
		normalizer := &helpRefSandbox{home: home, repo: repo, run: "r-design", tmp: filepath.Dir(home), pkg: filepath.Join(home, "unused-package"), outside: filepath.Join(home, "unused-outside")}
		stdout = normalizer.normalize(stdout)
	})
	return
}

// Compare actual command behaviour to every recorded success, including values
// and JSON types. A refusal or help-only example cannot satisfy this contract.
func TestB1176MVPSuccessReferences(t *testing.T) {
	b613Env(t)
	rec := helpRefLoad()
	for _, verb := range []string{"cut", "approve", "start", "status", "drop", "release", "next"} {
		t.Run(verb, func(t *testing.T) {
			name := "mvp " + verb
			var examples []helpRefExample
			for _, ex := range helpRefs[name].examples {
				if ex.state == "mvp" {
					examples = append(examples, ex)
				}
			}
			if len(examples) != 1 {
				t.Fatalf("%s needs one executed success example, got %d", name, len(examples))
			}
			ex := examples[0]
			// Use the same execution path as B801, so reverting its fixture support
			// makes this regression fail rather than silently recording refusals.
			sandbox := &helpRefSandbox{}
			code, stdout, stderr := sandbox.exec(t, ex.state, ex.args)
			want, ok := helpRefFind(rec, name, ex.args)
			if !ok || code != 0 || want.Exit != 0 || helpRefTrim(stdout) != want.Out || stderr != "" {
				t.Fatalf("%s: exit=%d recorded=%+v stdout=%s stderr=%s", name, code, want, stdout, stderr)
			}
			if strings.Contains(ex.args, "--json") {
				shape, ok := helpRefShape(stdout)
				if !ok || !reflect.DeepEqual(shape, rec.Commands[name].JSON) {
					t.Fatalf("%s success shape=%+v recorded=%+v", name, shape, rec.Commands[name].JSON)
				}
			}
		})
	}
	// The generated API reference must publish those same successful shapes.
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "reference", "commands.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Commands []helpRefCommand `json:"commands"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"cut", "status", "release", "next"} {
		name := "mvp " + verb
		found := false
		for _, cmd := range doc.Commands {
			if cmd.Name == name {
				found = true
				if rec.Commands[name].JSON == nil || !reflect.DeepEqual(cmd.JSON, rec.Commands[name].JSON) {
					t.Errorf("%s: published shape=%+v recorded=%+v", name, cmd.JSON, rec.Commands[name].JSON)
				}
			}
		}
		if !found {
			t.Errorf("%s missing from published reference", name)
		}
	}
}

// The MVP state must execute in a separate signed fixture, leaving the ordinary
// reference sandbox and the caller's HOME/cwd intact. This also proves the
// modified B801 execution helper independently of the reference declarations.
func TestB1176MVPSandboxExec(t *testing.T) {
	b613Env(t)
	sandbox := helpRefNewSandbox(t)
	t.Cleanup(func() { sandbox.stopWorkers(t) })
	sandbox.run = "r-design"
	beforeHome := os.Getenv("HOME")
	beforeCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := sandbox.exec(t, "mvp", "mvp status --run {run} --json")
	var status struct {
		Run    string  `json:"run"`
		Total  int     `json:"total"`
		Target float64 `json:"target_hours"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &status) != nil || status.Run != "<run>" || status.Total != 2 || status.Target != 24 {
		t.Fatalf("signed MVP sandbox: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	afterCwd, err := os.Getwd()
	if err != nil || afterCwd != beforeCwd || os.Getenv("HOME") != beforeHome {
		t.Fatalf("fixture leaked cwd/HOME: cwd=%s err=%v HOME=%s", afterCwd, err, os.Getenv("HOME"))
	}
	if dirty := sandbox.git(t, sandbox.repo, "status", "--porcelain"); dirty != "" {
		t.Fatalf("MVP fixture polluted reference sandbox: %s", dirty)
	}
}
