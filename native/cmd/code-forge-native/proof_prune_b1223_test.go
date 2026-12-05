package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

// B1223: a customer's .code-forge/export held 6.3 GB in 22 closed block
// folders. `proof export prune` lists and deletes the exports no open block
// needs, block close deletes the closed block's export unless
// proof.export.keep_after_close is true, and `proof export --remove` takes a
// closed block with the same checks.

func b1223Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// b1223Export makes a fake export folder with one file of size bytes.
func b1223Export(t *testing.T, repo, name string, size int) string {
	t.Helper()
	dir := filepath.Join(repo, ".code-forge", "export", name)
	b462Write(t, filepath.Join(dir, "vendor", "big.bin"), []byte(strings.Repeat("x", size)), 0o644)
	return dir
}

func b1223Closed() ledger.Object {
	return ledger.Object{{Key: "status", Value: "closed"}, {Key: "owned_files", Value: []any{}}, {Key: "owned_kinds", Value: ledger.Object{}}}
}

// The customer's case: closed blocks left their exports behind; one block
// is still open; a repair folder was left by a killed proof.
func b1223PruneFixture(t *testing.T) (home, repo string) {
	t.Helper()
	return b462Fixture(t, b462Case{blocks: ledger.Object{
		{Key: "B1", Value: b1223Closed()}, {Key: "B2", Value: b1223Closed()}, {Key: "B3", Value: b462Open()},
	}, setup: func(t *testing.T, repo string) {
		b1223Export(t, repo, "B1", 3000)
		b1223Export(t, repo, "B2", 2000)
		b1223Export(t, repo, "B3", 1000)
		b1223Export(t, repo, "repair-123456", 500)
	}})
}

type b1223PruneJSON struct {
	Dir     string `json:"dir"`
	Apply   bool   `json:"apply"`
	Folders []struct {
		Name, Kind, Action string
		Bytes              float64
		Reason             any
	} `json:"folders"`
	Count      float64 `json:"count"`
	Bytes      float64 `json:"bytes"`
	FreedBytes float64 `json:"freed_bytes"`
}

func b1223Prune(t *testing.T, home, repo string, args ...string) b1223PruneJSON {
	t.Helper()
	code, out, errs := b462GoCall(t, home, repo, append([]string{"proof", "export", "prune", "--json"}, args...))
	if code != 0 {
		t.Fatalf("prune %v: exit %d\n%s\n%s", args, code, out, errs)
	}
	var got b1223PruneJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("prune json: %v\n%s", err, out)
	}
	return got
}

func b1223Actions(got b1223PruneJSON) map[string]string {
	out := map[string]string{}
	for _, f := range got.Folders {
		out[f.Name] = f.Action
	}
	return out
}

func TestB1223PruneDryRunThenApply(t *testing.T) {
	home, repo := b1223PruneFixture(t)
	export := filepath.Join(repo, ".code-forge", "export")

	got := b1223Prune(t, home, repo)
	want := map[string]string{"B1": "remove", "B2": "remove", "B3": "keep", "repair-123456": "remove"}
	if acts := b1223Actions(got); len(acts) != 4 || acts["B1"] != want["B1"] || acts["B2"] != want["B2"] || acts["B3"] != want["B3"] || acts["repair-123456"] != want["repair-123456"] {
		t.Fatalf("dry run actions = %v, want %v", acts, want)
	}
	if got.Count != 3 || got.Bytes != 5500 || got.FreedBytes != 0 || got.Apply {
		t.Fatalf("dry run totals: %+v", got)
	}
	for _, name := range []string{"B1", "B2", "B3", "repair-123456"} {
		if !b1223Exists(filepath.Join(export, name)) {
			t.Fatalf("dry run deleted %s", name)
		}
	}
	code, out, _ := b462GoCall(t, home, repo, []string{"proof", "export", "prune"})
	if code != 0 || !strings.Contains(out, "would remove export/B1 2.9 KB\n") || !strings.Contains(out, "keep export/B3: block B3 is open in active run "+b462Run) ||
		!strings.Contains(out, "dry run: 3 folder(s) in "+export+", 5.4 KB; run with --apply to delete them\n") {
		t.Fatalf("dry run text: %d\n%s", code, out)
	}

	got = b1223Prune(t, home, repo, "--apply")
	if got.Count != 3 || got.FreedBytes != 5500 || !got.Apply {
		t.Fatalf("apply totals: %+v", got)
	}
	for _, name := range []string{"B1", "B2", "repair-123456"} {
		if b1223Exists(filepath.Join(export, name)) {
			t.Fatalf("apply kept %s", name)
		}
	}
	if !b1223Exists(filepath.Join(export, "B3", "vendor", "big.bin")) {
		t.Fatal("apply touched the open block B3")
	}
	code, out, _ = b462GoCall(t, home, repo, []string{"proof", "export", "prune", "--apply"})
	if code != 0 || !strings.Contains(out, "pruned 0 folder(s) in "+export+": 0 B freed\n") {
		t.Fatalf("second apply: %d\n%s", code, out)
	}
}

// An export whose proof journal says a proof is mid-run or needs restore
// stays, with the reason; so does a block held open by another active run of
// the same workspace (a reopened block), and a repair folder whose proof runs.
func TestB1223PruneKeepsJournalReopenedAndLiveRepair(t *testing.T) {
	home, repo := b1223PruneFixture(t)
	export := filepath.Join(repo, ".code-forge", "export")
	b462Journal(t, filepath.Join(export, "B1"), "")
	// a second active run of this workspace reopened B2 (attempt 2)
	other := ledger.Object{{Key: "run_id", Value: "r-b1223-other"}, {Key: "workspace", Value: repo}, {Key: "status", Value: "active"},
		{Key: "blocks", Value: ledger.Object{{Key: "B2", Value: ledger.Object{{Key: "status", Value: "awaiting_human_check"}, {Key: "attempt", Value: 2}}}}}}
	if err := state.SaveRun(home, other); err != nil {
		t.Fatal(err)
	}
	// an ended run of the workspace and an active run of another workspace do not hold blocks
	ended := ledger.Object{{Key: "run_id", Value: "r-b1223-ended"}, {Key: "workspace", Value: repo}, {Key: "status", Value: "ended"},
		{Key: "blocks", Value: ledger.Object{{Key: "B9", Value: b462Open()}}}}
	elsewhere := ledger.Object{{Key: "run_id", Value: "r-b1223-elsewhere"}, {Key: "workspace", Value: t.TempDir()}, {Key: "status", Value: "active"},
		{Key: "blocks", Value: ledger.Object{{Key: "B8", Value: b462Open()}}}}
	for _, r := range []ledger.Object{ended, elsewhere} {
		if err := state.SaveRun(home, r); err != nil {
			t.Fatal(err)
		}
	}
	b1223Export(t, repo, "B8", 10)
	b1223Export(t, repo, "B9", 10)
	live := b1223Export(t, repo, "repair-live", 10)
	b462Write(t, filepath.Join(live, ".owner"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)

	got := b1223Prune(t, home, repo, "--apply")
	acts := b1223Actions(got)
	if acts["B1"] != "keep" || acts["B2"] != "keep" || acts["B3"] != "keep" || acts["repair-live"] != "keep" ||
		acts["B8"] != "removed" || acts["B9"] != "removed" || acts["repair-123456"] != "removed" {
		t.Fatalf("actions = %v", acts)
	}
	reasons := map[string]string{}
	for _, f := range got.Folders {
		if s, ok := f.Reason.(string); ok {
			reasons[f.Name] = s
		}
	}
	if !strings.Contains(reasons["B1"], "proof journal") || !strings.Contains(reasons["B1"], "proof restore B1") {
		t.Fatalf("B1 reason: %q", reasons["B1"])
	}
	if !strings.Contains(reasons["B2"], "awaiting_human_check in active run r-b1223-other") {
		t.Fatalf("B2 reason: %q", reasons["B2"])
	}
	if !strings.Contains(reasons["repair-live"], "pid") {
		t.Fatalf("repair-live reason: %q", reasons["repair-live"])
	}
	for _, name := range []string{"B1", "B2", "B3", "repair-live"} {
		if !b1223Exists(filepath.Join(export, name)) {
			t.Fatalf("%s was deleted", name)
		}
	}
	code, out, _ := b462GoCall(t, home, repo, []string{"proof", "export", "prune"})
	if code != 0 || !strings.Contains(out, "keep export/B1: its proof journal says a proof is mid-run or needs restore") {
		t.Fatalf("text reason: %d\n%s", code, out)
	}
}

func TestB1223PruneUsage(t *testing.T) {
	home, repo := b1223PruneFixture(t)
	code, _, errs := b462GoCall(t, home, repo, []string{"proof", "export", "prune", "B1"})
	if code != 2 || !strings.Contains(errs, "takes no block id") {
		t.Fatalf("positional: %d %s", code, errs)
	}
	code, _, errs = b462GoCall(t, home, repo, []string{"proof", "export", "prune", "--bogus"})
	if code != 2 || errs == "" {
		t.Fatalf("unknown flag: %d %s", code, errs)
	}
	code, out, _ := b462GoCall(t, home, repo, []string{"proof", "export", "prune", "--help"})
	if code != 0 || !strings.Contains(out, "usage: code-forge proof export prune [--apply] [--json]\n") {
		t.Fatalf("help: %d %s", code, out)
	}
}

// `proof export --remove` takes a closed block, with the prune checks.
func TestB1223RemoveClosedBlock(t *testing.T) {
	home, repo := b1223PruneFixture(t)
	export := filepath.Join(repo, ".code-forge", "export")
	code, out, errs := b462GoCall(t, home, repo, []string{"proof", "export", "B1", "--run", b462Run, "--remove"})
	if code != 0 || strings.TrimSpace(out) != `{"removed":"B1"}` || b1223Exists(filepath.Join(export, "B1")) {
		t.Fatalf("remove closed B1: %d %s %s", code, out, errs)
	}
	b462Journal(t, filepath.Join(export, "B2"), "")
	code, _, errs = b462GoCall(t, home, repo, []string{"proof", "export", "B2", "--run", b462Run, "--remove"})
	if code != 1 || !strings.Contains(errs, "export of block B2 kept: its proof journal") || !b1223Exists(filepath.Join(export, "B2")) {
		t.Fatalf("remove B2 with journal: %d %s", code, errs)
	}
	code, _, errs = b462GoCall(t, home, repo, []string{"proof", "export", "B9", "--run", b462Run, "--remove"})
	if code != 1 || !strings.Contains(errs, "block B9 is not open in run "+b462Run) {
		t.Fatalf("remove unknown B9: %d %s", code, errs)
	}
	// the open block still removes as before
	code, _, errs = b462GoCall(t, home, repo, []string{"proof", "export", "B3", "--run", b462Run, "--remove"})
	if code != 0 || b1223Exists(filepath.Join(export, "B3")) {
		t.Fatalf("remove open B3: %d %s", code, errs)
	}
}

// --- block close: the customer's flow (a proved block closes) ---

const b1223Test = "lib/value_test.go"

// b1223CloseFixture is a run whose B1 is reviewed and gated; proof red-green
// has not run yet. proofYAML is added under proof: in .code-forge.yml.
func b1223CloseFixture(t *testing.T, proofYAML string) (home, repo string, prove, closeBlock func() (int, string, string)) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	home, repo = b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(f, body string) { b462Write(t, filepath.Join(repo, f), []byte(body), 0644) }
		w("go.mod", "module example.invalid/b1223\n\ngo 1.22\n")
		w("lib/value.go", "package value\nfunc Value() int { return 0 }\n")
		w(".code-forge.yml", b462Levels+"proof:\n  tiers:\n    high:\n      paths: [lib/**]\n"+proofYAML)
		b827Commit(t, repo, "B1 base")
		w("lib/value.go", "package value\nfunc Value() int { return 1 }\n")
		w(b1223Test, "package value\nimport \"testing\"\nfunc TestValue(t *testing.T) {if Value()!=1 {t.Fatal(\"value\")}}\n")
	})
	b827Commit(t, repo, "B1 tip")
	record, err := state.ReadRun(home, b462Run)
	if err != nil {
		t.Fatal(err)
	}
	record.Set("worker", ledger.Object{{Key: "pid", Value: os.Getpid()}, {Key: "started_at", Value: statusStart(float64(os.Getpid()))}})
	if err := state.SaveRun(home, record); err != nil {
		t.Fatal(err)
	}
	if _, err := state.WriteSigned(home, b462Run, ledger.Object{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".code-forge/queue"), 0700); err != nil {
		t.Fatal(err)
	}
	b1223Approve(t, home, repo)
	if _, err := state.WriteSigned(home, b462Run, ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "block", Value: "B1"}, {Key: "all_ok", Value: true},
		{Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}}}}}); err != nil {
		t.Fatal(err)
	}
	prove = func() (int, string, string) { return b827Call(t, home, repo, b827Args(b1223Test)...) }
	closeBlock = func() (int, string, string) { return b827Call(t, home, repo, "block", "close", "B1", "--run", b462Run) }
	return home, repo, prove, closeBlock
}

func b1223Approve(t *testing.T, home, repo string) {
	t.Helper()
	f := &closeReviewFixture{home: home, top: repo}
	for _, path := range []string{"lib/value.go", b1223Test} {
		hash, err := gitx.ContentHash(repo, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.result(ticket.Parts{Run: b462Run, Block: "B1", File: path, ContentHash: hash}, "approved"); err != nil {
			t.Fatal(err)
		}
	}
}

func b1223MustProve(t *testing.T, prove func() (int, string, string), exportDir string) {
	t.Helper()
	if code, out, errs := prove(); code != 0 || !strings.Contains(out, `"proven":true`) {
		t.Fatalf("proof: %d %s %s", code, out, errs)
	}
	if !b1223Exists(exportDir) {
		t.Fatalf("proof left no export at %s", exportDir)
	}
}

func TestB1223CloseRemovesExportByDefault(t *testing.T) {
	_, repo, prove, closeBlock := b1223CloseFixture(t, "")
	exportDir := filepath.Join(repo, ".code-forge", "export", "B1")
	b1223MustProve(t, prove, exportDir)
	code, out, errs := closeBlock()
	if code != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("close: %d %s %s", code, out, errs)
	}
	if b1223Exists(exportDir) {
		t.Fatalf("close kept the export %s", exportDir)
	}
	if !strings.Contains(out, "block B1 proof export removed: <REPO>/.code-forge/export/B1 (") {
		t.Fatalf("close did not say it removed the export:\n%s", out)
	}
}

func TestB1223CloseKeepAfterCloseTrue(t *testing.T) {
	_, repo, prove, closeBlock := b1223CloseFixture(t, "  export:\n    keep_after_close: true\n")
	exportDir := filepath.Join(repo, ".code-forge", "export", "B1")
	b1223MustProve(t, prove, exportDir)
	if code, out, errs := closeBlock(); code != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("close: %d %s %s", code, out, errs)
	}
	if !b1223Exists(exportDir) {
		t.Fatal("keep_after_close: true but close deleted the export")
	}
}

// A failed close keeps the export; the later good close removes it.
func TestB1223FailedCloseKeepsExport(t *testing.T) {
	home, repo, prove, closeBlock := b1223CloseFixture(t, "")
	exportDir := filepath.Join(repo, ".code-forge", "export", "B1")
	if code, out, errs := b827Call(t, home, repo, "proof", "export", "B1", "--run", b462Run); code != 0 {
		t.Fatalf("proof export: %d %s %s", code, out, errs)
	}
	// no proof yet: close refuses
	if code, out, errs := closeBlock(); code == 0 {
		t.Fatalf("close without proof passed: %s %s", out, errs)
	}
	if !b1223Exists(exportDir) {
		t.Fatal("a failed close deleted the export")
	}
	b1223MustProve(t, prove, exportDir)
	if code, out, errs := closeBlock(); code != 0 {
		t.Fatalf("close: %d %s %s", code, out, errs)
	}
	if b1223Exists(exportDir) {
		t.Fatal("the good close kept the export")
	}
}

// report, ledger tail and run human-checks list print the same bytes before
// and after prune: nothing they read lives in the export.
func TestB1223PruneKeepsReportsAndLedger(t *testing.T) {
	home, repo, prove, closeBlock := b1223CloseFixture(t, "  export:\n    keep_after_close: true\n")
	exportDir := filepath.Join(repo, ".code-forge", "export", "B1")
	b1223MustProve(t, prove, exportDir)
	if code, out, errs := closeBlock(); code != 0 {
		t.Fatalf("close: %d %s %s", code, out, errs)
	}
	reads := [][]string{
		{"report", "--slug", "fixture", "--json"},
		{"report", "--slug", "fixture"},
		{"ledger", "tail", "--slug", "fixture", "--n", "200"},
		{"run", "human-checks", "list", "--run", b462Run, "--json"},
	}
	before := []string{}
	for _, args := range reads {
		code, out, errs := b827Call(t, home, repo, args...)
		before = append(before, strconv.Itoa(code)+"\x00"+out+"\x00"+errs)
	}
	if code, out, errs := b827Call(t, home, repo, "proof", "export", "prune", "--apply"); code != 0 || !strings.Contains(out, "removed export/B1") {
		t.Fatalf("prune: %d %s %s", code, out, errs)
	}
	if b1223Exists(exportDir) {
		t.Fatal("prune kept the closed block's export")
	}
	for i, args := range reads {
		code, out, errs := b827Call(t, home, repo, args...)
		if after := strconv.Itoa(code) + "\x00" + out + "\x00" + errs; after != before[i] {
			t.Fatalf("%v changed after prune:\nbefore %q\nafter  %q", args, before[i], after)
		}
	}
}

// A pruned block that opens again proves green: the proof rebuilds its
// export from the block's base.
func TestB1223ReopenedPrunedBlockProvesAgain(t *testing.T) {
	home, repo, prove, closeBlock := b1223CloseFixture(t, "")
	exportDir := filepath.Join(repo, ".code-forge", "export", "B1")
	b1223MustProve(t, prove, exportDir)
	if code, out, errs := closeBlock(); code != 0 || b1223Exists(exportDir) {
		t.Fatalf("close: %d %s %s (export left: %v)", code, out, errs, b1223Exists(exportDir))
	}
	// the block opens again for a second attempt with a new change
	record, err := state.ReadRun(home, b462Run)
	if err != nil {
		t.Fatal(err)
	}
	block := record.Get("blocks").(ledger.Object).Get("B1").(ledger.Object)
	block.Set("status", "open")
	block.Set("attempt", 2)
	if err := state.SaveRun(home, record); err != nil {
		t.Fatal(err)
	}
	b462Write(t, filepath.Join(repo, "lib/value.go"), []byte("package value\nfunc Value() int { return 2 }\n"), 0644)
	b462Write(t, filepath.Join(repo, b1223Test), []byte("package value\nimport \"testing\"\nfunc TestValue(t *testing.T) {if Value()!=2 {t.Fatal(\"value\")}}\n"), 0644)
	b827Commit(t, repo, "B1 attempt 2")
	b1223MustProve(t, prove, exportDir)
}

// --- config: init and config fix ---

func TestB1223InitWritesKeepAfterClose(t *testing.T) {
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if cfg := b939Config(t, side); !strings.Contains(cfg, "\n    keep_after_close: false\n") {
		t.Fatalf("proof.export.keep_after_close: false is not in the new config:\n%s", cfg)
	}
	side = b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, b527Files(map[string]string{
		".code-forge.yml": "version: 1\nproof:\n  export:\n    keep_after_close: true\n",
	}))
	if cfg := b939Config(t, side); !strings.Contains(cfg, "    keep_after_close: true\n") || strings.Count(cfg, "keep_after_close:") != 1 {
		t.Fatalf("init changed proof.export.keep_after_close: true:\n%s", cfg)
	}
}

func TestB1223ConfigFixKeepsKeepAfterClose(t *testing.T) {
	old := b791Old + "proof:\n  export:\n    keep_after_close: true # keep exports\n"
	_, repo := smallProject(t, old)
	file := filepath.Join(repo, ".code-forge.yml")
	checkSmallCases(t, []smallCase{
		{[]string{"config", "fix"}, 0, b791Fix + file + ": fixed (1 rule); run code-forge validate to check it\n", ""},
		{[]string{"config", "fix"}, 0, file + ": config ok\n", ""},
	})
	b791Unchanged(t, file, strings.Replace(old, "    invariants: scripts/inv.sh # old\n", "", 1))
}
