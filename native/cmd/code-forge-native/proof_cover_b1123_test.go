package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
)

// Keep the positive proof and its rejection cases together: the same close
// rule must accept assertion evidence without accepting guards or invalid RED.
func TestB1123RevertCoverageClose(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	for _, c := range []struct {
		name, base, tip, red, kind, green string
		code                              int
		proven                            bool
	}{
		{"go-file", "0", "1", "RED", "assertion", "GREEN", 0, true},
		{"go-case", "0", "1", "RED", "assertion", "GREEN", 0, true},
		{"go-guard", "1", "1", "GUARD", "none", "GREEN", 0, false},
		{"go-build-red", "missingSymbol", "1", "RED_INVALID", "compile", "", 1, false},
		{"go-not-green", "0", "2", "RED", "assertion", "NOT_GREEN", 1, false},
		{"go-setup-failed", "0", "1", "", "", "", 1, false},
		{"node-revert", "", "", "RED", "assertion", "GREEN", 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			source, testFile := "lib/value.go", "lib/value_test.go"
			var home, repo string
			if c.name == "node-revert" {
				home, repo = b481Fixture(t, b481Case{})
				source, testFile = "src/x.js", "t/x.test.mjs"
				body, err := os.ReadFile(filepath.Join(repo, testFile))
				if err != nil {
					t.Fatal(err)
				}
				b462Write(t, filepath.Join(repo, testFile), append(body, []byte("// changed test\n")...), 0o644)
			} else {
				home, repo = b827Fixture(t, "", func(t *testing.T, repo string) {
					w := func(file, body string) { b462Write(t, filepath.Join(repo, file), []byte(body), 0o644) }
					w("go.mod", "module example.invalid/b1123\n\ngo 1.22\n")
					w(source, "package value\nfunc Value() int { return "+c.base+" }\n")
					w(testFile, "package value\n")
					b827Commit(t, repo, "B1123 base")
					w(source, "package value\n// tip\nfunc Value() int { return "+c.tip+" }\n")
					w(testFile, "package value\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value() != 1 { t.Fatalf(\"value=%d want=1\", Value()) } }\n")
					// An owned companion test is not the selected test: do not claim it.
					w("lib/companion_test.go", "package value\n")
					if c.name == "go-setup-failed" {
						w(".code-forge.yml", b462Levels+"proof:\n  worktree:\n    setup:\n      - [sh, -c, 'exit 3']\n")
					}
				})
			}
			label := testFile
			if c.name == "go-case" {
				label += "::TestValue"
			}
			code, out, stderr := b827Call(t, home, repo, b827Args(label, "--mechanism", "revert")...)
			if code != c.code {
				t.Fatalf("proof exit %d: %s %s", code, out, stderr)
			}
			row, key := b1123SignedProof(t, home)
			if row["proven"] != c.proven || row["mechanism"] != "revert" || row["test"] != label {
				t.Fatalf("unexpected proof: %v", row)
			}
			for field, want := range map[string]string{"red": c.red, "red_kind": c.kind, "green": c.green} {
				if want == "" && row[field] == nil {
					continue
				}
				if row[field] != want {
					t.Fatalf("%s=%v want %q", field, row[field], want)
				}
			}
			if c.name == "go-setup-failed" && row["reason"] != "setup" {
				t.Fatalf("missing setup failure: %v", row)
			}
			coversTest := c.proven && c.name != "node-revert"
			want := []any{source}
			if coversTest {
				want = append(want, testFile)
			}
			if !reflect.DeepEqual(row["covers"], want) {
				t.Errorf("covers=%v want %v", row["covers"], want)
			}
			files := []gatecheck.File{}
			for _, file := range []string{source, testFile} {
				hash, err := gitx.ContentHash(repo, file)
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, gatecheck.File{File: file, Hash: hash})
			}
			// These are the exact signed row and high-tier files the close rule reads;
			// review acceptance is independent, so evaluate only its proof file set.
			result := gatecheck.Evaluate(gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: files,
				Rows: []gatecheck.Row{row}, Key: key, HighPaths: []any{source, testFile}})
			unproven := []string{}
			for _, b := range result.Blockers {
				if b.Code != "unproven" {
					t.Fatalf("unexpected close blocker: %+v", b)
				}
				unproven = append(unproven, b.File)
			}
			wantUnproven := []string{}
			if !c.proven {
				wantUnproven = append(wantUnproven, source)
			}
			if !coversTest {
				wantUnproven = append(wantUnproven, testFile)
			}
			if result.Unknown || !reflect.DeepEqual(unproven, wantUnproven) {
				t.Fatalf("close unproven=%v want %v (unknown=%v)", unproven, wantUnproven, result.Unknown)
			}
		})
	}
}

func b1123SignedProof(t *testing.T, home string) (gatecheck.Row, []byte) {
	t.Helper()
	key, err := os.ReadFile(filepath.Join(home, ".code-forge/runs", b462Run+".key"))
	if err != nil {
		t.Fatal(err)
	}
	var proofs []gatecheck.Row
	err = filepath.WalkDir(filepath.Join(home, ".code-forge/ledger"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var row gatecheck.Row
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				return err
			}
			if row["event"] == "proof" && row["step"] == "red-green" {
				proofs = append(proofs, row)
			}
		}
		return nil
	})
	if err != nil || len(proofs) != 1 {
		t.Fatalf("proof rows=%v: %v", proofs, err)
	}
	if !gatecheck.Verified(proofs[0], key) {
		t.Fatal("proof row is not signed")
	}
	return proofs[0], key
}
