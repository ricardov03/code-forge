package worker

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
)

func b1047Ticket(t *testing.T, fx *b488Fix, w *TicketRunner, block, file string) ledger.Object {
	t.Helper()
	id := fx.ticket(t, "r1", block, file, sha(readFile(t, filepath.Join(fx.root, file))))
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

func b1047Rows(t *testing.T, w *TicketRunner) []ledger.Object {
	t.Helper()
	rows, err := w.readObjects()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestB1047CheckedFiles(t *testing.T) {
	for _, mode := range []string{"clean", "missing", "duplicate", "wrong-hash", "invalid-checked-claim"} {
		t.Run(mode, func(t *testing.T) {
			fx, w, _, _ := b1046Fixture(t, b545Cfg, false)
			spawn := w.ReviewSession
			w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
				res, err := spawn(o)
				if err != nil {
					return res, err
				}
				answer, _ := res.Get("answer").(ledger.Object)
				checks, _ := answer.Get("resolved").([]any)
				if len(checks) > 0 {
					switch mode {
					case "missing":
						checks = checks[:1]
					case "duplicate":
						checks[1] = checks[0]
					case "invalid-checked-claim":
						answer.Set("findings", []any{ledger.Object{{Key: "id", Value: "N1"}, {Key: "file", Value: "a.txt"}, {Key: "line_start", Value: 1.0}, {Key: "line_end", Value: 1.0}, {Key: "severity", Value: "nit"}, {Key: "category", Value: "clarity"}, {Key: "claim", Value: "check naming"}, {Key: "evidence", Value: "line one"}, {Key: "fix", Value: "use clearer name"}}})
					case "wrong-hash":
						c := checks[1].(ledger.Object)
						c.Set("current_lines", "wrong")
					}
					answer.Set("resolved", checks)
					res.Set("answer", answer)
				}
				return res, nil
			}
			out := b1047Ticket(t, fx, w, "L", "a.txt")
			if mode == "clean" {
				tree, _ := out.Get("tree_sha").(string)
				session, _ := out.Get("review_session").(string)
				if len(tree) != 40 || len(session) != 24 {
					t.Fatalf("missing frozen citations: %s", mustJSON(t, out))
				}
			}
			rows := b1047Rows(t, w)
			approvals := 0
			reviewRows := []gatecheck.Row{}
			for _, r := range rows {
				reviewRows = append(reviewRows, r.Map())
				if r.Get("event") == "review.approved" {
					approvals++
					v, err := sign.VerifyRow(r.Map(), w.Key)
					if err != nil || !v.OK {
						t.Fatal("unsigned approval")
					}
					if r.Get("tree_sha") != out.Get("tree_sha") || r.Get("review_session") != out.Get("review_session") || r.Get("content_hash") == nil {
						t.Fatal("approval lacks frozen citation")
					}
				}
			}
			// A checked/no-findings claim contradicted by findings is a schema
			// miss, which the block brief explicitly requires to be unavailable.
			// Valid findings do take per-file review; that positive route is
			// asserted below in any-finding-enters-per-file, including a clean
			// per-file result and an exact session count.
			if mode == "invalid-checked-claim" && out.Get("reason") != "file-check-schema" {
				t.Fatalf("invalid checked claim bypassed the schema guard: %s", mustJSON(t, out))
			}
			if mode != "clean" {
				if out.Get("status") != "unavailable" || out.Get("approved") == true || approvals != 0 {
					t.Fatalf("schema miss approved: %s approvals=%d", mustJSON(t, out), approvals)
				}
				return
			}
			if out.Get("approved") != true || out.Get("review_scope") != "block_diff" || approvals != 2 {
				t.Fatalf("clean result=%s approvals=%d", mustJSON(t, out), approvals)
			}
			files := []gatecheck.File{}
			for _, file := range []string{"a.txt", "b.txt"} {
				h, err := gitx.ContentHash(fx.root, file)
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, gatecheck.File{File: file, Hash: h})
			}
			gate := gatecheck.Check("r1", "L", files, reviewRows, w.Key, nil, nil, false)
			if len(gate.Blockers) != 0 {
				t.Fatalf("signed frozen approvals refused: %+v", gate.Blockers)
			}
			if err := os.WriteFile(filepath.Join(fx.root, "b.txt"), []byte("changed after approval\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			files[1].Hash, _ = gitx.ContentHash(fx.root, "b.txt")
			gate = gatecheck.Check("r1", "L", files, reviewRows, w.Key, nil, nil, false)
			blocked := false
			for _, b := range gate.Blockers {
				if b.File == "b.txt" {
					blocked = true
				}
			}
			if !blocked {
				t.Fatal("close gate accepted a moved file hash")
			}
		})
	}
}

func TestB1047AuditAndFallback(t *testing.T) {
	t.Run("system1-risk-keeps-full-review", func(t *testing.T) {
		cfg := `{"levels":{"L2":{"model":"claude-x","provider":"anthropic"}},"review":{"single_reviewer_max_risk":3}}`
		fx, w, calls, packets := b1046Fixture(t, cfg, false)
		queries := 0
		server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			queries++
			out.Header().Set("Content-Type", "application/json")
			fmt.Fprint(out, `{"answers":{"risk":{"type":"score","score":2}}}`)
		}))
		defer server.Close()
		w.JevKey = "test-key"
		w.JevOpts.URL = server.URL
		out := b1047Ticket(t, fx, w, "L", "a.txt")
		if queries < 2 || *calls != 1 || out.Get("approved") != true || out.Get("review_scope") == "block_diff" || !strings.Contains((*packets)[0], "# Lens: full") {
			t.Fatalf("risk score lost: queries=%d calls=%d out=%s", queries, *calls, mustJSON(t, out))
		}
		matched := false
		for _, row := range b1047Rows(t, w) {
			if row.Get("event") == "review.plan" && row.Get("risk") == 2.0 {
				matched = true
			}
		}
		if !matched {
			t.Fatal("ordinary plan lost S1 risk")
		}
	})
	t.Run("money-path-keeps-full-review", func(t *testing.T) {
		fx, w, calls, packets := b1046Fixture(t, b545Cfg, false)
		if err := os.MkdirAll(filepath.Join(fx.root, "payments"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fx.root, "payments", "b.txt"), []byte("money code\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["payments/b.txt"],"kind":"light"}}`)
		out := b1047Ticket(t, fx, w, "L", "payments/b.txt")
		if *calls != 1 || out.Get("approved") != true || out.Get("review_scope") == "block_diff" || !strings.Contains((*packets)[0], "# Lens: full") {
			t.Fatalf("money path was not fully reviewed: %s", mustJSON(t, out))
		}
	})

	t.Run("hashed-full-audit", func(t *testing.T) {
		block := ""
		for i := 0; i < 100; i++ {
			candidate := fmt.Sprintf("Audit%d", i)
			sum := sha256.Sum256([]byte("r1\x00" + candidate))
			if binary.BigEndian.Uint64(sum[:8])%10 == 0 {
				block = candidate
				break
			}
		}
		if block == "" {
			t.Fatal("no audit sample")
		}
		fx, w, calls, _ := b1046Fixture(t, b545Cfg, false)
		fx.blocksRecord(t, `,"blocks":{"`+block+`":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","b.txt"],"kind":"light"}}`)
		audits := 0
		spawn := w.ReviewSession
		w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
			if o.RowExtra.Get("review_scope") == "block_diff_audit" {
				audits++
				data, err := os.ReadFile(o.PromptPath)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(data), "# Lens: full") {
					t.Fatal("audit was not full")
				}
			}
			return spawn(o)
		}
		out := b1047Ticket(t, fx, w, block, "a.txt")
		second := b1047Ticket(t, fx, w, block, "b.txt")
		if audits != 2 || *calls != 3 || out.Get("approved") != true || second.Get("approved") != true {
			t.Fatalf("audit calls=%d total=%d out=%s", audits, *calls, mustJSON(t, out))
		}
		recorded := 0
		for _, r := range b1047Rows(t, w) {
			if r.Get("event") == "review.frozen_audit" {
				recorded++
			}
		}
		if recorded != 2 {
			t.Fatalf("audit rows=%d", recorded)
		}
	})
	t.Run("any-finding-enters-per-file", func(t *testing.T) {
		fx, w, calls, _ := b1046Fixture(t, b545Cfg, false)
		spawn := w.ReviewSession
		w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
			res, err := spawn(o)
			if err != nil {
				return res, err
			}
			if o.RowExtra.Get("review_scope") == "block_diff" && *calls == 1 {
				answer := res.Get("answer").(ledger.Object)
				answer.Set("findings", []any{ledger.Object{{Key: "id", Value: "N1"}, {Key: "file", Value: "b.txt"}, {Key: "line_start", Value: 1.0}, {Key: "line_end", Value: 1.0}, {Key: "severity", Value: "nit"}, {Key: "category", Value: "clarity"}, {Key: "claim", Value: "check naming"}, {Key: "evidence", Value: "line one"}, {Key: "fix", Value: "use clearer name"}}})
				for _, raw := range answer.Get("resolved").([]any) {
					r := raw.(ledger.Object)
					if r.Get("id") == "b.txt" {
						r.Set("resolved", false)
					}
				}
				res.Set("answer", answer)
			}
			return res, nil
		}
		first := b1047Ticket(t, fx, w, "L", "a.txt")
		second := b1047Ticket(t, fx, w, "L", "b.txt")
		if first.Get("approved") != true || second.Get("approved") != true || second.Get("review_scope") == "block_diff" || *calls != 2 {
			t.Fatalf("did not review affected file: calls=%d first=%s second=%s", *calls, mustJSON(t, first), mustJSON(t, second))
		}
		for _, r := range b1047Rows(t, w) {
			if r.Get("event") == "review.approved" && r.Get("file") == "b.txt" && r.Get("tree_sha") != nil {
				t.Fatal("batch approved a file with a finding")
			}
		}
		if err := os.WriteFile(filepath.Join(fx.root, "b.txt"), []byte("edited again after finding\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		third := b1047Ticket(t, fx, w, "L", "b.txt")
		if third.Get("approved") != true || third.Get("review_scope") == "block_diff" || *calls != 3 {
			t.Fatalf("a new hash bypassed per-file review: calls=%d out=%s", *calls, mustJSON(t, third))
		}

	})
}
