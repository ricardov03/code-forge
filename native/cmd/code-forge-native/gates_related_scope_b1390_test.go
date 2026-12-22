package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// TestB1390PlainRelatedGatesRunVetsBlockDelta: a plain run of a small block
// with a declared test file keeps related test scope and vets its changed
// sources. With no delta, the types gate still skips its empty selection.
func TestB1390PlainRelatedGatesRunVetsBlockDelta(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	repo, home, log := filepath.Join(root, "repo"), filepath.Join(root, "home"), filepath.Join(root, "calls.log")
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	vet, runner := filepath.Join(root, "bin", "vet"), filepath.Join(root, "bin", "run-suite")
	write(vet, b1387Vet, 0755)
	write(runner, "#!/bin/sh\necho \"TEST $#\" >> \"$B1387_LOG\"\n", 0755)
	config, _ := json.Marshal(map[string]any{"gates": map[string]any{
		"test": []string{runner, "{test_files}"}, "lint": nil, "types": []string{vet, "--vet", "{changed_files}"}, "format": nil, "rerun_failed": 0,
	}})
	write(filepath.Join(repo, ".code-forge.yml"), string(config), 0600)
	write(filepath.Join(repo, "go.mod"), "module fixture\n\ngo 1.21\n", 0600)
	for i := 0; i < 2; i++ {
		write(filepath.Join(repo, "pkg", fmt.Sprintf("f%02d.go", i)), fmt.Sprintf("package pkg\n\nfunc F%02d() int { return %d }\n", i, i), 0600)
	}
	write(filepath.Join(repo, "pkg", "f00_test.go"), "package pkg\n\nimport \"testing\"\n\nfunc TestF00(t *testing.T) { F00() }\n", 0600)
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "base")
	git("checkout", "-qb", "block")
	block := map[string]any{"status": "open", "kind": "code", "base_branch": "main", "owned_files": []string{"pkg/"}, "test_files": []string{"pkg/f00_test.go"}}
	data, _ := json.Marshal(map[string]any{"run_id": "fixture", "workspace": repo, "status": "active", "project": "fixture", "blocks": map[string]any{"B1": block}})
	write(filepath.Join(home, ".code-forge", "runs", "fixture.json"), string(data), 0600)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	gatesRun := func() (int, string, string) {
		t.Helper()
		_ = os.Remove(log)
		encoded, _ := json.Marshal([]string{"gates", "run", "--run", "fixture", "--block", "B1", "--json"})
		cmd := testexec.Slow(t, exe, "-test.run=^TestGatesProcess$")
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "HOME="+home, "GOCACHE="+strings.TrimSpace(string(cache)), "GOFLAGS=", "GOTOOLCHAIN=local", "B1387_LOG="+log,
			"CODE_FORGE_NO_ERROR_LOG=1", "CODE_FORGE_TEST_QUEUE=off", "CODE_FORGE_NODE=/nonexistent-code-forge-node", "CF_GATES_PROCESS=1", "CF_GATES_ARGS="+string(encoded))
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			e, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatal(err)
			}
			code = e.ExitCode()
		}
		calls, _ := os.ReadFile(log)
		return code, string(out), string(calls)
	}
	type gate struct {
		Gate, Scope, Reason string
		Stdout, Stderr      string
		OK, Skipped         bool
	}
	parse := func(out string) (bool, map[string]gate) {
		t.Helper()
		start := strings.Index(out, "{")
		var result struct {
			AllOK   bool `json:"allOk"`
			Results []gate
		}
		if start < 0 || json.NewDecoder(strings.NewReader(out[start:])).Decode(&result) != nil {
			t.Fatalf("gate JSON: %s", out)
		}
		byName := map[string]gate{}
		for _, g := range result.Results {
			byName[g.Gate] = g
		}
		return result.AllOK, byName
	}

	// Boundary: an empty block delta still skips the types gate.
	code, out, calls := gatesRun()
	allOK, results := parse(out)
	if types := results["types"]; code != 0 || !allOK || !types.OK || !types.Skipped || types.Scope != "related" || types.Reason != "no_tests_selected" || strings.Count(calls, "VET ") != 0 {
		t.Fatalf("empty-delta types gate must skip without invoking vet: exit=%d allOk=%v types=%+v calls=%q out=%s", code, allOK, types, calls, out)
	}

	// Green: the changed file is vet-clean.
	write(filepath.Join(repo, "pkg", "f00.go"), "package pkg\n\nimport \"fmt\"\n\nfunc F00() string { return fmt.Sprintf(\"%d\", 1) }\n", 0600)
	code, out, calls = gatesRun()
	allOK, results = parse(out)
	if code != 0 || !allOK {
		t.Fatalf("green plain run: exit=%d allOk=%v calls=%q out=%s", code, allOK, calls, out)
	}
	if types := results["types"]; !types.OK || types.Skipped || types.Scope != "related" || types.Reason != "" {
		t.Fatalf("types gate on the green run: %+v out=%s", types, out)
	}
	if want := "VET --vet pkg/f00.go\n"; !strings.Contains(calls, want) || strings.Count(calls, "VET ") != 1 {
		t.Fatalf("types gate must get exactly the block delta %q, calls=%q", want, calls)
	}
	if test := results["test"]; !test.OK || test.Skipped || strings.Count(calls, "TEST 1\n") != 1 {
		t.Fatalf("test gate must run once with its one related test: %+v calls=%q", test, calls)
	}

	// Red: the changed file has a vet error (wrong Sprintf verb).
	write(filepath.Join(repo, "pkg", "f00.go"), "package pkg\n\nimport \"fmt\"\n\nfunc F00() string { return fmt.Sprintf(\"%d\", \"one\") }\n", 0600)
	code, out, calls = gatesRun()
	allOK, results = parse(out)
	if code == 0 || allOK {
		t.Fatalf("vet error must make the plain run red: exit=%d allOk=%v out=%s", code, allOK, out)
	}
	if types := results["types"]; types.OK || types.Skipped {
		t.Fatalf("types gate must fail on the vet error: %+v out=%s", types, out)
	}
	types := results["types"]
	diagnostic := types.Stderr + types.Stdout
	if !regexp.MustCompile(`pkg/f00\.go:5:[0-9]+: fmt\.Sprintf format %d has arg "one" of wrong type string`).MatchString(diagnostic) {
		t.Fatalf("types gate must report the Sprintf vet diagnostic at pkg/f00.go line 5: stdout=%q stderr=%q", types.Stdout, types.Stderr)
	}
	if want := "VET --vet pkg/f00.go\n"; !strings.Contains(calls, want) || strings.Count(calls, "VET ") != 1 {
		t.Fatalf("red types gate must vet exactly the changed file %q, calls=%q", want, calls)
	}
}
