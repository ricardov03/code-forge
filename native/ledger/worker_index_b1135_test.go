package ledger

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestB1135RunIndex(t *testing.T) {
	dir := t.TempDir()
	parts := map[string]string{
		"p.10.jsonl": "null\n42\n",
		"p.2.jsonl":  "{\"run\":\"other\",\"n\":1}\n{\"run\":\"r1\",\"z\":2,\"a\":{\"c\":3}}\n",
		"p.jsonl":    "{\"run\":\"r1\",\"file\":\"a\\ud800\"}\n{\"run\":\"other\"}\n{}\n",
	}
	var size int64
	for name, data := range parts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		size += int64(len(data))
	}
	var idx CompleteIndex
	rows, objects, err := idx.RefreshRun(dir, "p", "r1")
	if err != nil {
		t.Fatal(err)
	}
	all, err := ReadAllRows(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	want := []any{}
	for _, v := range all {
		if m, ok := v.(map[string]any); ok && m["run"] == "r1" {
			want = append(want, v)
		}
	}
	ordered, err := ReadAllOrdered(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantObjects := []Object{}
	for _, v := range ordered {
		if o, ok := v.(Object); ok && o.Get("run") == "r1" {
			wantObjects = append(wantObjects, o)
		}
	}
	if len(rows) != 2 || !reflect.DeepEqual(rows, want) || !reflect.DeepEqual(objects, wantObjects) {
		t.Fatalf("filtered=%#v / %#v want=%#v / %#v", rows, objects, want, wantObjects)
	}
	rows[0] = nil
	again, _, err := idx.RefreshRun(dir, "p", "r1")
	if err != nil || !reflect.DeepEqual(again, want) || idx.BytesRead() != size {
		t.Fatalf("warm filter reread or mutation: %v bytes=%d", err, idx.BytesRead())
	}
	// Switching views on one index must release incompatible retained rows.
	other, _, err := idx.RefreshRun(dir, "p", "other")
	if err != nil || len(other) != 2 {
		t.Fatalf("other run: %#v %v", other, err)
	}
	full, _, err := idx.Refresh(dir, "p")
	if err != nil || !reflect.DeepEqual(full, all) {
		t.Fatalf("full history changed: %#v %v", full, err)
	}
}
func TestB1135RunIndexTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.jsonl")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var idx CompleteIndex
	write("{\"run\":\"other\"}\n{\"run\":\"r1\"")
	rows, _, err := idx.RefreshRun(dir, "p", "r1")
	if err != nil || len(rows) != 0 {
		t.Fatalf("partial: %#v %v", rows, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("}\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	rows, _, err = idx.RefreshRun(dir, "p", "r1")
	if err != nil || len(rows) != 1 {
		t.Fatalf("append: %#v %v", rows, err)
	}
	n := idx.BytesRead()
	if err := os.Rename(path, filepath.Join(dir, "p.1.jsonl")); err != nil {
		t.Fatal(err)
	}
	write("{\"run\":\"other\"}\n")
	rows, _, err = idx.RefreshRun(dir, "p", "r1")
	if err != nil || len(rows) != 1 || idx.BytesRead() != n+int64(len("{\"run\":\"other\"}\n")) {
		t.Fatalf("rotation: %#v %v bytes=%d", rows, err, idx.BytesRead())
	}
	// Foreign malformed complete lines must still fail and fail on retry.
	write("{oops}\n")
	for i := 0; i < 2; i++ {
		if _, _, err := idx.RefreshRun(dir, "p", "r1"); err == nil {
			t.Fatal("malformed foreign line accepted")
		}
	}
	write("")
	rows, _, err = idx.RefreshRun(dir, "p", "r1")
	if err != nil || len(rows) != 1 {
		t.Fatalf("truncate: %#v %v", rows, err)
	}
	replacement := filepath.Join(dir, "replacement")
	if err := os.WriteFile(replacement, []byte("{\"run\":\"r1\",\"new\":true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	rows, _, err = idx.RefreshRun(dir, "p", "r1")
	if err != nil || len(rows) != 2 || rows[1].(map[string]any)["new"] != true {
		t.Fatalf("replacement: %#v %v", rows, err)
	}
}
