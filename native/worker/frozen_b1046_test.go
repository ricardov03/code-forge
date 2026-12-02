package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
)

func b1046Fixture(t *testing.T, cfg string, editDuring bool) (*b488Fix, *TicketRunner, *int, *[]string) {
	t.Helper()
	clock := fixedNow
	fx, w, _ := b497Fixture(t, &clock)
	fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","b.txt"],"kind":"light"}}`)
	w.Cfg = b492Cfg(t, cfg)
	calls := 0
	packets := []string{}
	w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
		calls++
		data, err := os.ReadFile(o.PromptPath)
		if err != nil {
			return nil, err
		}
		packets = append(packets, string(data))
		heads := []any{}
		for _, m := range b629Hunk.FindAllStringSubmatch(string(data), -1) {
			heads = append(heads, m[1])
		}
		if editDuring {
			if err := os.WriteFile(filepath.Join(fx.root, "b.txt"), []byte("moved after freeze\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		answer := ledger.Object{{Key: "passed", Value: true}, {Key: "summary", Value: "checked all files"}, {Key: "reviewed_hunks", Value: heads}, {Key: "findings", Value: []any{}}, {Key: "needs_file", Value: []any{}}}

		checks := []any{}
		for _, line := range strings.Split(string(data), "\n") {
			if raw, ok := strings.CutPrefix(line, "file_check: "); ok {
				check, err := ledger.DecodeObject([]byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				checks = append(checks, ledger.Object{{Key: "id", Value: check.Get("file")}, {Key: "resolved", Value: true}, {Key: "why", Value: "checked this file"}, {Key: "current_lines", Value: check.Get("content_hash")}})
			}
		}
		if len(checks) > 0 {
			answer.Set("resolved", checks)
		}
		return ledger.Object{{Key: "status", Value: "ok"}, {Key: "provider", Value: "anthropic"}, {Key: "model", Value: "claude-x"}, {Key: "answer", Value: answer}, {Key: "usage", Value: ledger.Object{{Key: "tokens_in", Value: 1000.0}, {Key: "tokens_out", Value: 300.0}}}}, nil
	}
	return fx, w, &calls, &packets
}

func b1046Ticket(t *testing.T, fx *b488Fix, w *TicketRunner, file string) ledger.Object {
	t.Helper()
	content := readFile(t, filepath.Join(fx.root, file))
	id := fx.ticket(t, "r1", "L", file, sha(content))
	n, poison, err := w.RunTicket(id)
	if err != nil || poison || n != 1 {
		t.Fatalf("RunTicket=%d,%v,%v", n, poison, err)
	}
	data, err := os.ReadFile(filepath.Join(fx.root, ".code-forge", "reviews", "r1", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := ledger.DecodeObject(data)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestB1046FrozenBlockDiff(t *testing.T) {
	fx, w, calls, packets := b1046Fixture(t, b545Cfg, false)
	before, err := gitx.Run(fx.root, "diff", "--cached")
	if err != nil {
		t.Fatal(err)
	}
	first := b1046Ticket(t, fx, w, "a.txt")
	second := b1046Ticket(t, fx, w, "b.txt")
	if first.Get("review_scope") != "block_diff" || second.Get("approved") != true || *calls != 1 {
		t.Fatalf("calls=%d first=%s second=%s", *calls, mustJSON(t, first), mustJSON(t, second))
	}
	tree, _ := first.Get("tree_sha").(string)
	if len(tree) != 40 {
		t.Fatalf("no frozen commit: %v", first)
	}
	content, err := gitx.Run(fx.root, "show", tree+":a.txt")
	if err != nil || content != "hello\nworld\n" {
		t.Fatalf("frozen a.txt=%q err=%v", content, err)
	}
	if !strings.Contains((*packets)[0], "### a.txt") || !strings.Contains((*packets)[0], "### b.txt") || !strings.Contains((*packets)[0], tree) {
		t.Fatal("packet did not contain the whole frozen block")
	}
	after, err := gitx.Run(fx.root, "diff", "--cached")
	if err != nil || before != after {
		t.Fatal("review changed the live index")
	}
}

func TestB1046FrozenGuards(t *testing.T) {
	// Positive control makes absence of the new frozen route fail on the base.
	fx, w, _, _ := b1046Fixture(t, b545Cfg, false)
	control := b1046Ticket(t, fx, w, "a.txt")
	if control.Get("review_scope") != "block_diff" {
		t.Fatal("frozen control did not run")
	}
	for _, tc := range []struct {
		name, cfg string
		move      bool
	}{
		{"high-tier", `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"proof":{"tiers":{"high":{"paths":["b.txt"]}}}}`, false},
		{"oversize", `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"review":{"budgets":{"full_in":1}}}`, false},
		{"concurrent-edit", b545Cfg, true},
		{"new-owned-file", b545Cfg, false},
		{"sensitive", b545Cfg, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, w, calls, packets := b1046Fixture(t, tc.cfg, tc.move)
			if tc.name == "sensitive" {
				if err := os.MkdirAll(filepath.Join(fx.root, "payments"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(fx.root, "payments", "b.txt"), []byte("money code\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","payments/b.txt"],"kind":"light"}}`)
			}
			if tc.name == "new-owned-file" {
				fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["*.txt"],"kind":"light"}}`)
				spawn := w.ReviewSession
				w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
					res, err := spawn(o)
					if e := os.WriteFile(filepath.Join(fx.root, "c.txt"), []byte("new during review\n"), 0o644); e != nil {
						t.Fatal(e)
					}
					return res, err
				}
			}
			out := b1046Ticket(t, fx, w, "a.txt")
			if tc.move || tc.name == "new-owned-file" {
				if out.Get("approved") == true || out.Get("status") != "stale" {
					t.Fatalf("approved moved snapshot: %s", mustJSON(t, out))
				}
			} else if out.Get("review_scope") == "block_diff" || out.Get("status") != "reviewed" || out.Get("approved") != true || *calls != 1 || out.Get("tree_sha") != nil || len(*packets) != 1 || strings.Contains((*packets)[0], "### b.txt\n") {
				t.Fatalf("per-file fallback failed: calls=%d out=%s", *calls, mustJSON(t, out))
			}
		})
	}
}
