package gatecheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1152GuardProof(t *testing.T) {
	const file = "fixture_test.go"
	const baseText = `package fixture
import "testing"
func fixture(t *testing.T) { t.Helper() }
func reap(t *testing.T) { t.Helper() }
func finish(t *testing.T) { reap(t) }
func TestExisting(t *testing.T) { fixture(t); if false { t.Fatal("bad") } }
`
	const cleanup = `func fixture(t *testing.T) { t.Helper(); t.Cleanup(func(){}) }`
	cleanupText := strings.Replace(baseText, "func fixture(t *testing.T) { t.Helper() }", cleanup, 1)
	for _, tc := range []struct {
		name, text, evidence string
		want                 bool
	}{
		{"existing-helper-cleanup", strings.Replace(baseText, "func fixture(t *testing.T) { t.Helper() }", `func fixture(t *testing.T) { t.Helper(); t.Cleanup(func(){reap(t)}) }`, 1), "proven", true},
		{"new-helper-assertion", strings.Replace(baseText, "t.Helper()", `t.Helper(); t.Cleanup(func(){check(t)})`, 1), "proven", false},
		{"external-assertion", strings.Replace(baseText, "t.Helper()", `t.Helper(); t.Cleanup(func(){require.NoError(t, nil)})`, 1), "proven", false},
		{"cleanup-with-proof", strings.Replace(baseText, "func fixture(t *testing.T) { t.Helper() }", cleanup, 1), "proven", true},
		{"guard-alone", strings.Replace(baseText, "func fixture(t *testing.T) { t.Helper() }", cleanup, 1), "alone", false},
		{"changed-test", strings.Replace(baseText, "if false", "if true", 1), "proven", false},
		{"cleanup-in-test", strings.Replace(baseText, "fixture(t);", "t.Cleanup(func(){}); fixture(t);", 1), "proven", false},
		{"new-test", baseText + "func TestNew(t *testing.T) {}\n", "proven", false},
		{"cleanup-assertion", strings.Replace(baseText, "t.Helper()", `t.Helper(); t.Cleanup(func(){t.Fatal("new assertion")})`, 1), "proven", false},
		{"helper-assertion", strings.Replace(baseText, "t.Helper()", "t.Helper(); t.Fatal(\"bad\")", 1), "proven", false},
		{"unsigned-guard", cleanupText, "unsigned", false},
		{"wrong-run", cleanupText, "wrong-run", false},
		{"wrong-selection", cleanupText, "wrong-selection", false},
		{"failed-green", cleanupText, "failed-green", false},
		{"unsigned-companion", cleanupText, "unsigned-companion", false},
		{"new-file", baseText, "new-file", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, err := gitx.Run(repo, args...)
				if err != nil {
					t.Fatalf("git %v: %v", args, err)
				}
				return strings.TrimSpace(out)
			}
			git("init", "-q")
			write := func(s string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, file), []byte(s), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.evidence != "new-file" {
				write(baseText)
			} else {
				if err := os.WriteFile(filepath.Join(repo, "seed"), []byte("base"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			git("add", ".")
			git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "base")
			base := git("rev-parse", "HEAD")
			write(tc.text)
			key := []byte(strings.Repeat("k", 32))
			guard := Row{"event": "proof", "step": "red-green", "test": file, "runner": "go", "mechanism": "revert", "red": "GUARD", "red_kind": "none", "green": "GREEN", "guard": true, "proven": false}
			if tc.evidence == "wrong-selection" {
				guard["test"] = "other_test.go"
			}
			if tc.evidence == "failed-green" {
				guard["green"] = "NOT_GREEN"
			}
			rows := b380Rows(t, key, guard)
			if tc.evidence == "unsigned" {
				rows[0]["mac"] = "invalid"
			}
			if tc.evidence == "wrong-run" {
				rows[0]["run"] = "other"
				var err error
				rows[0], err = sign.SignRow(rows[0], key)
				if err != nil {
					t.Fatal(err)
				}
			}
			files := []File{{File: file, Hash: "tip"}}
			if tc.evidence != "alone" {
				companion := b380Rows(t, key, Row{"event": "proof", "step": "red-green", "test": "new_test.go", "runner": "go", "mechanism": "revert", "red": "RED", "red_kind": "assertion", "green": "GREEN", "proven": true, "covers": []any{"new_test.go"}})[0]
				if tc.evidence == "unsigned-companion" {
					companion["mac"] = "invalid"
				}
				rows = append(rows, companion)
				files = append(files, File{File: "new_test.go", Hash: "tip"})
			}
			// Use FileSet's actual hash, as close does; a stale hash must fail closed.
			hash, err := gitx.ContentHash(repo, file)
			if err != nil {
				t.Fatal(err)
			}
			files[0].Hash = hash
			result := EvaluateTree(repo, base, Input{Run: "r1", Block: "B1", ProofFiles: files, Rows: rows, Key: key})
			unproven := slices.ContainsFunc(result.Blockers, func(b Blocker) bool { return b.Code == "unproven" && b.File == file })
			if result.Unknown || unproven == tc.want {
				t.Fatalf("accepted=%v: %+v", tc.want, result)
			}
		})
	}
}
