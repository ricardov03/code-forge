package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB995SignedGoGuard(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		b462Write(t, filepath.Join(repo, "go.mod"), []byte("module example.invalid/guard\n\ngo 1.22\n"), 0644)
		b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package guard\nfunc Value()int{return 1}\n"), 0644)
		b462Write(t, filepath.Join(repo, "lib/value_test.go"), []byte("package guard\nimport \"testing\"\nfunc TestGuard(t *testing.T){if Value()!=1{t.Fatal(\"value\")}}\n"), 0644)
		b827Commit(t, repo, "guard base")
		b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package guard\n// unchanged behaviour\nfunc Value()int{return 1}\n"), 0644)
	})
	code, out, e := b827Call(t, home, repo, b827Args("lib/value_test.go")...)
	var result map[string]any
	if json.Unmarshal([]byte(out), &result) != nil || code != 0 || result["guard"] != true || result["red"] != "GUARD" || result["green"] != "GREEN" || result["proven"] != false {
		t.Fatalf("guard %d %s %s", code, out, e)
	}
	rows := b827Rows(t, home, repo)
	if len(rows) != 1 || !strings.Contains(rows[0], `"guard":true`) || !strings.Contains(rows[0], `"proven":false`) {
		t.Fatalf("signed guard: %v", rows)
	}
}

func TestB995LaneReviewGoProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	repo := t.TempDir()
	b462Git(t, repo, "init", "-q")
	b462Write(t, filepath.Join(repo, "value_test.go"), []byte("base"), 0644)
	b827Commit(t, repo, "base")
	base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
	b462Write(t, filepath.Join(repo, "value_test.go"), []byte("tip"), 0644)
	b827Commit(t, repo, "B995: test change")
	log := filepath.Join(t.TempDir(), "calls")
	fake := filepath.Join(t.TempDir(), "code-forge")
	b462Write(t, fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$C31_CALLS\"\nprintf '%s\\n' '{\"ok\":true}'\n"), 0755)
	script, err := filepath.Abs("../../../plans/tools/forge/p4/lane-review.sh")
	if err != nil {
		t.Fatal(err)
	}
	// B1121 moved signed proof to the explicit pre-close lane step.
	cmd := testexec.Command(t, "sh", script, repo, base, "--proof-only", "--block", "B995")
	cmd.Env = append(os.Environ(), "CODE_FORGE="+fake, "CODE_FORGE_PROOF_RUN=r-lane", "C31_CALLS="+log)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("lane proof: %s %v", out, err)
	}
	calls, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(calls), "proof red-green B995 --run r-lane --test value_test.go") {
		t.Fatalf("Go proof not called: %s %v", calls, err)
	}
}
