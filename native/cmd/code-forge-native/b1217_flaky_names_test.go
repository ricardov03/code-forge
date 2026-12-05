package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// b1217Helper is a real Go test helper, one copy per fixture package: a test
// named "<dir>/<Test>" in B1217_FLAKY (space separated) fails on its first
// run only. It counts its runs in a file under B1217_COUNTER, so the flake is
// deterministic: run 1 fails, every later run (the gate's reruns) passes.
const b1217Helper = `package %s

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func flakyOnce(t *testing.T) {
	wd, _ := os.Getwd()
	key := filepath.Base(wd) + "/" + t.Name()
	found := false
	for _, f := range strings.Fields(os.Getenv("B1217_FLAKY")) {
		found = found || f == key
	}
	if !found {
		return
	}
	file := filepath.Join(os.Getenv("B1217_COUNTER"), filepath.Base(wd)+"-"+t.Name())
	data, _ := os.ReadFile(file)
	n, _ := strconv.Atoi(string(data))
	if err := os.WriteFile(file, []byte(strconv.Itoa(n+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("first run fails")
	}
}

func TestOld(t *testing.T) { flakyOnce(t) }
`

// newB1217Fix is a real go test gate fixture with packages a and b. The base
// commit holds TestOld in each package; the block changes only a/a.go and
// b/b.go, and names both old test files as its tests, so `gates run
// --changed` takes the per-package test-names path and runs TestOld in a and
// in b. TestOld is outside the block's change (its file is not in the diff
// against the block's base commit): a flake there is the B798 WARN, not the
// B1211 red.
func newB1217Fix(t *testing.T) b798Fix {
	t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain on PATH")
	}
	cache, err := testexec.Command(t, real, "env", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCACHE", strings.TrimSpace(string(cache)))
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "")
	t.Setenv("B1217_COUNTER", t.TempDir())
	base := map[string]string{
		"go.mod":           "module example.invalid/m\n\ngo 1.22\n",
		"a/a.go":           "package a\n",
		"b/b.go":           "package b\n",
		"a/helper_test.go": strings.Replace(b1217Helper, "%s", "a", 1),
		"b/helper_test.go": strings.Replace(b1217Helper, "%s", "b", 1),
		"README.md":        "# m\n",
	}
	gates := map[string]any{"test": []string{real, "test", "./...", "-count=1"}, "lint": nil, "rerun_failed": 1}
	f := newB667GateFixtureOn(t, base, gates, map[string]*string{
		"a/a.go": b667Body("package a\n\nvar X = 1\n"),
		"b/b.go": b667Body("package b\n\nvar Y = 1\n"),
	})
	cmd := testexec.Command(t, "git", "rev-parse", "main")
	cmd.Dir = f.repo
	sha, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	runFile := filepath.Join(f.home, ".code-forge", "runs", "fixture.json")
	data, err := os.ReadFile(runFile)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	block := state["blocks"].(map[string]any)["B1"].(map[string]any)
	block["base_sha"] = strings.TrimSpace(string(sha))
	block["test_files"] = []string{"a/helper_test.go", "b/helper_test.go"}
	data, _ = json.Marshal(state)
	b667WriteFile(t, runFile, string(data))
	return b798Fix{f, filepath.Join(f.home, "b798-reruns.log"), real}
}

// B1217: on the per-package test-names path of `gates run --changed`, a test
// outside the block's change that fails once, then passes its reruns, keeps
// the B798 WARN: the top-level test result lists it in flaky and
// flaky_tests, stderr has the WARN line, and the ledger has its test.flaky
// row, as on the path without --changed. Flakes in several packages are all
// kept, with no duplicate names.
func TestB1217FlakyWarnOnChangedNamesPath(t *testing.T) {
	t.Run("one package", func(t *testing.T) {
		f := newB1217Fix(t)
		t.Setenv("B1217_FLAKY", "a/TestOld")
		code, out, errText := f.gates(t)
		if !strings.Contains(errText, "changed tests only") {
			t.Fatalf("the gate did not take the test-names path: %q", errText)
		}
		if code != 0 || out["allOk"] != true {
			t.Fatalf("gates = %d %v; want green; stderr %s", code, out, errText)
		}
		r := b798TestGate(t, out)
		if r["ok"] != true || !reflect.DeepEqual(r["flaky"], []any{"TestOld"}) || r["flaky_own"] != nil {
			t.Fatalf("test gate flaky %v (flaky_own %v)", r["flaky"], r["flaky_own"])
		}
		want := []any{map[string]any{"test": "TestOld", "packages": []any{"example.invalid/m/a"}}}
		if got := b1217Tests(r["flaky_tests"]); !reflect.DeepEqual(got, want) {
			t.Fatalf("flaky_tests %v, want %v", r["flaky_tests"], want)
		}
		if !strings.Contains(errText, "gates: WARN flaky test TestOld (example.invalid/m/a): failed, then passed 3/3 reruns") {
			t.Fatalf("no WARN line: %q", errText)
		}
		rows := b798Rows(t, f.home, "test.flaky")
		if len(rows) != 1 || rows[0]["test"] != "TestOld" || rows[0]["block"] != "B1" || !reflect.DeepEqual(rows[0]["packages"], []any{"example.invalid/m/a"}) {
			t.Fatalf("test.flaky rows %v", rows)
		}
		if rows := b798Rows(t, f.home, "test.flaky_own"); len(rows) != 0 {
			t.Fatalf("test.flaky_own rows %v", rows)
		}
		if findings := b798Findings(t, f.home, "fixture"); len(findings) != 1 || findings[0]["fingerprint"] != "flaky-test:example.invalid/m/a.TestOld" {
			t.Fatalf("findings %v", findings)
		}
	})
	t.Run("two packages merge with no duplicates", func(t *testing.T) {
		f := newB1217Fix(t)
		t.Setenv("B1217_FLAKY", "a/TestOld b/TestOld")
		code, out, errText := f.gates(t)
		if code != 0 || out["allOk"] != true || !strings.Contains(errText, "changed tests only") {
			t.Fatalf("gates = %d %v; stderr %s", code, out, errText)
		}
		r := b798TestGate(t, out)
		if !reflect.DeepEqual(r["flaky"], []any{"TestOld"}) {
			t.Fatalf("flaky %v, want one TestOld", r["flaky"])
		}
		want := []any{
			map[string]any{"test": "TestOld", "packages": []any{"example.invalid/m/a"}},
			map[string]any{"test": "TestOld", "packages": []any{"example.invalid/m/b"}},
		}
		if got := b1217Tests(r["flaky_tests"]); !reflect.DeepEqual(got, want) {
			t.Fatalf("flaky_tests %v, want %v", r["flaky_tests"], want)
		}
		for _, pkg := range []string{"a", "b"} {
			if !strings.Contains(errText, "gates: WARN flaky test TestOld (example.invalid/m/"+pkg+")") {
				t.Fatalf("no WARN line for %s: %q", pkg, errText)
			}
		}
		if rows := b798Rows(t, f.home, "test.flaky"); len(rows) != 2 {
			t.Fatalf("test.flaky rows %v", rows)
		}
		findings := b798Findings(t, f.home, "fixture")
		if len(findings) != 2 {
			t.Fatalf("findings %v", findings)
		}
		for i, pkg := range []string{"a", "b"} {
			ev, _ := findings[i]["evidence"].(map[string]any)
			rerun := strings.Join(b1217Strings(ev["rerun"]), " ")
			if findings[i]["fingerprint"] != "flaky-test:example.invalid/m/"+pkg+".TestOld" || !strings.HasSuffix(rerun, "example.invalid/m/"+pkg) {
				t.Fatalf("finding %d %v", i, findings[i])
			}
		}
	})
}

// b1217Tests keeps the test and packages of each flaky_tests entry.
func b1217Tests(v any) []any {
	list, _ := v.([]any)
	out := []any{}
	for _, item := range list {
		m, _ := item.(map[string]any)
		out = append(out, map[string]any{"test": m["test"], "packages": m["packages"]})
	}
	return out
}

func b1217Strings(v any) []string {
	list, _ := v.([]any)
	out := []string{}
	for _, item := range list {
		s, _ := item.(string)
		out = append(out, s)
	}
	return out
}
