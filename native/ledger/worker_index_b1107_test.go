package ledger

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestB1107WorkerIndexCompatibility(t *testing.T) {
	dir := t.TempDir()
	parts := map[string]string{
		"p.10.jsonl": "[1,true]\nnull\n",
		"p.2.jsonl":  `{"run":"other","z":2,"a":{"c":3}}` + "\n",
		"p.jsonl":    `{"run":"r1","file":"a\ud800"}` + "\n42\n",
	}
	var size int64
	for name, data := range parts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		size += int64(len(data))
	}
	idx := &CompleteIndex{}
	rows, objects, err := idx.Refresh(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	want, err := ReadAllRows(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows=%#v want=%#v", rows, want)
	}
	ordered, err := ReadAllOrdered(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantObjects := []Object{}
	for _, v := range ordered {
		if o, ok := v.(Object); ok {
			wantObjects = append(wantObjects, o)
		}
	}
	if !reflect.DeepEqual(objects, wantObjects) {
		t.Fatalf("objects=%#v want=%#v", objects, wantObjects)
	}
	rows[0] = nil // the result slice belongs to the caller
	again, _, err := idx.Refresh(dir, "p")
	if err != nil || !reflect.DeepEqual(again, want) || idx.BytesRead() != size {
		t.Fatalf("warm refresh changed result or reread history: %v bytes=%d want=%d", err, idx.BytesRead(), size)
	}
}

func TestB1107WorkerIndexTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.jsonl")
	idx := &CompleteIndex{}
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("1\n{\"n\":")
	rows, _, err := idx.Refresh(dir, "p")
	if err != nil || len(rows) != 1 {
		t.Fatalf("partial: %#v %v", rows, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("2}\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err = idx.Refresh(dir, "p")
	if err != nil || len(rows) != 2 {
		t.Fatalf("append: %#v %v", rows, err)
	}
	n := idx.BytesRead()
	if err := os.Rename(path, filepath.Join(dir, "p.1.jsonl")); err != nil {
		t.Fatal(err)
	}
	write("3\n")
	rows, _, err = idx.Refresh(dir, "p")
	if err != nil || len(rows) != 3 || rows[2] != float64(3) || idx.BytesRead() != n+2 {
		t.Fatalf("rotation reread: %#v %v bytes=%d", rows, err, idx.BytesRead())
	}
	replacement := filepath.Join(dir, "replacement")
	if err := os.WriteFile(replacement, []byte("4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	rows, _, err = idx.Refresh(dir, "p")
	if err != nil || rows[2] != float64(4) {
		t.Fatalf("replacement: %#v %v", rows, err)
	}
	write("{oops}\n")
	for i := 0; i < 2; i++ {
		if _, _, err = idx.Refresh(dir, "p"); err == nil {
			t.Fatal("malformed complete line accepted")
		}
	}
	write("\xff\n")
	if _, _, err = idx.Refresh(dir, "p"); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
	write("")
	rows, _, err = idx.Refresh(dir, "p")
	if err != nil || len(rows) != 2 {
		t.Fatalf("truncate: %#v %v", rows, err)
	}
}
