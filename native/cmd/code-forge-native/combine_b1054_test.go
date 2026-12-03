package main

import (
	"crypto/sha256"
	"fmt"
	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestB1054RunFactsPointersInTrivialPack(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	base := fcWorkspace(t, "anthropic", "Exact error: `no account`.\n\nExample: return zero.\n")
	t.Setenv("FAKE_ANSWER", `{"facts":[]}`)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "repo")
	writeHomeFile(t, home, ".code-forge/runs/r-spec.json", `{"run_id":"r-spec","workspace":"`+root+`","project":"unit","status":"active","mode":"brief","blocks":{}}`)
	writeHomeFile(t, home, ".code-forge/runs/r-spec.key", strings.Repeat("k", 32))
	if err := os.Chmod(filepath.Join(home, ".code-forge/runs/r-spec.key"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, e := runCaptured(t, "facts", "--brief", "brief.md", "--out", "brief.facts.md", "--run", "r-spec")
	if code != 0 {
		t.Fatalf("facts %d %s %s", code, out, e)
	}
	record, err := state.ReadRun(home, "r-spec")
	if err != nil {
		t.Fatal(err)
	}
	if record.Get("specs") == nil {
		t.Fatal("facts lost run Specs pointer")
	}
	entry := ledger.Object{{Key: "kind", Value: "trivial"}, {Key: "specs", Value: record.Get("specs")}}
	cfg := map[string]any{"memory": map[string]any{"enabled": false}}
	pack, err := contextpack.Assemble(root, "r-spec", "B1", entry, cfg, "", "forge", "1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"facts: brief.facts.md sha256:", "source: brief.md sha256:", "specs: S1, S2"} {
		if !strings.Contains(pack.Text, want) {
			t.Fatalf("missing %s: %s", want, pack.Text)
		}
	}
	again, err := contextpack.Assemble(root, "r-spec", "B1", entry, cfg, "", "forge", "1")
	if err != nil || again.SHA256 != pack.SHA256 {
		t.Fatal("unstable warm Specs")
	}
	writeHomeFile(t, root, "brief.md", "edited source")
	if _, err := contextpack.Assemble(root, "r-spec", "B1", entry, cfg, "", "forge", "1"); err == nil {
		t.Fatal("stale spec source reused")
	}
	entry.Delete("specs")
	if _, err := contextpack.Assemble(root, "legacy", "B1", entry, cfg, "", "forge", "1"); err != nil {
		t.Fatalf("brief without Specs changed: %v", err)
	}
}

func TestB1054AutoModeKeepsExistingFacts(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("CODE_FORGE_KEY_JEV", "")
	f := newStartFixture(t, "project:\n  slug: unit\ntmp:\n  root: TMPROOT\n")
	brief := "Return exactly zero.\n"
	writeHomeFile(t, f.repo, "task.md", brief)
	sha := fmt.Sprintf("%x", sha256.Sum256([]byte(brief)))
	sheet := "- brief: `../task.md`\n- brief_sha256: `" + sha + "`\n<!-- facts-json\n[]\n-->\n## Specs\nSource: `../task.md` · sha256: `" + sha + "`\n### S1\n~~~spec\n" + brief + "\n~~~\n"
	writeHomeFile(t, f.repo, "plans/task.facts.md", sheet)
	code, out, e := runVerbCall(t, "start", "--cwd", f.repo, "--run", "auto-spec", "--task", "task.md", "--worker-pid", strconv.Itoa(os.Getpid()))
	if code != 0 {
		t.Fatalf("start %d %s %s", code, out, e)
	}
	r := f.read(t, "auto-spec")
	if r["specs"] == nil || r["mode_auto"].(map[string]any)["specs"] == nil {
		t.Fatalf("auto mode dropped Specs: %v", r)
	}
}
