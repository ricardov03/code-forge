package gatecheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1154ReviewIterations(t *testing.T) {
	for _, tc := range []struct {
		name                                  string
		atBase, history, final, badBase, want bool
	}{
		{name: "never-committed"},
		{name: "committed-iteration", history: true},
		{name: "real-deletion", atBase: true, want: true},
		{name: "live-iteration", final: true, want: true},
		{name: "unreadable-base", badBase: true, want: true},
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
			write := func(file, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, file), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			commit := func(message string) {
				t.Helper()
				git("add", "-A")
				git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", message)
			}
			git("init", "-q")
			write("seed", "base")
			const file = "observed-shapes.jsonl"
			if tc.atBase {
				write(file, "old fixture")
			}
			commit("base")
			base := git("rev-parse", "HEAD")
			write(file, "reviewed iteration")
			if tc.history {
				commit("review iteration")
			}
			key := []byte(strings.Repeat("k", 32))
			hash, err := gitx.ContentHash(repo, file)
			if err != nil {
				t.Fatal(err)
			}
			rows := b380Rows(t, key, Row{"event": "review.approved", "file": file, "content_hash": hash})
			if tc.final {
				write(file, "final iteration needs review")
			} else {
				if err := os.Remove(filepath.Join(repo, file)); err != nil {
					t.Fatal(err)
				}
			}
			if tc.history {
				commit("discard iteration")
			}
			if tc.badBase {
				base = "missing-base"
			}
			changed := []string{}
			if tc.atBase || tc.final {
				changed = append(changed, file)
			}
			block := ledger.Object{{Key: "owned_files", Value: []any{file}}}
			files, _, err := FileSet(repo, base, "", "B1", block, rows, changed)
			if err != nil {
				t.Fatal(err)
			}
			present := slices.ContainsFunc(files, func(f File) bool { return f.File == file })
			if present != tc.want {
				t.Fatalf("kept=%v want %v: %+v", present, tc.want, files)
			}
			result := Evaluate(Input{Run: "r1", Block: "B1", Files: files, Rows: rows, Key: key})
			unreviewed := slices.ContainsFunc(result.Blockers, func(b Blocker) bool { return b.Code == "unreviewed" && b.File == file })
			if unreviewed != tc.want {
				t.Fatalf("unreviewed=%v want %v: %+v", unreviewed, tc.want, result)
			}
		})
	}
}
