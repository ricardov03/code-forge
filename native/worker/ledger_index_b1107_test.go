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
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1107WorkerLedgerBudget(t *testing.T) {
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
	for i := 0; i < 40000; i++ {
		fmt.Fprintf(out, "{\"run\":\"r%d\",\"event\":\"review.result\",\"block\":\"B%d\",\"file\":\"a.go\",\"content_hash\":\"%064d\",\"reason\":\"%s\",\"n\":%d}\n", i%8, i%20, i, strings.Repeat("x", 280), i)
	}
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	w := &TicketRunner{Home: home, Slug: "p", RunID: "r1"}
	// Full reads are the oracle, including rows belonging to other runs.
	want, err := ledger.ReadAllRows(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := w.readRows()
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("full read mismatch: %v", err)
	}
	want = nil
	rows = nil
	ordered, err := ledger.ReadAllOrdered(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantObjects := make([]ledger.Object, 0, len(ordered))
	for _, value := range ordered {
		if o, ok := value.(ledger.Object); ok {
			wantObjects = append(wantObjects, o)
		}
	}
	objects, err := w.readObjects()
	if err != nil || !reflect.DeepEqual(objects, wantObjects) {
		t.Fatalf("ordered full read mismatch: %v", err)
	}
	ordered, wantObjects, objects = nil, nil, nil

	var worst time.Duration
	for cycle := 0; cycle < 20; cycle++ {
		start := time.Now()
		r, err := w.readRows()
		if err != nil || len(r) != 40000 {
			t.Fatalf("cycle %d: rows=%d %v", cycle, len(r), err)
		}
		o, err := w.readObjects()
		if err != nil || len(o) != 40000 {
			t.Fatalf("cycle %d: objects=%d %v", cycle, len(o), err)
		}
		if elapsed := time.Since(start); elapsed > worst {
			worst = elapsed
		}
	}
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	if mem.HeapAlloc >= 120<<20 {
		t.Fatalf("heap after 20 ticket cycles = %.1f MB, want <120 MB", float64(mem.HeapAlloc)/(1<<20))
	}
	if worst >= 20*time.Millisecond {
		t.Fatalf("warm ticket ledger reads = %v, want <20ms", worst)
	}
	t.Logf("40000 rows, 20 cycles: heap %.1f MB, worst read pair %v", float64(mem.HeapAlloc)/(1<<20), worst)
	runtime.KeepAlive(w)
}
