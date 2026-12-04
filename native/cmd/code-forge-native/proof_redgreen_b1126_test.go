package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1126Tool(t *testing.T) string {
	t.Helper()
	tool := filepath.Join(t.TempDir(), "cf-redgreen")
	cmd := testexec.Slow(t, "go", "build", "-trimpath", "-o", tool, "../cf-redgreen")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build tool: %v %s", err, out)
	}
	return tool
}

func b1126Proof(t *testing.T, tool string, checkEnv, missingRequirement bool) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	tipMod := "module example.invalid/proof\n\ngo 1.22\n\nrequire example.invalid/extra v1.2.3\nreplace example.invalid/extra => ./deps\n"
	if missingRequirement {
		tipMod = strings.ReplaceAll(tipMod, "require example.invalid/extra v1.2.3\n", "")
	}
	tipSum := "example.invalid/unused v1.0.0 h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0644) }
		w("lib/go.mod", "module example.invalid/proof\n\ngo 1.22\n")
		w("lib/deps/go.mod", "module example.invalid/extra\n\ngo 1.22\n")
		w("lib/deps/value.go", "package actual\ntype Number int\n")
		w("lib/vendor/modules.txt", "") // The tip requirement is absent from the base vendor tree.
		b827Commit(t, repo, "base without extra requirement")
		w("lib/go.mod", tipMod)
		w("lib/go.sum", tipSum)
		w("lib/added/value.go", "package value\nimport \"example.invalid/extra\"\nfunc Value() actual.Number { return 7 }\nvar Inferred = actual.Number(7)\n")
		w("lib/added/value_test.go", "package value\nimport \"testing\"\nfunc TestAdded(t *testing.T) { if Value()!=7 || Inferred!=7 {t.Fatal(\"tip API absent\")} }\n")
	})
	base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
	log := ""
	if checkEnv {
		realGo, err := exec.LookPath("go")
		if err != nil {
			t.Fatal(err)
		}
		shim := t.TempDir()
		log = filepath.Join(shim, "calls")
		script := "#!/bin/sh\nprintf '%s|%s|%s|%s|%s|%s\\n' \"$GOFLAGS\" \"$GOPROXY\" \"$GOSUMDB\" \"$GOWORK\" \"$GOTOOLCHAIN\" \"$*\" >> '" + log + "'\nexec '" + realGo + "' \"$@\"\n"
		b462Write(t, filepath.Join(shim, "go"), []byte(script), 0755)
		t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GOFLAGS", "-mod=mod -modfile="+filepath.Join(repo, "untrusted.mod"))
		t.Setenv("GOPROXY", "https://must-not-resolve.invalid")
		t.Setenv("GOSUMDB", "sum.golang.org")
		t.Setenv("GOWORK", filepath.Join(repo, "absent.work"))
		if missingRequirement {
			t.Setenv("GOFLAGS", "-mod=mod")
			t.Setenv("GOWORK", "off")
		}
	}
	cmd := testexec.Slow(t, tool, "--base", base, "lib/added/value_test.go")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if !missingRequirement && (err != nil || !strings.Contains(string(out), "cf-redgreen: PROVEN")) {
		t.Errorf("offline maintainer proof: %v %s", err, out)
	}
	if missingRequirement && (err == nil || !strings.Contains(string(out), "cf-redgreen: RED_INVALID")) {
		t.Errorf("unlisted module resolved: %v %s", err, out)
	}
	code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/added/value_test.go")...)
	var got struct {
		Proven         bool
		RedKind        string `json:"red_kind"`
		Classification string
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("proof JSON: %v %d %s %s", err, code, stdout, stderr)
	}
	if !missingRequirement && (code != 0 || !got.Proven || got.RedKind != "stub" || got.Classification != "new_package") {
		t.Errorf("offline product proof: %d %s %s", code, stdout, stderr)
	}
	if missingRequirement && (code == 0 || got.Proven || !strings.Contains(stdout, `"red":"RED_INVALID"`)) {
		t.Errorf("unlisted module resolved: %d %s %s", code, stdout, stderr)
	}
	for rel, want := range map[string]string{"lib/go.mod": tipMod, "lib/go.sum": tipSum} {
		data, err := os.ReadFile(filepath.Join(repo, rel))
		if err != nil || string(data) != want {
			t.Errorf("tip input changed %s: %v %q", rel, err, data)
		}
	}
	if checkEnv {
		calls, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		sawTest, sawList := false, false
		for _, line := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
			fields := strings.SplitN(line, "|", 6)
			if len(fields) != 6 {
				t.Fatalf("bad Go observation %q", line)
			}
			if fields[0] != "-trimpath -mod=readonly" || fields[1] != "off" || fields[2] != "off" || fields[3] != "off" || fields[4] != "local" {
				t.Errorf("ambient Go environment used: %s", line)
			}
			sawTest = sawTest || strings.HasPrefix(fields[5], "test ")
			sawList = sawList || strings.HasPrefix(fields[5], "list ")
		}
		if !sawTest || !sawList {
			t.Errorf("missing build/discovery observations: %s", calls)
		}
	}
}

func TestB1126GoProofTipModulesOffline(t *testing.T) {
	tool := b1126Tool(t)
	t.Run("tip-only-module", func(t *testing.T) { b1126Proof(t, tool, false, false) })
	t.Run("missing-requirement", func(t *testing.T) { b1126Proof(t, tool, false, true) })
}

func TestB1126GoProofPinnedEnvironment(t *testing.T) {
	tool := b1126Tool(t)
	t.Run("tip-only-module", func(t *testing.T) { b1126Proof(t, tool, true, false) })
	t.Run("missing-requirement", func(t *testing.T) { b1126Proof(t, tool, true, true) })
}
