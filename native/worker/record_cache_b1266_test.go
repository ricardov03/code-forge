package worker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ricardov03/code-forge/native/state"
)

func TestB1266RecordCacheSameResults(t *testing.T) {
	var want string
	for _, mode := range []string{"0", "1"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RECORD_CACHE", mode)
			clock := fixedNow
			fx, w, _ := b497Fixture(t, &clock)
			ids := []string{fx.ticket(t, "r1", "B1", "a.txt", sha("hello\nworld\n")), fx.ticket(t, "r1", "B2", "b.txt", sha("one\nWARNME\n"))}
			before := state.RecordParses()
			for _, id := range ids {
				if n, p, err := w.RunTicket(id); n != 1 || p || err != nil {
					t.Fatalf("ticket %s: %d %v %v", id, n, p, err)
				}
			}
			// Existing parity normalizer removes nondeterministic ids, timestamps,
			// signatures and fixture paths while preserving outcomes and row bodies.
			got := b497Normalize(b497Files(t, fx, ids))
			if mode == "0" {
				want = got
			} else if got != want {
				t.Fatalf("cache changed ticket outcomes or ledger rows\non=%s\noff=%s", got, want)
			}
			n := state.RecordParses() - before
			if mode == "1" && n != 1 {
				t.Fatalf("cached ticket scenario parses=%d, want 1", n)
			}
			if mode == "0" && n < 2 {
				t.Fatalf("diagnostic cache-off parses=%d, want >=2", n)
			}
			t.Logf("cache=%s ticket_parses=%d outcomes_and_signed_rows_equal=true", mode, n)
		})
	}
}

func TestB1266ParseOncePerChange(t *testing.T) {
	t.Setenv("CODE_FORGE_RECORD_CACHE", "1")
	fx := newB488Fix(t)
	clock := fixedNow
	w := fx.runner(&clock)
	w.Cfg = map[string]any{"review": map[string]any{"file_loop": "watch"}}
	blocks := map[string]any{}
	for i := 0; i < 1024; i++ {
		blocks[fmt.Sprintf("B%d", i)] = map[string]any{"status": "closed", "base_sha": strings.Repeat("a", 40), "owned_files": []string{"a.txt"}, "facts_excerpt": strings.Repeat("verified repository fact. ", 1640)}
	}
	record := map[string]any{"run_id": "r1", "project": "unit", "workspace": fx.root, "status": "active", "blocks": blocks}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 40*1024*1024 {
		t.Fatalf("fixture too small: %d bytes", len(data))
	}
	fx.record(t, string(data))
	ids := []string{}
	for i := 0; i < 8; i++ {
		ids = append(ids, fx.ticket(t, "r1", fmt.Sprintf("B%d", i), fmt.Sprintf("gone%d.txt", i), "deleted"))
	}
	before := state.RecordParses()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, _, err := w.ConfigInForce(); err != nil {
				t.Error(err)
			}
			if _, err := w.RunRecord(); err != nil {
				t.Error(err)
			}
			if n, p, e := w.RunTicket(id); n != 1 || p || e != nil {
				t.Errorf("ticket %s: %d %v %v", id, n, p, e)
			}
		}(id)
	}
	wg.Wait()
	if n := state.RecordParses() - before; n != 1 {
		t.Fatalf("8 tickets parsed %d times, want 1", n)
	}
	idle := state.RecordParses()
	loop := &Loop{Runner: w}
	watch := &Watch{Runner: w}
	for i := 0; i < 10; i++ {
		if err := loop.ExpiryCheck(); err != nil {
			t.Fatal(err)
		}
		if err := watch.Tick(nil); err != nil {
			t.Fatal(err)
		}
		if _, err := w.RunRecord(); err != nil {
			t.Fatal(err)
		}
	}
	if n := state.RecordParses() - idle; n != 0 {
		t.Fatalf("10 idle ticks parsed %d times, want 0", n)
	}
	// A real record write invalidates the shared view across all readers.
	path := filepath.Join(fx.home, ".code-forge", "runs", "r1.json")
	if err := os.WriteFile(path+".b1266-next", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".b1266-next", path); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RunRecord(); err != nil {
		t.Fatal(err)
	}
	if n := state.RecordParses() - before; n != 2 {
		t.Fatalf("one record write: parses=%d want 2", n)
	}
	// Run the same eight queued stale tickets and idle readers with the
	// diagnostic switch off; count actual parses rather than inferring a baseline.
	t.Setenv("CODE_FORGE_RECORD_CACHE", "0")
	oldFX := newB488Fix(t)
	oldFX.record(t, string(data))
	old := oldFX.runner(&clock)
	old.Cfg = w.Cfg
	oldIDs := []string{}
	for i := 0; i < 8; i++ {
		oldIDs = append(oldIDs, oldFX.ticket(t, "r1", fmt.Sprintf("B%d", i), fmt.Sprintf("gone%d.txt", i), "deleted"))
	}
	oldBefore := state.RecordParses()
	for _, id := range oldIDs {
		if _, _, err := old.ConfigInForce(); err != nil {
			t.Fatal(err)
		}
		if _, err := old.RunRecord(); err != nil {
			t.Fatal(err)
		}
		if n, p, e := old.RunTicket(id); n != 1 || p || e != nil {
			t.Fatalf("uncached ticket: %d %v %v", n, p, e)
		}
	}
	oldTickets := state.RecordParses() - oldBefore
	oldIdle := state.RecordParses()
	oldLoop := &Loop{Runner: old}
	oldWatch := &Watch{Runner: old}
	for i := 0; i < 10; i++ {
		if err := oldLoop.ExpiryCheck(); err != nil {
			t.Fatal(err)
		}
		if err := oldWatch.Tick(nil); err != nil {
			t.Fatal(err)
		}
		if _, err := old.RunRecord(); err != nil {
			t.Fatal(err)
		}
	}
	if oldTickets < 24 || state.RecordParses()-oldIdle < 40 {
		t.Fatalf("uncached counter did not observe ticket/tick reads: tickets=%d idle=%d", oldTickets, state.RecordParses()-oldIdle)
	}
	t.Logf("record_bytes=%d tickets=8 parses=1 writes=1 total_parses=2 idle_ticks=10 idle_parses=0 cache_off_ticket_parses=%d cache_off_idle_parses=%d", len(data), oldTickets, state.RecordParses()-oldIdle)
}

func TestB1266WorkerWarningOnce(t *testing.T) {
	fx := newB488Fix(t)
	clock := fixedNow
	w := fx.runner(&clock)
	fx.record(t, `{"padding":"`+strings.Repeat("x", 9*1024*1024)+`"}`)
	bigRecordLog.Lock()
	previous := bigRecordLog.warned
	bigRecordLog.warned = false
	bigRecordLog.Unlock()
	t.Cleanup(func() { bigRecordLog.Lock(); bigRecordLog.warned = previous; bigRecordLog.Unlock() })
	var log bytes.Buffer
	w.SessionDeps.Stderr = &log
	lines := []string{}
	w.Warn = func(_, s string) { lines = append(lines, s) }
	for i := 0; i < 3; i++ {
		if _, err := w.RunRecord(); err != nil {
			t.Fatal(err)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "run r1 record is 9.0 MB") || !strings.Contains(lines[0], "run end --run r1") {
		t.Fatalf("warning lines=%v", lines)
	}
	if strings.Count(log.String(), "\n") != 1 || !strings.Contains(log.String(), "run end --run r1") {
		t.Fatalf("worker log=%q", log.String())
	}
	// A fresh caller may mutate the result without poisoning another ticket.
	a, _, _ := w.readRecord()
	a.Set("padding", "changed")
	b, _, _ := w.readRecord()
	if reflect.DeepEqual(a, b) {
		t.Fatal("mutating worker reader poisoned cache")
	}
}
