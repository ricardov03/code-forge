package worker

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1135CallerEquality(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	home := t.TempDir()
	dir := filepath.Join(home, ".code-forge", "ledger")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	all := []any{nil, float64(42)}
	for _, run := range []string{"other", "r1"} {
		for _, event := range []string{"review.route", "review.route_timeout", "review.frozen_fallback", "autopilot.decision", "review.schema_invalid", "review.needs_file_timeout"} {
			row := ledger.ObjectFromMap(map[string]any{"run": run, "event": event, "block": "B1", "file": "a.go", "content_hash": "hash", "ticket": "ticket", "level": "L2", "provider": "anthropic", "model": "claude-x", "packet_hash": "packet", "role": "reviewer", "scope": "review:substitute", "acted": false, "retry": true, "attempt": float64(1), "requested_paths": []any{"a.go"}})
			signed, err := sign.SignRow(row.Map(), key)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := ledger.Stringify(signed, false)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := ledger.ParseRow(raw)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, parsed)
		}
	}
	for _, value := range all {
		raw, err := ledger.Stringify(value, false)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(filepath.Join(dir, "p.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Write(append(raw, '\n'))
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	disk := &TicketRunner{Home: home, Slug: "p", RunID: "r1", Key: key}
	full := &TicketRunner{RunID: "r1", Key: key, ReadRows: func() ([]any, error) { return all, nil }}
	rows, err := disk.readRunRows()
	if err != nil {
		t.Fatal(err)
	}
	objects, err := disk.readRunObjects()
	if err != nil {
		t.Fatal(err)
	}
	want := []any{}
	for _, raw := range all {
		if row, ok := raw.(map[string]any); ok && row["run"] == "r1" {
			want = append(want, row)
		}
	}
	if len(rows) != 6 || !reflect.DeepEqual(rows, want) {
		t.Fatalf("run rows differ from full projection: %#v", rows)
	}
	fromFull, err := full.readRunObjects()
	if err != nil || !reflect.DeepEqual(objects, fromFull) {
		t.Fatalf("ordered seam differs: %v", err)
	}
	// Compare actual run-only decisions to the existing full-view consumers.
	for _, tc := range []struct {
		name    string
		compare func() bool
	}{
		{"frozenRetired", func() bool {
			got, e := disk.frozenRetired("B1")
			want, e2 := full.frozenRetired("B1")
			return e == nil && e2 == nil && got && got == want
		}},
		{"schemaHistory", func() bool {
			a, b, e := schemaHistory(disk.readRunRows, key, "r1", "a.go", "hash")("packet", "L2", "reviewer")
			x, y, e2 := schemaHistory(full.readRows, key, "r1", "a.go", "hash")("packet", "L2", "reviewer")
			return e == nil && e2 == nil && a == 1 && a == x && b == y
		}},
		{"needsFileCarry", func() bool {
			got, e := needsFileCarry(disk.readRunRows, key, "r1", "B1", "a.go")()
			want, e2 := needsFileCarry(full.readRows, key, "r1", "B1", "a.go")()
			return e == nil && e2 == nil && got != nil && reflect.DeepEqual(got, want)
		}},
		{"routeOutcomes", func() bool {
			got := routeBenchStreaks(rows, key, "r1")
			return len(got) == 1 && got[benchRoute{"L2", "anthropic", "claude-x"}] == 1 && reflect.DeepEqual(got, routeBenchStreaks(all, key, "r1"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.compare() {
				t.Fatal("run view differs from full view")
			}
		})
	}
	// Run-local writes agree with the full-history route-streak oracle.
	route := benchRoute{"L2", "anthropic", "claude-x"}
	watch := newRouteWatch()
	watch.order = []benchRoute{route}
	watch.seen[route] = &routeSeen{timedOut: true}
	gotOutcomes, wantOutcomes := []ledger.Object{}, []ledger.Object{}
	disk.writeRouteOutcomes("next", watch, func(row ledger.Object) error { gotOutcomes = append(gotOutcomes, row); return nil })
	watch.writeOutcomes("next", routeBenchStreaks(all, key, "r1"), func(row ledger.Object) error { wantOutcomes = append(wantOutcomes, row); return nil })
	if len(gotOutcomes) != 2 || !reflect.DeepEqual(gotOutcomes, wantOutcomes) {
		t.Fatalf("route outcome writes: %#v want %#v", gotOutcomes, wantOutcomes)
	}
	if !disk.substAskedBefore("B1", "a.go", "hash") {
		t.Fatal("signed substitute decision lost")
	}
	writes := 0
	disk.WriteRow = func(ledger.Object) error { writes++; return nil }
	sameRoute := ledger.ObjectFromMap(map[string]any{"level": "L2", "provider": "anthropic", "model": "claude-x"})
	if ok, err := disk.writeRouteRows("ticket", nil, []ledger.Object{sameRoute}); err != nil || !ok || writes != 0 {
		t.Fatalf("route dedup differs: %v %v writes=%d", ok, err, writes)
	}
	// Full history is still byte/shape compatible, including non-object rows.
	history, err := disk.readRows()
	if err != nil || !reflect.DeepEqual(history, all) {
		t.Fatalf("history changed: %v", err)
	}
	// Run switching cannot leak prior rows through a reused runner.
	disk.RunID = "other"
	switched, err := disk.readRunRows()
	if err != nil || len(switched) != 6 || switched[0].(map[string]any)["run"] != "other" {
		t.Fatalf("run switch: %#v %v", switched, err)
	}
	full.ReadRows = func() ([]any, error) { return nil, os.ErrPermission }
	if _, err := full.readRunRows(); err != os.ErrPermission {
		t.Fatalf("read error lost: %v", err)
	}
}

func TestB1135WorkerLedgerBudget(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".code-forge", "ledger")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "p.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	out := bufio.NewWriter(f)
	for i := 0; i < 60000; i++ {
		fmt.Fprintf(out, "{\"run\":\"r%d\",\"event\":\"review.result\",\"block\":\"B%d\",\"file\":\"a.go\",\"content_hash\":\"%064d\",\"reason\":\"%s\",\"n\":%d}\n", i%5, i%20, i, strings.Repeat("x", 280), i)
	}
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	w := &TicketRunner{Home: home, Slug: "p", RunID: "r1"}
	for cycle := 0; cycle < 20; cycle++ {
		rows, err := w.readRunRows()
		if err != nil || len(rows) != 12000 {
			t.Fatalf("cycle %d rows=%d %v", cycle, len(rows), err)
		}
		objects, err := w.readRunObjects()
		if err != nil || len(objects) != 12000 {
			t.Fatalf("cycle %d objects=%d %v", cycle, len(objects), err)
		}
	}
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	if mem.HeapAlloc >= 120<<20 {
		t.Fatalf("five-run ledger heap %.1f MiB, want <120 MiB", float64(mem.HeapAlloc)/(1<<20))
	}
	t.Logf("five runs / 60000 rows; retained 12000: heap %.1f MiB", float64(mem.HeapAlloc)/(1<<20))
	runtime.KeepAlive(w)
}
