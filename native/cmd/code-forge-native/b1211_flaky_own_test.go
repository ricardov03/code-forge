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

// b1211Helper is a real Go test helper in the fixture module: the test named
// by B1211_FLAKY fails on its first run only. It counts its runs in a file
// under B1211_COUNTER (a temp dir), so the flake is deterministic: run 1
// fails, every later run (the gate's reruns) passes.
const b1211Helper = `package a

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func flakyOnce(t *testing.T) {
	if os.Getenv("B1211_FLAKY") != t.Name() {
		return
	}
	file := filepath.Join(os.Getenv("B1211_COUNTER"), t.Name())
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

// b1211New is the block's own new test file (added after the base commit).
const b1211New = `package a

import "testing"

func TestNew(t *testing.T) { flakyOnce(t) }
`

// newB1211Fix is a gate fixture whose test gate is the real go test: the
// base commit holds TestOld, the block adds TestNew, and the run's block
// records its base commit.
func newB1211Fix(t *testing.T) b798Fix {
	t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain on PATH")
	}
	cache, err := testexec.Command(t, real, "env", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The gate process runs with a fixture HOME; keep the warm build cache.
	t.Setenv("GOCACHE", strings.TrimSpace(string(cache)))
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "")
	t.Setenv("B1211_COUNTER", t.TempDir())
	base := map[string]string{
		"go.mod":           "module example.invalid/m\n\ngo 1.22\n",
		"a/a.go":           "package a\n",
		"a/helper_test.go": b1211Helper,
		"README.md":        "# m\n",
	}
	gates := map[string]any{"test": []string{real, "test", "./...", "-count=1"}, "lint": nil, "rerun_failed": 1}
	f := newB667GateFixtureOn(t, base, gates, map[string]*string{"a/new_test.go": b667Body(b1211New)})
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
	state["blocks"].(map[string]any)["B1"].(map[string]any)["base_sha"] = strings.TrimSpace(string(sha))
	data, _ = json.Marshal(state)
	b667WriteFile(t, runFile, string(data))
	return b798Fix{f, filepath.Join(f.home, "b798-reruns.log"), real}
}

// B1211: a test that fails once and passes its reruns turns the gate red
// when it is one of the block's own changed tests (a test file in the
// block's diff against its base), and the red names the test as flaky. A
// test outside the block's change keeps B798: green with a WARN.
func TestB1211FlakyOwnTestIsRed(t *testing.T) {
	t.Run("own changed test is red", func(t *testing.T) {
		f := newB1211Fix(t)
		t.Setenv("B1211_FLAKY", "TestNew")
		code, out, errText := b988Gates(t, f)
		if code == 0 || out["allOk"] != false {
			t.Fatalf("gates = %d %v; want red; stderr %s", code, out, errText)
		}
		r := b798TestGate(t, out)
		if r["ok"] != false || r["flaky"] != nil || !reflect.DeepEqual(r["flaky_own"], []any{"TestNew"}) || r["reason"] != "flaky-own-test" {
			t.Fatalf("test gate %v", r)
		}
		if msg, _ := r["message"].(string); !strings.Contains(msg, "TestNew") || !strings.Contains(msg, "flaky") {
			t.Fatalf("message %q must name TestNew as flaky", msg)
		}
		if !strings.Contains(errText, "flaky test TestNew") || !strings.Contains(errText, "the gate is red") {
			t.Fatalf("stderr must name the flaky own test and the red: %q", errText)
		}
		if strings.Contains(errText, "WARN flaky test TestNew") {
			t.Fatalf("an own flaky test was only warned: %q", errText)
		}
		if rows := b798Rows(t, f.home, "test.flaky_own"); len(rows) != 1 || rows[0]["test"] != "TestNew" || rows[0]["block"] != "B1" {
			t.Fatalf("test.flaky_own rows %v", rows)
		}
		if rows := b798Rows(t, f.home, "test.flaky"); len(rows) != 0 {
			t.Fatalf("an own flaky test was listed as a warn-only flake: %v", rows)
		}
	})
	t.Run("own changed test is red under --changed", func(t *testing.T) {
		f := newB1211Fix(t)
		t.Setenv("B1211_FLAKY", "TestNew")
		code, out, errText := f.gates(t)
		r := b798TestGate(t, out)
		if code == 0 || out["allOk"] != false || !reflect.DeepEqual(r["flaky_own"], []any{"TestNew"}) || !strings.Contains(errText, "flaky test TestNew") {
			t.Fatalf("gates = %d %v; stderr %s", code, out, errText)
		}
	})
	t.Run("test outside the change warns", func(t *testing.T) {
		f := newB1211Fix(t)
		t.Setenv("B1211_FLAKY", "TestOld")
		code, out, errText := b988Gates(t, f)
		if code != 0 || out["allOk"] != true {
			t.Fatalf("gates = %d %v; want green; stderr %s", code, out, errText)
		}
		r := b798TestGate(t, out)
		if r["ok"] != true || !reflect.DeepEqual(r["flaky"], []any{"TestOld"}) || r["flaky_own"] != nil {
			t.Fatalf("test gate %v", r)
		}
		if !strings.Contains(errText, "gates: WARN flaky test TestOld (example.invalid/m/a)") {
			t.Fatalf("no WARN line: %q", errText)
		}
		if rows := b798Rows(t, f.home, "test.flaky_own"); len(rows) != 0 {
			t.Fatalf("test.flaky_own rows %v", rows)
		}
	})
	t.Run("no base commit keeps the warn", func(t *testing.T) {
		f := newB1211Fix(t)
		runFile := filepath.Join(f.home, ".code-forge", "runs", "fixture.json")
		data, _ := os.ReadFile(runFile)
		state := map[string]any{}
		if err := json.Unmarshal(data, &state); err != nil {
			t.Fatal(err)
		}
		delete(state["blocks"].(map[string]any)["B1"].(map[string]any), "base_sha")
		data, _ = json.Marshal(state)
		b667WriteFile(t, runFile, string(data))
		t.Setenv("B1211_FLAKY", "TestNew")
		code, out, errText := b988Gates(t, f)
		if code != 0 || out["allOk"] != true || !strings.Contains(errText, "WARN flaky test TestNew") {
			t.Fatalf("gates = %d %v; stderr %s", code, out, errText)
		}
	})
}
