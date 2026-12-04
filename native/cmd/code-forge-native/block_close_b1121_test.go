package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testexec"
	"github.com/ricardov03/code-forge/native/ticket"
)

func TestB1121ProofBeforeClose(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	file := "lib/value_test.go"
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(f, body string) { b462Write(t, filepath.Join(repo, f), []byte(body), 0644) }
		w("go.mod", "module example.invalid/b1121\n\ngo 1.22\n")
		w("lib/value.go", "package value\nfunc Value() int { return 0 }\n")
		w(".code-forge.yml", b462Levels+"proof:\n  tiers:\n    high:\n      paths: [lib/**]\n")
		b827Commit(t, repo, "B1 base")
		w("lib/value.go", "package value\nfunc Value() int { return 1 }\n")
		w(file, "package value\nimport \"testing\"\nfunc TestValue(t *testing.T) {if Value()!=1 {t.Fatal(\"value\")}}\n")
	})
	b827Commit(t, repo, "B1 tip before proof")
	record, err := state.ReadRun(home, b462Run)
	if err != nil {
		t.Fatal(err)
	}
	record.Set("worker", ledger.Object{{Key: "pid", Value: os.Getpid()}, {Key: "started_at", Value: statusStart(float64(os.Getpid()))}})
	if err := state.SaveRun(home, record); err != nil {
		t.Fatal(err)
	}
	writeRow := func(row ledger.Object) {
		t.Helper()
		if _, err := state.WriteSigned(home, b462Run, row); err != nil {
			t.Fatal(err)
		}
	}
	writeRow(ledger.Object{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}})
	if err := os.MkdirAll(filepath.Join(repo, ".code-forge/queue"), 0700); err != nil {
		t.Fatal(err)
	}
	f := &closeReviewFixture{home: home, top: repo}
	for _, path := range []string{"lib/value.go", file} {
		hash, err := gitx.ContentHash(repo, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.result(ticket.Parts{Run: b462Run, Block: "B1", File: path, ContentHash: hash}, "approved"); err != nil {
			t.Fatal(err)
		}
	}
	writeRow(ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "block", Value: "B1"}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}}}}})
	closeArgs := []string{"block", "close", "B1", "--run", b462Run}
	code, out, errs := b827Call(t, home, repo, closeArgs...)
	want := "code-forge proof red-green B1 --run " + b462Run + " --test " + file
	if code != 1 || !strings.Contains(out, "fix: "+want) {
		t.Fatalf("missing exact proof fix: %d %s %s", code, out, errs)
	}
	code, out, errs = b827Call(t, home, repo, b827Args(file)...)
	if code != 0 || !strings.Contains(out, `"proven":true`) {
		t.Fatalf("signed proof: %d %s %s", code, out, errs)
	}
	code, out, errs = b827Call(t, home, repo, closeArgs...)
	if code != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("proved close: %d %s %s", code, out, errs)
	}
}

func TestB1121LaneProofFlow(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	script, err := filepath.Abs("../../../plans/tools/forge/p4/lane-review.sh")
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	b462Git(t, repo, "init", "-q")
	b462Write(t, filepath.Join(repo, ".gitignore"), []byte(".code-forge/\n"), 0644)
	b827Commit(t, repo, "base")
	base := strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
	b462Write(t, filepath.Join(repo, "lib/value_test.go"), []byte("package value\n"), 0644)
	b827Commit(t, repo, "B1: change")
	log := filepath.Join(t.TempDir(), "b1121-commands")
	tool := filepath.Join(t.TempDir(), "code-forge")
	b462Write(t, tool, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$B1121_COMMANDS\"\ncase $1 in proof) echo '{\"proven\":true}' ;; review) echo '{\"ok\":true}' ;; *) exit 9 ;; esac\n"), 0755)
	t.Setenv("CODE_FORGE", tool)
	t.Setenv("CODE_FORGE_PROOF_RUN", "lane-run")
	t.Setenv("B1121_COMMANDS", log)
	cmd := testexec.Command(t, "sh", script, repo, base, "--proof-only", "--block", "B1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pre-close proof: %v %s", err, out)
	}
	data, err := os.ReadFile(log)
	if err != nil || string(data) != "proof red-green B1 --run lane-run --test lib/value_test.go\n" {
		t.Fatalf("proof flow: %s %v", data, err)
	}
	if err := os.WriteFile(log, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// The combine's later review cannot request a new proof of a closed block.
	cmd = testexec.Command(t, "sh", script, repo, base)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("combine review: %v %s", err, out)
	}
	data, err = os.ReadFile(log)
	if err != nil || !strings.HasPrefix(string(data), "review --base ") || strings.Contains(string(data), "proof red-green") {
		t.Fatalf("combine reran proof: %s %v", data, err)
	}
}
