package mvp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

func TestB1266SignedRowsIndexed(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{"runs", "ledger"} {
		if err := os.MkdirAll(filepath.Join(home, ".code-forge", dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	key := bytes.Repeat([]byte{7}, 32)
	keyPath := filepath.Join(home, ".code-forge", "runs", "r1.key")
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		t.Fatal(err)
	}
	record := ledger.Object{{Key: "run_id", Value: "r1"}, {Key: "project", Value: "p"}, {Key: "workspace", Value: home}, {Key: "status", Value: "active"}, {Key: "autopilot_target", Value: "2030-01-01T00:00:00Z"}}
	data, err := ledger.Stringify(record, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".code-forge", "runs", "r1.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	var content bytes.Buffer
	for i := 0; i < 1002; i++ {
		run := "r1"
		if i == 1001 {
			run = "foreign"
		}
		row, e := sign.SignRow(map[string]any{"run": run, "event": "session", "n": i}, key)
		if e != nil {
			t.Fatal(e)
		}
		if i == 1000 {
			row["n"] = "tampered"
		}
		b, e := json.Marshal(row)
		if e != nil {
			t.Fatal(e)
		}
		content.Write(b)
		content.WriteByte('\n')
	}
	path := filepath.Join(home, ".code-forge", "ledger", "p.jsonl")
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(content.Bytes())
	oracle := func() []map[string]any {
		t.Helper()
		raw, e := ledger.ReadAllRows(filepath.Dir(path), "p")
		if e != nil {
			t.Fatal(e)
		}
		out := []map[string]any{}
		for _, v := range raw {
			r, ok := v.(map[string]any)
			if !ok || r["run"] != "r1" {
				continue
			}
			v, e := sign.VerifyRow(r, key)
			if e == nil && v.OK {
				out = append(out, r)
			}
		}
		return out
	}
	before := SignedRowVerifications()
	check := func() {
		t.Helper()
		got, e := SignedRows(home, "r1", record)
		if e != nil || !reflect.DeepEqual(got, oracle()) {
			t.Fatalf("indexed rows differ from full reader: rows=%d err=%v", len(got), e)
		}
	}
	check()
	if n := SignedRowVerifications() - before; n != 1001 {
		t.Fatalf("cold verifications=%d want 1001", n)
	}
	for i := 0; i < 10; i++ {
		check()
		if _, e := RefreshClock(home, "r1", time.Now()); e != nil {
			t.Fatal(e)
		}
	}
	if n := SignedRowVerifications() - before; n != 1001 {
		t.Fatalf("ten ticks reverified rows: %d want 1001", n)
	}
	// Returning rows cannot expose the index's mutable maps to consumers.
	rows, _ := SignedRows(home, "r1", record)
	rows[0]["n"] = "changed"
	check()
	row, _ := sign.SignRow(map[string]any{"run": "r1", "event": "session", "n": 1002}, key)
	b, _ := json.Marshal(row)
	b = append(b, '\n')
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Write(b); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	check()
	if n := SignedRowVerifications() - before; n != 1002 {
		t.Fatalf("append verifications=%d want 1002", n)
	}
	// Atomic replacement invalidates even when size and mtime stay equal.
	info, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	all, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path+".b1266-next", all, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(path+".b1266-next", info.ModTime(), info.ModTime()); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(path+".b1266-next", path); e != nil {
		t.Fatal(e)
	}
	check()
	if n := SignedRowVerifications() - before; n != 2004 {
		t.Fatalf("rewrite verifications=%d want 2004", n)
	}
	write(b)
	check()
	if n := SignedRowVerifications() - before; n != 2005 {
		t.Fatalf("truncation verifications=%d want 2005", n)
	}
	// Partial final rows and malformed last lines retain the full-reader behavior.
	write(bytes.TrimSuffix(b, []byte{'\n'}))
	check()
	warm := SignedRowVerifications()
	for i := 0; i < 3; i++ {
		check()
	}
	if n := SignedRowVerifications() - warm; n != 0 {
		t.Fatalf("unchanged partial tail reverified %d rows", n)
	}
	write(append(append([]byte{}, b...), []byte("{bad\n")...))
	check()
	// Replacing the key invalidates all cached signature decisions.
	key = bytes.Repeat([]byte{9}, 32)
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		t.Fatal(err)
	}
	check()
	rows, e = SignedRows(home, "r1", record)
	if e != nil || len(rows) != 0 {
		t.Fatalf("old signer verdict survived replacement: rows=%d err=%v", len(rows), e)
	}
	t.Logf("cold_verified=1001 warm_ticks=10 warm_verified=0 appended_verified=1 rewrite_verified=1002 truncated_verified=1")
}
