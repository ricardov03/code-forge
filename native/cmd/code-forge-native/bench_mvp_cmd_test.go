package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	benchmvp "github.com/ricardov03/code-forge/native/bench/mvp"
)

func TestB1069BenchMVPCommand(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	corpus := filepath.Join(root, "corpus")
	brief := "Build a zero-dependency MVP.\n"
	hash := func(b string) string { s := sha256.Sum256([]byte(b)); return hex.EncodeToString(s[:]) }
	id := "minimal-" + hash(brief)[:12]
	dir := filepath.Join(corpus, id)
	if err := os.MkdirAll(filepath.Join(dir, "hidden"), 0700); err != nil {
		t.Fatal(err)
	}
	suite := "package main\nfunc main(){}\n"
	write := func(p, s string) {
		t.Helper()
		if e := os.WriteFile(p, []byte(s), 0700); e != nil {
			t.Fatal(e)
		}
	}
	write(filepath.Join(dir, "brief.md"), brief)
	write(filepath.Join(dir, "hidden", "accept.go"), suite)
	b, _ := json.Marshal(benchmvp.Manifest{SchemaVersion: 1, ID: id, BriefSHA256: hash(brief), SuiteSHA256: hash(suite)})
	write(filepath.Join(dir, "manifest.json"), string(b))
	driver := filepath.Join(root, "driver")
	write(driver, "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0.5,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"ls\"}'\n")
	out := filepath.Join(root, "0.33.0.json")
	args := []string{"--corpus", corpus, "--id", id, "--driver", driver, "--version", "0.33.0", "--out", out}
	if code := runBenchMVP(args); code != 0 {
		t.Fatalf("command exit %d", code)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var d benchmvp.Document
	if err = json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if d.Version != "0.33.0" || len(d.Runs) != 1 || d.Runs[0].Outcome != "passed" || d.Summary.Valid != 1 || d.Summary.Passed != 1 || d.Summary.FirstPassRate == nil || *d.Summary.FirstPassRate != 1 {
		t.Fatalf("bad release record: %+v", d)
	}
	if code := runBenchMVP(args); code != 2 {
		t.Fatalf("overwrite accepted: %d", code)
	}
	after, _ := os.ReadFile(out)
	if string(after) != string(data) {
		t.Fatal("existing result changed")
	}
	for _, tc := range []struct{ flag, value, want string }{
		{"version", "../bad", "version, driver"},
		{"driver", "", "version, driver"},
		{"timeout", "0s", "positive"},
		{"timeout", "49h", "positive"},
		{"id", "missing", "unknown brief id"},
		{"unknown", "x", "unknown"},
	} {
		candidate := []string{"--corpus", corpus, "--id", id, "--driver", driver, "--version", "0.33.0", "--out", filepath.Join(t.TempDir(), "0.33.0.json")}
		found := false
		for i := 0; i < len(candidate); i += 2 {
			if candidate[i] == "--"+tc.flag {
				found = true
				if tc.value == "" {
					candidate = append(candidate[:i], candidate[i+2:]...)
				} else {
					candidate[i+1] = tc.value
				}
				break
			}
		}
		if !found {
			candidate = append(candidate, "--"+tc.flag, tc.value)
		}
		capture, err := os.CreateTemp(t.TempDir(), "stderr")
		if err != nil {
			t.Fatal(err)
		}
		previous := os.Stderr
		os.Stderr = capture
		code := runBenchMVP(candidate)
		os.Stderr = previous
		if err = capture.Close(); err != nil {
			t.Fatal(err)
		}
		message, err := os.ReadFile(capture.Name())
		if err != nil {
			t.Fatal(err)
		}
		if code != 2 || !strings.Contains(string(message), tc.want) {
			t.Errorf("args %v: exit %d, stderr %s", candidate, code, message)
		}
	}
	if code := runBenchMVP([]string{"--help"}); code != 0 {
		t.Errorf("help exit %d", code)
	}
	if code := runBenchMVP([]string{"--corpus", corpus, "--list"}); code != 0 {
		t.Errorf("list exit %d", code)
	}
}
