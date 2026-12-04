package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1050PassiveReview(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	cases := []struct {
		mode, file, text  string
		passive, approved bool
	}{
		{"moving", "a.txt", "hello\nworld\n", false, false},
		{"notes", "a.txt", "hello\nworld\n", true, true},
		{"snapshot", "a.txt", "hello\nworld\n", true, true},
		{"links", "a.txt", "[other](b.txt)\n", true, true},
		{"broken-link", "a.txt", "[missing](missing.md)\n", true, false},
		{"reference-link", "a.txt", "[other]: missing.md\n", true, false},
		{"conflict", "a.txt", "<<<<<<< ours\ntext\n=======\nother\n>>>>>>> theirs\n", true, false},
		{"whitespace", "a.txt", "hello \n", true, false},
		{"high-tier", "a.txt", "hello\nworld\n", false, true},
		{"policy", "policy.md", "Policy notes.\n", false, true},
		{"security", "notes/security.md", "Security notes.\n", false, true},
		{"money", "notes/payments.md", "Payment notes.\n", false, true},
		{"mixed-high-tier", "a.txt", "hello\nworld\n", false, true},
		{"mixed", "a.txt", "hello\nworld\n", false, true},
		{"fence", "a.txt", "```sh\necho run\n```\n", false, true},
		{"removed-fence", "a.txt", "hello\nworld\n", false, true},
		{"agents", "AGENTS.md", "Project instructions.\n", false, true},
		{"claude", "nested/CLAUDE.md", "Project instructions.\n", false, true},
		{"skill", "skill/SKILL.md", "Review instructions.\n", false, true},
		{"prompt", "docs/prompts/review.md", "Review instructions.\n", false, true},
		{"reference", "docs/reference/commands.md", "Command reference.\n", false, true},
		{"rules", "custom.txt", "Configured project rules.\n", false, true},
		{"generated-normal", "a.txt", "Code generated. DO NOT EDIT.\n", false, true},
		{"generated-gate", "a.txt", "Code generated. DO NOT EDIT.\n", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			clock := fixedNow
			fx, w, stderr := b497Fixture(t, &clock)
			if err := os.MkdirAll(filepath.Dir(filepath.Join(fx.root, tc.file)), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fx.root, tc.file), []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(fx.home, ".code-forge", "runs", "r1.json"))
			if err != nil {
				t.Fatal(err)
			}
			var rec map[string]any
			if err := json.Unmarshal(raw, &rec); err != nil {
				t.Fatal(err)
			}
			entry := rec["blocks"].(map[string]any)["B1"].(map[string]any)
			entry["owned_files"] = []any{tc.file}
			w.Cfg["review"] = map[string]any{"passive": []any{"**"}}
			if tc.mode == "high-tier" || tc.mode == "policy" || tc.mode == "mixed-high-tier" {
				w.Cfg["review"].(map[string]any)["single_reviewer_max_risk"] = float64(3)
			}
			if tc.mode == "high-tier" {
				w.Cfg["proof"] = map[string]any{"tiers": map[string]any{"high": map[string]any{"paths": []any{tc.file}}}}
			}
			if tc.mode == "mixed-high-tier" {
				entry["owned_files"] = []any{tc.file, "confidential.txt"}
				if err := os.WriteFile(filepath.Join(fx.root, "confidential.txt"), []byte("Private notes.\n"), 0600); err != nil {
					t.Fatal(err)
				}
				w.Cfg["proof"] = map[string]any{"tiers": map[string]any{"high": map[string]any{"paths": []any{"confidential.txt"}}}}
			}
			if tc.mode == "rules" {
				w.Cfg["context"] = map[string]any{"rules": []any{tc.file}}
			}
			if tc.mode == "mixed" {
				entry["owned_files"] = []any{tc.file, "code.go"}
				if err := os.WriteFile(filepath.Join(fx.root, "code.go"), []byte("package demo\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.mode == "removed-fence" {
				// Commit an instruction hunk as the base, then remove it. Removed prose is checked too.
				if err := os.WriteFile(filepath.Join(fx.root, "a.txt"), []byte("```sh\necho run\n```\n"), 0600); err != nil {
					t.Fatal(err)
				}
				for _, args := range [][]string{{"add", "a.txt"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "instruction baseline"}} {
					cmd := testexec.Command(t, "git", append([]string{"-C", fx.root}, args...)...)
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("git: %v %s", err, out)
					}
				}
				entry["base_sha"] = "HEAD"
				if err := os.WriteFile(filepath.Join(fx.root, tc.file), []byte(tc.text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.mode == "generated-gate" {
				w.Cfg["gates"] = map[string]any{"custom": []any{map[string]any{"name": "generated-doc-diff", "argv": []any{"generator", "--check"}}}}
			}
			if tc.mode == "snapshot" {
				hash := config.Hash(w.Cfg)
				rec["config"] = map[string]any{"hash": hash, "snapshots": map[string]any{hash: w.Cfg}, "pins": map[string]any{}}
				data, _ := json.Marshal(rec)
				writeJSON(t, filepath.Join(fx.home, ".code-forge", "runs", "r1.json"), string(data))
				w.Cfg = b492Cfg(t, `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"review":{"passive":[]}}`)
			} else {
				data, _ := json.Marshal(rec)
				writeJSON(t, filepath.Join(fx.home, ".code-forge", "runs", "r1.json"), string(data))
			}
			if tc.mode == "moving" {
				w.WriteRow = func(row ledger.Object) error {
					if row.Get("event") == "review.route" {
						if err := os.WriteFile(filepath.Join(fx.root, tc.file), []byte("hello\nchanged after ticket check\n"), 0600); err != nil {
							return err
						}
					}
					write := w.WriteRow
					w.WriteRow = nil
					err := w.writeRow(row)
					w.WriteRow = write
					return err
				}
			}
			id := fx.ticket(t, "r1", "B1", tc.file, sha(tc.text))
			n, poison, err := w.RunTicket(id)
			if err != nil || n != 1 || poison {
				t.Fatalf("review: %d %v %v", n, poison, err)
			}
			rows, err := w.readObjects()
			if err != nil {
				t.Fatal(err)
			}
			passive, approved, seenApproval := false, false, false
			for _, row := range rows {
				if row.Get("event") == "review.passive" && row.Get("file") == tc.file {
					passive = true
					valid, err := sign.VerifyRow(row.Map(), w.Key)
					if err != nil || !valid.OK {
						t.Fatal("unsigned structural evidence")
					}
				}
				if row.Get("event") == "review.result" && row.Get("file") == tc.file {
					approved = row.Get("approved") == true
				}
				if row.Get("event") == "review.approved" && row.Get("source") == "passive" {
					seenApproval = true
					valid, err := sign.VerifyRow(row.Map(), w.Key)
					if err != nil || !valid.OK {
						t.Fatal("unsigned passive approval")
					}
					if row.Get("checks") == nil {
						t.Fatal("missing structural evidence")
					}
				}
			}
			if seenApproval != (tc.passive && tc.approved) {
				t.Fatalf("passive approval row present=%v want %v", seenApproval, tc.passive && tc.approved)
			}
			if passive != tc.passive || approved != tc.approved {
				t.Fatalf("passive=%v approved=%v want %v %v; rows=%v", passive, approved, tc.passive, tc.approved, rows)
			}
			if tc.passive && stderr.Len() != 0 {
				t.Fatalf("passive tier started model: %s", stderr.String())
			}
			if !tc.passive && tc.mode != "moving" && stderr.Len() == 0 {
				t.Fatal("instruction or mixed change skipped model")
			}
		})
	}
}
