package worker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
)

func c30FrozenTicket(t *testing.T, fx *b488Fix, w *TicketRunner, file string) ledger.Object {
	t.Helper()
	rec, _, err := w.readRecord()
	if err != nil {
		t.Fatal(err)
	}
	entry := rec.Get("blocks").(ledger.Object).Get("L").(ledger.Object)
	extra := []ledger.Field{}
	if rev := entry.Get("acceptance_revision"); rev != nil {
		extra = append(extra, ledger.Field{Key: "acceptance_revision", Value: rev})
	}
	id := fx.ticket(t, w.RunID, "L", file, sha(readFile(t, filepath.Join(fx.root, file))), extra...)
	n, poison, err := w.RunTicket(id)
	if err != nil || poison || n != 1 {
		t.Fatalf("ticket: %d %v %v", n, poison, err)
	}
	raw, err := os.ReadFile(filepath.Join(fx.root, ".code-forge", "reviews", w.RunID, id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := ledger.DecodeObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestC30FrozenCacheReuseAndGuards(t *testing.T) {
	for _, mode := range []string{"hit", "content", "hunks", "lens", "config", "context", "owned-peer", "acceptance", "revision", "disabled", "tampered", "ordinary", "audit"} {
		t.Run(mode, func(t *testing.T) {
			fx, w, calls, _ := b1046Fixture(t, b545Cfg, false)
			// An unchanged owned file is context even though it has no changed hunks.
			if err := os.WriteFile(filepath.Join(fx.root, "peer.txt"), []byte("peer one\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := gitx.Run(fx.root, "add", "peer.txt"); err != nil {
				t.Fatal(err)
			}
			if _, err := gitx.Run(fx.root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "peer context"); err != nil {
				t.Fatal(err)
			}
			// The fixture's a/b changes were unstaged; retain its original diff base.
			base, err := gitx.Run(fx.root, "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"`+strings.TrimSpace(base)+`","owned_files":["a.txt","b.txt","peer.txt"],"kind":"trivial"}}`)
			if err := os.WriteFile(filepath.Join(fx.root, "rules.md"), []byte("rule one\n"), 0600); err != nil {
				t.Fatal(err)
			}
			w.Cfg["context"] = map[string]any{"rules": []any{"rules.md"}}
			seed := c30FrozenTicket(t, fx, w, "a.txt")
			if seed.Get("approved") != true || seed.Get("review_scope") != "block_diff" || *calls != 1 {
				t.Fatalf("seed: calls=%d %s", *calls, mustJSON(t, seed))
			}
			files, _ := filepath.Glob(filepath.Join(fx.root, ".code-forge", "review-cache", "*", "*.json"))
			if len(files) != 1 {
				t.Fatalf("one whole-batch approval must seed the cache, got %v", files)
			}
			rec, _, err := w.readRecord()
			if err != nil {
				t.Fatal(err)
			}
			blocks := rec.Get("blocks").(ledger.Object)
			entry := blocks.Get("L").(ledger.Object)
			for n := 2; ; n++ {
				w.RunID = fmt.Sprintf("cache-run-%d", n)
				if frozenAuditSample(w.RunID, "L") == (mode == "audit") {
					break
				}
			}
			w.Key = bytes.Repeat([]byte{9}, 32)
			switch mode {
			case "content":
				if err := os.WriteFile(filepath.Join(fx.root, "b.txt"), []byte("changed peer\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "hunks":
				if err := os.WriteFile(filepath.Join(fx.root, "a.txt"), []byte("alternate base\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := gitx.Run(fx.root, "add", "a.txt"); err != nil {
					t.Fatal(err)
				}
				if _, err := gitx.Run(fx.root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "alternate diff"); err != nil {
					t.Fatal(err)
				}
				base, err := gitx.Run(fx.root, "rev-parse", "HEAD")
				if err != nil {
					t.Fatal(err)
				}
				entry.Set("base_sha", strings.TrimSpace(base))
				if err := os.WriteFile(filepath.Join(fx.root, "a.txt"), []byte("hello\nworld\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "lens":
				old, err := review.LensDir()
				if err != nil {
					t.Fatal(err)
				}
				dst := t.TempDir()
				names, err := os.ReadDir(old)
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range names {
					raw, err := os.ReadFile(filepath.Join(old, name.Name()))
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dst, name.Name()), append(raw, []byte("\nExtra review policy.\n")...), 0600); err != nil {
						t.Fatal(err)
					}
				}
				b1049LensDir(t, dst)
			case "config":
				w.Cfg["review"] = map[string]any{"max_rounds_low_risk": float64(1)}
			case "context":
				if err := os.WriteFile(filepath.Join(fx.root, "rules.md"), []byte("rule two\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "owned-peer":
				// Change an unchanged owned peer in the base as well as the live tree.
				if err := os.WriteFile(filepath.Join(fx.root, "peer.txt"), []byte("peer two\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := gitx.Run(fx.root, "add", "peer.txt"); err != nil {
					t.Fatal(err)
				}
				if _, err := gitx.Run(fx.root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "new peer context"); err != nil {
					t.Fatal(err)
				}
				base, err := gitx.Run(fx.root, "rev-parse", "HEAD")
				if err != nil {
					t.Fatal(err)
				}
				entry.Set("base_sha", strings.TrimSpace(base))
			case "acceptance":
				entry.Set("acceptance", []any{ledger.Object{{Key: "clause", Value: "new contract"}, {Key: "tests", Value: []any{"TestLegacy"}}}})
			case "revision":
				entry.Set("acceptance_revision", "new-revision")
			case "disabled":
				w.Cfg["review"] = map[string]any{"cache": false}
			case "tampered":
				raw, err := os.ReadFile(files[0])
				if err != nil {
					t.Fatal(err)
				}
				var cached map[string]any
				if err := json.Unmarshal(raw, &cached); err != nil {
					t.Fatal(err)
				}
				cached["mac"] = strings.Repeat("0", 64)
				raw, _ = json.Marshal(cached)
				if err := os.WriteFile(files[0], raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "ordinary":
				entry.Set("kind", "code")
			}
			blocks.Set("L", entry)
			rec.Set("blocks", blocks)
			rec.Set("run_id", w.RunID)
			raw, err := json.Marshal(rec.Map())
			if err != nil {
				t.Fatal(err)
			}
			writeJSON(t, filepath.Join(fx.home, ".code-forge", "runs", w.RunID+".json"), string(raw))
			before := *calls
			out := c30FrozenTicket(t, fx, w, "a.txt")
			wantHit := mode == "hit" || mode == "audit"
			if out.Get("approved") != true || (out.Get("source") == "cache") != wantHit {
				t.Fatalf("%s: calls=%d out=%s", mode, *calls-before, mustJSON(t, out))
			}
			wantCalls := 1
			if mode == "hit" {
				wantCalls = 0
			}
			if mode == "audit" {
				wantCalls = 2
			}
			if *calls-before != wantCalls {
				t.Fatalf("%s: sessions=%d want %d", mode, *calls-before, wantCalls)
			}
			if wantHit {
				rows, err := w.readObjects()
				if err != nil {
					t.Fatal(err)
				}
				approvals, audits := 0, 0
				for _, row := range rows {
					if row.Get("run") != w.RunID {
						continue
					}
					if row.Get("event") == "review.frozen_audit" {
						audits++
					}
					if row.Get("event") == "review.approved" {
						if row.Get("source") != "cache" || row.Get("from") == nil || row.Get("tree_sha") == nil {
							t.Fatalf("cache provenance missing: %s", mustJSON(t, row))
						}
						valid, err := sign.VerifyRow(row.Map(), w.Key)
						if err != nil || !valid.OK {
							t.Fatal("cache approval lacks current run signature")
						}
						approvals++
					}
				}
				if approvals != 2 || (mode == "audit" && audits != 2) {
					t.Fatalf("approvals=%d audits=%d", approvals, audits)
				}
				c30FrozenTicket(t, fx, w, "b.txt")
				if *calls-before != wantCalls {
					t.Fatal("peer reran batch or audit")
				}
			}
		})
	}
}
