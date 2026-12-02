package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1042TrivialNamedGate(t *testing.T) {
	f := newB667GateFixtureOn(t, b1009Base, nil, map[string]*string{"a/a.go": b667Body("package a\nvar X=1\n")})
	entry := ledger.Object{{Key: "kind", Value: "trivial"}, {Key: "acceptance", Value: []any{
		ledger.Object{{Key: "clause", Value: "new behaviour"}, {Key: "tests", Value: []any{"TestAcceptance"}}},
		ledger.Object{{Key: "clause", Value: "regression: old behaviour"}, {Key: "tests", Value: []any{"TestOld"}}},
	}}}
	listed := []string{"a/a.go", "a/a_test.go", "a/other_test.go"}
	selection, err := gatesNamesSelect(f.repo, f.repo, "B1", entry, listed, []string{"a/a.go"})
	if err != nil || selection == nil || !reflect.DeepEqual(selection.Names, []string{"TestAcceptance", "TestOld"}) {
		t.Fatalf("trivial selection includes unrelated tests: %+v %v", selection, err)
	}
	// The fake Go gate proves the review ticket exists before tests start.
	path := filepath.Join(f.home, ".code-forge/runs/fixture.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var run map[string]any
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatal(err)
	}
	b := run["blocks"].(map[string]any)["B1"].(map[string]any)
	b["kind"] = "trivial"
	b["owned_files"] = []string{"a/a.go", "a/a_test.go"}
	b["acceptance"] = runDeepMap(entry.Get("acceptance"))
	b["base_sha"], _ = gitx.Run(f.repo, "rev-parse", "HEAD")
	b["base_sha"] = strings.TrimSpace(b["base_sha"].(string))
	data, _ = json.Marshal(run)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(f.repo, ".code-forge.yml")
	data, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	gates := cfg["gates"].(map[string]any)
	original := gates["test"].([]any)[0].(string)
	wrapper := filepath.Join(t.TempDir(), "go")
	script := "#!/bin/sh\nif [ \"$1\" = test ]; then\n found=false\n for ticket in .code-forge/queue/*.json; do [ -f \"$ticket\" ] && found=true; done\n $found || exit 17\nfi\nexec " + original + " \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	gates["test"] = []string{wrapper, "test", "./...", "-count=1"}
	data, _ = json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	code, out := b1009Gate(t, f)
	if code != 0 {
		t.Fatalf("parallel gate %d: %s", code, out)
	}
	if !reflect.DeepEqual(f.done(t)["test_names"], []any{"TestAcceptance", "TestOld"}) {
		t.Fatal(f.done(t))
	}
	// A red named test keeps gate.done red while the already queued review is independent.
	redScript := strings.Replace(script, "exec "+original, "if [ \"$1\" = test ]; then echo '--- FAIL: TestOld'; exit 1; fi\nexec "+original, 1)
	if err := os.WriteFile(wrapper, []byte(redScript), 0700); err != nil {
		t.Fatal(err)
	}
	code, out = b1009Gate(t, f)
	if code == 0 || !strings.Contains(out, "TestOld") || f.done(t)["all_ok"] != false {
		t.Fatalf("red named gate lost: %d %s", code, out)
	}
	// A missing named regression refuses before broadening to package tests.
	entry.Set("acceptance", []any{ledger.Object{{Key: "clause", Value: "new"}, {Key: "tests", Value: []any{"TestAcceptance"}}}})
	if _, err := gatesNamesSelect(f.repo, f.repo, "B1", entry, listed, []string{"a/a.go"}); err == nil {
		t.Fatal("missing regression accepted")
	}
}
