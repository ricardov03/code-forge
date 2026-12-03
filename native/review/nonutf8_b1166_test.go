package review

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1166NonUTF8Review(t *testing.T) {
	cases := []struct{ name, before, after, shown string }{
		{"changed", "old\xff\n", "new\xfe\n", `new\xfe`},
		{"new", "", "new\xff\n", `new\xff`},
		{"valid-current", "old\xff\n", "new café\n", "new café"},
		{"mixed", "old\n", "café \xff \\xff �\n", `café \xff \\xff �`},
		{"utf8", "old\n", "literal \\xff café �\n", `literal \xff café �`},
	}
	// These are the exact cg1fix-main~1 customer changes against the base
	// fixtures. Keep the existing goldens untouched and verify the after hashes.
	for _, sample := range []struct{ file, hash, shown string }{
		{"other-run-invalid-utf8.txt", "19e5b578d71a390f0d4fcb50a30c2ce4209ebb340b9647132759b05d2a24cfc5", `a\xffb`},
		{"reopened-invalid-utf8.txt", "0b3818feb934390544307b9fd2568f6f36d78a5dd8a4fc10f7aad4fbb372cc5b", `bad \xc3( byte`},
	} {
		before, err := os.ReadFile(filepath.Join("..", "cmd", "code-forge-native", "testdata", "b718", sample.file))
		if err != nil {
			t.Fatal(err)
		}
		after := strings.Replace(string(before), `"status":"complete","tokens_source"`, `"status":"complete","commit":"<SHA>","base_sha":"<SHA>","owned_files":["sample.mjs"],"owned_kinds":null,"tokens_source"`, 1)
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(after))); got != sample.hash {
			t.Fatalf("customer sample %s hash=%s, want %s", sample.file, got, sample.hash)
		}
		cases = append(cases, struct{ name, before, after, shown string }{sample.file, string(before), after, sample.shown})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			commit := map[string]string{"anchor.txt": "anchor\n"}
			if tc.before != "" {
				commit["sample.txt"] = tc.before
			}
			repo := buildRepo(t, fixture{Commit: commit, After: map[string]string{"sample.txt": tc.after}})
			in := Input{RepoRoot: repo, File: "sample.txt", WorkDir: t.TempDir(), Cfg: baseCfg()}
			var packets []string
			spawn := func(o SpawnOpts) (ledger.Object, error) {
				data, err := os.ReadFile(o.PromptPath)
				if err != nil {
					t.Fatal(err)
				}
				text := string(data)
				packets = append(packets, text)
				if !utf8.Valid(data) || strings.Contains(text, "non-UTF-8") != (tc.name != "utf8") || !strings.Contains(text, tc.shown) {
					t.Errorf("packet must describe escaped text %q: %s", tc.shown, text)
				}
				answer := ledger.Object{{Key: "passed", Value: true}, {Key: "summary", Value: "reviewed"}, {Key: "reviewed_hunks", Value: hunksOf(text)}, {Key: "findings", Value: []any{}}, {Key: "needs_file", Value: []any{}}}
				return ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: 200.0}}}}, nil
			}
			var approved ledger.Object
			writeRow := func(row ledger.Object) error {
				signed, err := sign.SignRow(row.Map(), []byte("B1166-test-key"))
				if err != nil {
					return err
				}
				if row.Get("event") == "review.approved" {
					approved = ledger.ObjectFromMap(signed)
				}
				return nil
			}
			checkApproval := func(raw string) {
				t.Helper()
				wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
				verified, err := sign.VerifyRow(approved.Map(), []byte("B1166-test-key"))
				if err != nil || !verified.OK || approved.Get("content_hash") != wantHash {
					t.Fatalf("verdict must be signed on raw bytes: row=%v want=%s verified=%v err=%v", approved, wantHash, verified, err)
				}
			}
			state, err := RunRound(NewFileState(in.File, "L2", false), LoopDeps{RepoRoot: repo, Cfg: in.Cfg, Input: in,
				Review:   func() (ledger.Object, error) { return File(in, Deps{Spawn: spawn}) },
				WriteRow: writeRow}, "full")
			if err != nil || state.Get("status") != "complete" || len(packets) != 1 {
				t.Fatalf("non-UTF-8 text needs a verdict: err=%v state=%v packets=%d", err, state, len(packets))
			}
			checkApproval(tc.after)
			// A persisted state must retain the exact old bytes for fix-hunk rechecks.
			encoded, err := ledger.Stringify(state, false)
			if err != nil {
				t.Fatal(err)
			}
			state, err = ledger.DecodeObject(encoded)
			if err != nil {
				t.Fatal(err)
			}
			state.Set("status", "open")
			state.Set("open", []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "file", Value: in.File}, {Key: "severity", Value: "warning"}, {Key: "line_start", Value: 1.0}, {Key: "line_end", Value: 1.0}, {Key: "claim", Value: "fix byte"}}})
			if err := os.WriteFile(filepath.Join(repo, in.File), []byte("fixed\xfd\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			plan, err := CheckLoop(state, "recheck", LoopDeps{RepoRoot: repo, Cfg: in.Cfg, Input: in})
			if err != nil || !plan {
				t.Fatalf("recheck must accept persisted non-UTF-8 snapshot: spawns=%v err=%v", plan, err)
			}
			calls := 0
			oldShown := tc.shown
			if tc.name == "utf8" {
				oldShown = strings.ReplaceAll(oldShown, `\`, `\\`)
			}
			state, err = RunRound(state, LoopDeps{RepoRoot: repo, Cfg: in.Cfg, Input: in, WriteRow: writeRow,
				Session: Deps{Spawn: func(o SpawnOpts) (ledger.Object, error) {
					calls++
					data, err := os.ReadFile(o.PromptPath)
					if err != nil {
						t.Fatal(err)
					}
					text := string(data)
					if !utf8.Valid(data) || !strings.Contains(text, "+fixed\\xfd") || !strings.Contains(text, oldShown) || !strings.Contains(text, "non-UTF-8") {
						t.Fatalf("recheck lost real old/new bytes: %s", text)
					}
					answer := ledger.Object{{Key: "passed", Value: true}, {Key: "summary", Value: "fixed"}, {Key: "reviewed_hunks", Value: hunksOf(text)}, {Key: "findings", Value: []any{}}, {Key: "resolved", Value: []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "resolved", Value: true}, {Key: "why", Value: "byte fixed"}}}}}
					return ledger.Object{{Key: "status", Value: "ok"}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_out", Value: 200.0}}}}, nil
				}}}, "recheck")
			if err != nil || state.Get("status") != "complete" || calls != 1 {
				t.Fatalf("recheck needs verdict: state=%v calls=%d err=%v", state, calls, err)
			}
			checkApproval("fixed\xfd\n")
		})
	}
}
