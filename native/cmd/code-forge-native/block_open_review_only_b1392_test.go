package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/state"
)

func TestB1392ReviewOnlyOpenSkipsBaseCICheck(t *testing.T) {
	f := landCIBatch(t, landCIOn, "", "")
	gh := landCIFakeGh(t, "", nil)
	// The staged snapshot has no GitHub remote. Keep the existing fake's
	// call log, but fail with the same error instead of returning CI runs.
	ghPath := filepath.Join(gh, "gh")
	script, err := os.ReadFile(ghPath)
	if err != nil {
		t.Fatal(err)
	}
	const noRemote = "failed to determine base repo: none of the git remotes configured for this repository point to a known GitHub host"
	script = append(script[:strings.Index(string(script), "case ")], []byte("echo '"+noRemote+"' >&2\nexit 1\n")...)
	if err := os.WriteFile(ghPath, script, 0o700); err != nil {
		t.Fatal(err)
	}
	f.write(f.home, "acc.yml", `[{"clause":"works","tests":["TestB1392ReviewOnlyOpenSkipsBaseCICheck"]}]`)

	for _, tc := range []struct {
		name, id, marker string
		wantExit         int
	}{
		{"review-only", "B4", "B4", 0},
		{"coder-without-marker", "B5", "", 1},
		{"coder-with-other-marker", "B6", "B4", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(reviewOnlyBlockEnv, tc.marker)
			before := len(landCICalls(t, gh))
			code, stdout, stderr := runCapturedRoute(t, runBlock, "open", tc.id, "--run", "r-batch-unit", "--owned", "src/"+tc.id+".mjs", "--acceptance", filepath.Join(f.home, "acc.yml"), "--level", "L1")
			output := stdout + stderr
			if code != tc.wantExit {
				t.Fatalf("block %s open exit=%d, want %d (review-only marker=%q): %s", tc.id, code, tc.wantExit, tc.marker, output)
			}
			record, err := state.ReadRun(f.home, "r-batch-unit")
			if err != nil {
				t.Fatal(err)
			}
			blocks := blockObject(record.Get("blocks"))
			calls := landCICalls(t, gh)[before:]
			if tc.wantExit == 0 {
				b := blockObject(blocks.Get(tc.id))
				if b.Get("status") != "open" || b.Get("review_only") != true || b.Get("base_sha") != f.base {
					t.Errorf("block %s=%v, want open, review_only=true and base_sha=%s", tc.id, b, f.base)
				}
				if len(calls) != 0 {
					t.Errorf("review-only block %s gh calls=%q, want 0 calls", tc.id, calls)
				}
			} else {
				if !strings.Contains(output, "cannot read CI runs for base "+f.base[:8]+":") || !strings.Contains(output, noRemote) || !strings.Contains(output, "a coder never builds on an unchecked base (B920)") || !strings.Contains(output, "next: gh auth status") {
					t.Errorf("block %s output=%q, want B920 unreadable-base refusal and gh auth status next step", tc.id, output)
				}
				if blocks.Get(tc.id) != nil {
					t.Errorf("block %s=%v, want no block recorded", tc.id, blocks.Get(tc.id))
				}
				if len(calls) != 1 || !strings.HasPrefix(calls[0], "run list --commit "+f.base+" ") {
					t.Errorf("coder block %s gh calls=%q, want 1 run list for base %s", tc.id, calls, f.base)
				}
			}
		})
	}
}
