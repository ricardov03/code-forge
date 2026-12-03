package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
)

func TestB1117PackAssetCoverage(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	for _, original := range []string{"old", ""} {
		t.Run("base-"+original, func(t *testing.T) {
			asset := "lib/packs/demo/tests/Arch/MoneyTest.php"
			unused := "lib/packs/demo/tests/Arch/UnreadTest.php"
			testFile := "lib/pack_test.go"
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(f, body string) { b462Write(t, filepath.Join(repo, f), []byte(body), 0644) }
				w("go.mod", "module example.invalid/pack\n\ngo 1.22\n")
				w("lib/loader.go", "package pack\nfunc Revision() int { return 0 }\n")
				w("lib/packs/demo/pack.yml", "stack: demo\npackages:\n  - templates: [tests/Arch/MoneyTest.php, tests/Arch/UnreadTest.php]\n")
				if original != "" {
					w(asset, original)
				}
				b827Commit(t, repo, "asset base")
				w("lib/loader.go", "package pack\nfunc Revision() int { return 1 }\n")
				w(asset, "<?php // tip")
				w(unused, "<?php // unread")
				w(testFile, `package pack
import ("os"; "testing")
func TestPack(t *testing.T) {
 data, err := os.ReadFile("packs/demo/tests/Arch/MoneyTest.php")
 if err != nil || string(data) != "<?php // tip" { t.Fatalf("pack asset: %s %v", data, err) }
 if Revision() != 1 { t.Fatal("revision") }
}
`)
			})
			code, out, stderr := b827Call(t, home, repo, b827Args(testFile)...)
			if code != 0 {
				t.Fatalf("proof: %d %s %s", code, out, stderr)
			}
			row, key := b1123SignedProof(t, home)
			covers, _ := row["covers"].([]any)
			sources, _ := row["sources"].([]any)
			if row["proven"] != true || row["red_kind"] != "assertion" || !slices.Contains(covers, any(asset)) || slices.Contains(covers, any(unused)) || !slices.Contains(sources, any(asset)) {
				t.Fatalf("asset needs independent assertion proof; unread asset cannot inherit it: %v", row)
			}
			files := []gatecheck.File{}
			for _, file := range []string{asset, unused} {
				hash, err := gitx.ContentHash(repo, file)
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, gatecheck.File{File: file, Hash: hash})
			}
			result := gatecheck.Evaluate(gatecheck.Input{Run: b462Run, Block: "B1", ProofFiles: files, Rows: []gatecheck.Row{row}, Key: key, HighPaths: []any{asset, unused}})
			if result.Unknown || len(result.Blockers) != 1 || result.Blockers[0].Code != "unproven" || result.Blockers[0].File != unused {
				t.Fatalf("close: %+v", result)
			}
			data, err := os.ReadFile(filepath.Join(repo, asset))
			if err != nil || string(data) != "<?php // tip" {
				t.Fatalf("asset not restored: %s %v", data, err)
			}
		})
	}
}
