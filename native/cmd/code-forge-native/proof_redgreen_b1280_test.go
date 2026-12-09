package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

const b1280TestFile = "lib/value_test.go"
const b1280Tip = "package value\nfunc Value() int { return New() }\n"

func b1280Fixture(t *testing.T, oldBody string) (home, repo, old string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	home, repo = b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(file, body string) { b462Write(t, filepath.Join(repo, file), []byte(body), 0644) }
		w("go.mod", "module example.invalid/b1280\n\ngo 1.22\n")
		w("lib/value.go", "package value\n"+oldBody+"\n")
		w("lib/old.go", "package value\nfunc Old() int { return 0 }\n")
		w("lib/testdata/value.txt", "old fixture")
		w(b1280TestFile, "package value\nimport \"testing\"\nfunc TestValue(t *testing.T) {}\n")
		b827Commit(t, repo, "buggy product")
		old = strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
		w("lib/value.go", b1280Tip)
		w("lib/new.go", "package value\nfunc New() int { return 1 }\n")
		if err := os.Remove(filepath.Join(repo, "lib/old.go")); err != nil {
			t.Fatal(err)
		}
		w("lib/testdata/value.txt", "tip fixture")
		b827Commit(t, repo, "product fix already in block base")
	})
	b462Write(t, filepath.Join(repo, b1280TestFile), []byte("package value\nimport (\"testing\"; \"os\")\nfunc TestValue(t *testing.T) { b, err := os.ReadFile(\"testdata/value.txt\"); if err != nil || string(b) != \"tip fixture\" { t.Fatal(\"fixture must stay at tip\") }; if Value() != 1 { t.Fatal(\"value must equal 1\") } }\n"), 0644)
	b827Commit(t, repo, "test-only block")
	return
}

func TestB1280RedBaseProvesTestOnlyChange(t *testing.T) {
	t.Run("default-is-guard", func(t *testing.T) {
		home, repo, _ := b1280Fixture(t, "func Value() int { return Old() }")
		code, out, errs := b827Call(t, home, repo, b827Args(b1280TestFile)...)
		if code != 0 || !strings.Contains(out, `"proven":false`) || !strings.Contains(errs, "GUARD ") || !strings.Contains(errs, "GREEN ") {
			t.Fatalf("default: %d %s %s", code, out, errs)
		}
	})
	t.Run("ancestor-proves", func(t *testing.T) {
		home, repo, old := b1280Fixture(t, "func Value() int { return Old() }")
		code, out, errs := b827Call(t, home, repo, b827Args(b1280TestFile+"::TestValue", "--red-base", old[:10])...)
		if code != 0 || !strings.Contains(errs, "RED "+b1280TestFile) || !strings.Contains(errs, "GREEN "+b1280TestFile) {
			t.Fatalf("ancestor: %d %s %s", code, out, errs)
		}
		row, key := b1123SignedProof(t, home)
		var output map[string]any
		if err := json.Unmarshal([]byte(out), &output); err != nil {
			t.Fatal(err)
		}
		for name, r := range map[string]map[string]any{"row": row, "output": output} {
			if r["mechanism"] != "red-base" || r["red_base"] != old || r["proven"] != true || r["red_kind"] != "assertion" || r["red"] != "RED" || r["green"] != "GREEN" {
				t.Fatalf("%s: %v", name, r)
			}
		}
		hash, err := gitx.ContentHash(repo, b1280TestFile)
		if err != nil {
			t.Fatal(err)
		}
		result := gatecheck.EvaluateTree(repo, "HEAD^", gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: []gatecheck.File{{File: b1280TestFile, Hash: hash}}, Rows: []gatecheck.Row{row}, Key: key})
		if result.Unknown || len(result.Blockers) != 0 {
			t.Fatalf("close proof coverage: %+v", result)
		}
		// Exercise the real close, including the historical input in its output.
		record, err := state.ReadRun(home, b462Run)
		if err != nil {
			t.Fatal(err)
		}
		record.Set("worker", ledger.Object{{Key: "pid", Value: os.Getpid()}, {Key: "started_at", Value: statusStart(float64(os.Getpid()))}})
		if err := state.SaveRun(home, record); err != nil {
			t.Fatal(err)
		}
		for _, r := range []ledger.Object{
			{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}},
			{{Key: "event", Value: "gate.done"}, {Key: "block", Value: "B1"}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}}}}},
		} {
			if _, err := state.WriteSigned(home, b462Run, r); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Join(repo, ".code-forge/queue"), 0700); err != nil {
			t.Fatal(err)
		}
		f := &closeReviewFixture{home: home, top: repo}
		if err := f.result(ticket.Parts{Run: b462Run, Block: "B1", File: b1280TestFile, ContentHash: hash}, "approved"); err != nil {
			t.Fatal(err)
		}
		code, out, errs = b827Call(t, home, repo, "block", "close", "B1", "--run", b462Run)
		if code != 0 || !strings.Contains(out, "mechanism red-base red_base "+old) || !strings.Contains(out, "block B1 closed") {
			t.Fatalf("close historical proof: %d %s %s", code, out, errs)
		}
	})
}

func TestB1280RedBaseRefusesNonAncestor(t *testing.T) {
	for _, mode := range []string{"sibling", "missing", "blob", "assertion-deletion"} {
		t.Run(mode, func(t *testing.T) {
			home, repo, old := b1280Fixture(t, "func Value() int { return Old() }")
			ref, message := old, "cannot be combined"
			extra := []string{}
			switch mode {
			case "sibling":
				// Create a sibling commit object without changing any branch.
				tree := strings.TrimSpace(b462Git(t, repo, "rev-parse", old+"^{tree}"))
				ref = strings.TrimSpace(b462Git(t, repo, "-c", "user.name=Fixture", "-c", "user.email=f@example.invalid", "commit-tree", tree, "-p", old, "-m", "sibling"))
				message = "must be an ancestor of block base"
			case "missing":
				ref, message = "no-such-b1280-ref", "is not a commit"
			case "blob":
				ref, message = "HEAD:lib/value.go", "is not a commit"
			case "assertion-deletion":
				extra = []string{"--mechanism", "assertion-deletion"}
			}
			args := append(b827Args(b1280TestFile, "--red-base", ref), extra...)
			code, out, errs := b827Call(t, home, repo, args...)
			if code == 0 || out != "" || !strings.Contains(errs, message) || len(b827Rows(t, home, repo)) != 0 {
				t.Fatalf("refusal: %d %s %s", code, out, errs)
			}
		})
	}
}

func TestB1280RedBaseCompileFailureNotRed(t *testing.T) {
	for _, c := range []struct{ name, body, kind string }{
		{"compile", "func Value() string { return \"old signature\" }", "compile"},
		{"panic", "func Value() int { panic(\"broken\") }", "fatal"},
		{"passing", "func Value() int { return 1 }", "none"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo, old := b1280Fixture(t, c.body)
			code, out, errs := b827Call(t, home, repo, b827Args(b1280TestFile, "--red-base", old)...)
			row, _ := b1123SignedProof(t, home)
			if code == 0 || row["proven"] != false || row["red_kind"] != c.kind || row["red"] == "RED" || !strings.Contains(errs, "("+c.kind+")") {
				t.Fatalf("invalid RED: %d %s %s row=%v", code, out, errs, row)
			}
		})
	}
}

func TestB1281RedBaseStubsMissingTipSymbol(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	var old string
	const tip = "package value\nfunc Value() int { return 1 }\nfunc Helper() int { return 2 }\n"
	home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(file, body string) { b462Write(t, filepath.Join(repo, file), []byte(body), 0644) }
		w("go.mod", "module example.invalid/b1281\n\ngo 1.22\n")
		w("lib/value.go", "package value\nfunc Value() int { return 0 }\n")
		w(b1280TestFile, "package value\nimport \"testing\"\nfunc TestValue(t *testing.T) {}\n")
		b827Commit(t, repo, "buggy product without Helper")
		old = strings.TrimSpace(b462Git(t, repo, "rev-parse", "HEAD"))
		w("lib/value.go", tip)
		b827Commit(t, repo, "product fix and Helper already in block base")
	})
	b462Write(t, filepath.Join(repo, b1280TestFile), []byte("package value\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value() != 1 { t.Fatal(\"value must equal 1\") } }\nfunc TestHelper(t *testing.T) { if Helper() != 2 { t.Fatal(\"helper must equal 2\") } }\n"), 0644)
	b827Commit(t, repo, "test-only block")
	before := b462Git(t, repo, "status", "--porcelain")
	code, out, errs := b827Call(t, home, repo, b827Args(b1280TestFile+"::TestValue", "--red-base", old[:10])...)
	if code != 0 || !strings.Contains(errs, "RED "+b1280TestFile) || !strings.Contains(errs, "GREEN "+b1280TestFile) {
		t.Fatalf("stub proof: %d %s %s", code, out, errs)
	}
	row, key := b1123SignedProof(t, home)
	var output map[string]any
	if err := json.Unmarshal([]byte(out), &output); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]map[string]any{"row": row, "output": output} {
		if r["mechanism"] != "red-base" || r["red_base"] != old || r["proven"] != true || r["red_kind"] != "stub" || r["red"] != "RED" || r["green"] != "GREEN" {
			t.Fatalf("%s: %v", name, r)
		}
	}
	proofs := closeRedBaseProofs(b462Run, "B1", []gatecheck.Row{row}, key)
	if len(proofs) != 1 || proofs[0].(ledger.Object).Get("red_base") != old {
		t.Fatalf("close omitted stub historical proof: %v", proofs)
	}
	for _, dir := range []string{repo, filepath.Join(repo, ".code-forge/export/B1")} {
		got, err := os.ReadFile(filepath.Join(dir, "lib/value.go"))
		if err != nil || string(got) != tip {
			t.Errorf("restored %s: %q %v", dir, got, err)
		}
		matches, err := filepath.Glob(filepath.Join(dir, "lib/zz_cf_redgreen*"))
		if err != nil || len(matches) != 0 {
			t.Errorf("stub leftovers: %v %v", matches, err)
		}
	}
	if after := b462Git(t, repo, "status", "--porcelain"); after != before {
		t.Fatalf("working tree changed: before=%q after=%q", before, after)
	}
	t.Logf("RED (stub) → GREEN proven=true red_base=%s", old)
}

func TestB1280RedBaseRestoresTree(t *testing.T) {
	home, repo, old := b1280Fixture(t, "func Value() int { return Old() }")
	before := b462Git(t, repo, "status", "--porcelain")
	code, out, errs := b827Call(t, home, repo, b827Args(b1280TestFile, "--red-base", old)...)
	if code != 0 || !strings.Contains(out, `"proven":true`) {
		t.Fatalf("proof: %d %s %s", code, out, errs)
	}
	for _, dir := range []string{repo, filepath.Join(repo, ".code-forge/export/B1")} {
		for file, want := range map[string]string{"lib/value.go": b1280Tip, "lib/new.go": "package value\nfunc New() int { return 1 }\n", "lib/testdata/value.txt": "tip fixture"} {
			got, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil || string(got) != want {
				t.Errorf("restored %s/%s: %q %v", dir, file, got, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "lib/old.go")); !os.IsNotExist(err) {
			t.Errorf("historical deleted file survived: %v", err)
		}
	}
	if after := b462Git(t, repo, "status", "--porcelain"); after != before {
		t.Fatalf("working tree changed: before=%q after=%q", before, after)
	}
}
