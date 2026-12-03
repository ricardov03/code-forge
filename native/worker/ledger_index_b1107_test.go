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
	// Result slices are copied, but their immutable values must be reused.
	// Keep identities so rebuilding a fresh index cannot reset the byte budget
	// and conceal a full-history reread.
	firstRow := reflect.ValueOf(rows[0]).UnsafePointer()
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
	firstField := &objects[0][0]
	ordered, wantObjects, objects = nil, nil, nil

	// Count physical input instead of elapsed time: a shared runner may pause
	// even a cache hit, while rereading history must always fail this guard.
	bytesRead := func() int64 {
		workerLedgerCache.Lock()
		defer workerLedgerCache.Unlock()
		return workerLedgerCache.index.BytesRead()
	}
	info, err := os.Stat(filepath.Join(dir, "p.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	coldBytes := bytesRead()
	if coldBytes != info.Size() {
		t.Fatalf("cold ledger bytes read = %d, want %d", coldBytes, info.Size())
	}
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
		if reflect.ValueOf(r[0]).UnsafePointer() != firstRow || &o[0][0] != firstField {
			t.Fatalf("cycle %d: warm read reparsed cached history", cycle)
		}
		if elapsed := time.Since(start); elapsed > worst {
			worst = elapsed
		}
		if got := bytesRead(); got != coldBytes {
			t.Fatalf("cycle %d: warm ledger bytes read = %d, want %d (no history rereads)", cycle, got, coldBytes)
		}
	}
	// A real append must advance both views and the byte counter, proving the
	// unchanged warm counter above was not just an unused measurement.
	const appended = "{\"run\":\"r1\",\"n\":40000}\n"
	f, err = os.OpenFile(filepath.Join(dir, "p.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString(appended)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("append: write=%v close=%v", writeErr, closeErr)
	}
	for cycle := 0; cycle < 2; cycle++ {
		r, err := w.readRows()
		if err != nil || len(r) != 40001 || !reflect.DeepEqual(r[40000], map[string]any{"run": "r1", "n": float64(40000)}) {
			t.Fatalf("append cycle %d: rows=%d %v", cycle, len(r), err)
		}
		o, err := w.readObjects()
		if err != nil || len(o) != 40001 || o[40000].Get("n") != float64(40000) || o[40000].Get("run") != "r1" {
			t.Fatalf("append cycle %d: objects=%d %v", cycle, len(o), err)
		}
		if reflect.ValueOf(r[0]).UnsafePointer() != firstRow || &o[0][0] != firstField {
			t.Fatalf("append cycle %d: tail read reparsed cached history", cycle)
		}
		if got, want := bytesRead(), coldBytes+int64(len(appended)); got != want {
			t.Fatalf("append cycle %d: ledger bytes read = %d, want %d (tail only)", cycle, got, want)
		}
	}
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	if mem.HeapAlloc >= 120<<20 {
		t.Fatalf("heap after 20 ticket cycles = %.1f MB, want <120 MB", float64(mem.HeapAlloc)/(1<<20))
	}
	t.Logf("40000 rows, 20 warm cycles: %d history bytes reread, heap %.1f MB, worst read pair %v (diagnostic only)", bytesRead()-coldBytes-int64(len(appended)), float64(mem.HeapAlloc)/(1<<20), worst)
	runtime.KeepAlive(w)
}
