package worker

import (
	"encoding/json"
	"github.com/ricardov03/code-forge/native/config"
	"os"
	"path/filepath"
	"testing"
)

func TestB1048StoresApprovedContent(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	clock := fixedNow
	fx, w, _ := b497Fixture(t, &clock)
	for _, tc := range []struct{ block, file, text string }{{"B1", "a.txt", "hello\nworld\n"}, {"B2", "b.txt", "one\nWARNME\n"}} {
		id := fx.ticket(t, "r1", tc.block, tc.file, sha(tc.text))
		n, poison, err := w.RunTicket(id)
		if err != nil || poison || n != 1 {
			t.Fatalf("review: %d %v %v", n, poison, err)
		}
	}
	files, err := filepath.Glob(filepath.Join(fx.root, ".code-forge", "review-cache", "*", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("want only passing review cached, got %v (%v)", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var entry map[string]any
	if json.Unmarshal(data, &entry) != nil {
		t.Fatal("cache evidence is not JSON")
	}
	fields, ok := entry["fields"].(map[string]any)
	if !ok || len(fields) != 6 {
		t.Fatalf("incomplete identity: %v", entry)
	}
	source, ok := entry["from"].(map[string]any)
	if !ok || source["block"] != "B1" || source["file"] != "a.txt" || fields["content"] != sha("hello\nworld\n") {
		t.Fatalf("wrong review cached: %v", entry)
	}
	if config.Hash(fields) != entry["key"] {
		t.Fatal("identity does not address entry")
	}
	for field, value := range fields {
		fields[field] = "changed"
		path := filepath.Join(filepath.Dir(files[0]), config.Hash(fields)+".json")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("changing %s did not miss: %v", field, err)
		}
		fields[field] = value
	}
	if err != nil || len(data) == 0 {
		t.Fatalf("empty evidence: %v", err)
	}
}
