package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
	"github.com/ricardov03/code-forge/native/worker"
)

// Seed the signed result of the capped fix loop's one L3 patch check. The
// real worker serves subsequent tickets; only the judge executable is fake.
func b1102Worker(t *testing.T, severity, verdict string) (*b489Fix, *worker.TicketRunner, []byte, string, string) {
	t.Helper()
	f := newB489Fix(t)
	t.Setenv("CODE_FORGE_RUN_ID", "")
	if err := os.Unsetenv("CODE_FORGE_RUN_ID"); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{"version": 1.0, "provider": "anthropic", "levels": map[string]any{"L2": map[string]any{"model": "claude-x"}, "L3": map[string]any{"model": "claude-x"}}, "native": map[string]any{"daemon": false}}
	h := config.Hash(cfg)
	if err := state.UpdateRun(f.home, "r1", func(rec *ledger.Object) error {
		data, _ := ledger.Stringify(cfg, false)
		snapshot, _ := ledger.DecodeObject(data)
		rec.Set("config", ledger.Object{{Key: "hash", Value: h}, {Key: "snapshots", Value: ledger.Object{{Key: h, Value: snapshot}}}})
		blocks := rec.Get("blocks").(ledger.Object)
		entry := blocks.Get("B1").(ledger.Object)
		entry.Set("kind", "light")
		blocks.Set("B1", entry)
		rec.Set("blocks", blocks)
		data, _ = ledger.Stringify(b950Grant(), false)
		grant, _ := ledger.DecodeObject(data)
		rec.Set("autopilot", grant)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	key := b564Read(t, filepath.Join(f.home, ".code-forge", "runs", "r1.key"))
	write := func(row ledger.Object) error { _, err := state.WriteSigned(f.home, "r1", row); return err }
	if err := write(ledger.Object{{Key: "event", Value: "review.frozen_fallback"}, {Key: "block", Value: "B1"}}); err != nil {
		t.Fatal(err)
	}
	hash := b489Sha("hello\nworld\n")
	s := review.NewFileState("a.txt", "L2", true)
	s.Set("round", 3.0)
	s.Set("status", "stopped")
	s.Set("stop_content_hash", hash)
	s.Set("next", ledger.Object{{Key: "action", Value: "stop"}, {Key: "reason", Value: "l3_patch_exhausted"}})
	if severity != "" {
		s.Set("open", []any{ledger.Object{{Key: "id", Value: "F1"}, {Key: "file", Value: "a.txt"}, {Key: "line_start", Value: 2.0}, {Key: "line_end", Value: 2.0}, {Key: "severity", Value: severity}, {Key: "claim", Value: "word choice may confuse readers"}, {Key: "evidence", Value: "line 2 says world"}}})
	}
	if err := worker.SaveState(worker.SaveRequest{Home: f.home, RunID: "r1", Block: "B1", File: "a.txt", ContentRoot: f.root, Key: key, State: s, WriteRow: write}); err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	t.Setenv("FAKE_DIR", fake)
	t.Setenv("FAKE_VERDICT", verdict)
	if err := os.WriteFile(b533Which(t), []byte(b612Claude), 0755); err != nil {
		t.Fatal(err)
	}
	runner, _, fail, reason, _ := workerServePlan(f.home, workerServeArgs{runID: "r1"})
	if fail != nil || reason != 0 || runner == nil {
		t.Fatalf("worker plan: failure=%v reason=%v", fail != nil, reason)
	}
	runner.Key = key
	runner.RunRootDir = t.TempDir()
	return f, runner, key, hash, fake
}

func b1102Serve(t *testing.T, f *b489Fix, w *worker.TicketRunner, hash, nonce string) ledger.Object {
	t.Helper()
	id := ticket.ReviewID(ticket.Parts{Run: "r1", Block: "B1", File: "a.txt", ContentHash: hash})
	if nonce != "" {
		id = b489Sha(id + nonce)[:24]
	}
	data, _ := ledger.Stringify(ledger.Object{{Key: "ticket", Value: id}, {Key: "run", Value: "r1"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.txt"}, {Key: "content_hash", Value: hash}, {Key: "enqueued_at", Value: "2026-12-03T00:00:00.000Z"}}, false)
	b460Write(t, filepath.Join(worker.QueueDir(f.root), id+".json"), string(data)+"\n")
	done, poison, err := w.RunTicket(id)
	if err != nil || done != 1 || poison {
		t.Fatalf("RunTicket=%d %v %v", done, poison, err)
	}
	out, err := ledger.DecodeObject(b564Read(t, filepath.Join(f.root, ".code-forge", "reviews", "r1", id+".json")))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func b1102Decisions(t *testing.T, f *b489Fix, key []byte) (int, int) {
	t.Helper()
	waived, backlog := 0, 0
	for _, line := range strings.Split(string(b564Read(t, filepath.Join(f.home, ".code-forge", "ledger", "unit.jsonl"))), "\n") {
		row, err := ledger.DecodeObject([]byte(line))
		if err != nil {
			continue
		}
		if row.Get("event") != "review.waived" && row.Get("event") != "autopilot.found" {
			continue
		}
		verified, err := sign.VerifyRow(row.Map(), key)
		if err != nil || !verified.OK {
			t.Fatalf("unsigned decision: %s", line)
		}
		if row.Get("event") == "review.waived" {
			if row.Get("by") != "agent" || row.Get("verdict") != "agree" || row.Get("severity") != "warning" {
				t.Fatalf("invalid waiver: %s", line)
			}
			waived++
		} else {
			if row.Get("state") != "backlog" {
				t.Fatalf("not backlog: %s", line)
			}
			backlog++
		}
	}
	return waived, backlog
}

func TestB1102RemainingWarnings(t *testing.T) {
	for _, verdict := range []string{"agree", "disagree", "broken"} {
		t.Run(verdict, func(t *testing.T) {
			f, w, key, hash, fake := b1102Worker(t, "warning", verdict)
			first := b1102Serve(t, f, w, hash, "")
			b1102Serve(t, f, w, hash, "-again")
			waived, backlog := b1102Decisions(t, f, key)
			wantWaived, wantBacklog, calls := 0, 1, 1
			if verdict == "agree" {
				wantWaived, wantBacklog = 1, 0
			} else if verdict == "broken" {
				calls = 2
			}
			if waived != wantWaived || backlog != wantBacklog {
				t.Fatalf("waivers=%d backlog=%d, want %d/%d; result=%v", waived, backlog, wantWaived, wantBacklog, first)
			}
			data, _ := os.ReadFile(filepath.Join(fake, "calls"))
			if strings.Count(string(data), "x") != calls {
				t.Fatalf("judge calls=%q, want %d across repeated tickets", data, calls)
			}
			if backlog == 1 {
				plan := string(b564Read(t, filepath.Join(f.root, ".code-forge", "next-release.md")))
				if strings.Count(plan, "\n- [ ] ") != 1 {
					t.Fatalf("backlog plan=%q", plan)
				}
			}
			packets, _ := filepath.Glob(filepath.Join(fake, "stdin.*"))
			if len(packets) == 0 {
				t.Fatal("no judge packet")
			}
			packet := string(b564Read(t, packets[0]))
			if !strings.Contains(packet, "world") || !strings.Contains(packet, "word choice") {
				t.Fatalf("judge lacked current code/finding: %s", packet)
			}
		})
	}
}

func TestB1102CriticalAndEmpty(t *testing.T) {
	for _, severity := range []string{"critical", ""} {
		t.Run("open-"+severity, func(t *testing.T) {
			f, w, key, hash, fake := b1102Worker(t, severity, "agree")
			out := b1102Serve(t, f, w, hash, "")
			waived, backlog := b1102Decisions(t, f, key)
			if waived != 0 || backlog != 0 || out.Get("status") != "stopped" {
				t.Fatalf("result=%v waiver/backlog=%d/%d", out, waived, backlog)
			}
			data, _ := os.ReadFile(filepath.Join(fake, "calls"))
			if len(data) != 0 {
				t.Fatalf("unnecessary judge session: %q", data)
			}
		})
	}
}
