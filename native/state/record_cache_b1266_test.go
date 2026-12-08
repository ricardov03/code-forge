package state

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1266RecordCacheMissOnRewrite(t *testing.T) {
	t.Setenv("CODE_FORGE_RECORD_CACHE", "1")
	home := t.TempDir()
	path := filepath.Join(home, ".code-forge", "runs", "r1.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	first := []byte(`{"blocks":{"B1":{"owned_files":["a.go"],"status":"open"}},"text":"\ud800"}`)
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, first)
	before := RecordParses()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ReadRun(home, "r1"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := RecordParses() - before; n != 1 {
		t.Fatalf("concurrent cold reads parsed %d times, want 1", n)
	}
	record, err := ReadRun(home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	block := record.Get("blocks").(ledger.Object).Get("B1").(ledger.Object)
	block.Set("status", "evil")
	block.Get("owned_files").([]any)[0] = "evil.go"
	record.Set("text", "evil")
	check, err := ReadRun(home, "r1")
	if err != nil {
		t.Fatal(err)
	}
	got := check.Get("blocks").(ledger.Object).Get("B1").(ledger.Object)
	if got.Get("status") != "open" || got.Get("owned_files").([]any)[0] != "a.go" || check.Get("text") == "evil" {
		t.Fatalf("cached object was mutated: %v", check)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	second := []byte(`{"blocks":{"B1":{"owned_files":["b.go"],"status":"done"}},"text":"\ud800"}`)
	write(path+".b1266-next", second)
	if err := os.Chtimes(path+".b1266-next", info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".b1266-next", path); err != nil {
		t.Fatal(err)
	}
	read := func(want string, parses uint64) {
		t.Helper()
		r, e := ReadRun(home, "r1")
		if e != nil {
			t.Fatal(e)
		}
		if r.Get("blocks").(ledger.Object).Get("B1").(ledger.Object).Get("status") != want {
			t.Fatalf("stale record: %v", r)
		}
		if n := RecordParses() - before; n != parses {
			t.Fatalf("parses = %d, want %d", n, parses)
		}
	}
	read("done", 2)
	write(path, first)
	later := info.ModTime().Add(time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	read("open", 3)
	t.Logf("concurrent parses=1 atomic_same_size_mtime=miss in_place_new_mtime=miss total_parses=%d", RecordParses()-before)
}
