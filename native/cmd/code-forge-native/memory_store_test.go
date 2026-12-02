package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1057MemoryStore(t *testing.T) {
	root := t.TempDir()
	before, _ := os.Getwd()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
	dir := filepath.Join(root, ".code-forge", "memory")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "lessons.jsonl")
	fixture := "{\"id\":\"z\",\"text\":\"Check tests\",\"files\":[\"native/*.go\"],\"tags\":[\"test\"],\"source_event\":\"gate\",\"created\":\"2026-12-02T00:00:00Z\",\"hits\":2}\n{\"id\":\"a\",\"text\":\"Keep proof\",\"files\":[],\"tags\":[],\"source_event\":\"review\",\"created\":\"2026-12-02T00:00:00Z\",\"hits\":1}\n"
	if err := os.WriteFile(file, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runCaptured(t, "memory", "list", "--json")
	var lessons []map[string]any
	var want []map[string]any
	lines := strings.Split(strings.TrimSpace(fixture), "\n")
	if err := json.Unmarshal([]byte("["+lines[1]+","+lines[0]+"]"), &want); err != nil {
		t.Fatal(err)
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &lessons) != nil || !reflect.DeepEqual(lessons, want) {
		t.Fatalf("round trip: code=%d out=%s err=%s", code, out, stderr)
	}
	// Listing must leave the git-friendly source untouched.
	after, _ := os.ReadFile(file)
	if string(after) != fixture {
		t.Fatal("list changed lesson source")
	}
	bad := strings.Replace(fixture, "Check tests", strings.Repeat("x", 201), 1)
	if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runCaptured(t, "memory", "list", "--json")
	if code != 1 || !strings.Contains(stderr, "200") {
		t.Fatalf("oversize accepted: %d %s", code, stderr)
	}
	cfg := map[string]any{"context": map[string]any{"max_lines": float64(300)}, "memory": map[string]any{"enabled": false}}
	off, err := contextpack.Assemble(root, "r", "B1", ledger.Object{}, cfg, "", "forge", "1")
	if err != nil {
		t.Fatal(err)
	}
	delete(cfg, "memory")
	// No memory integration yet; the disabled guard also remains valid once memory is wired.
	os.Remove(file)
	old, err := contextpack.Assemble(root, "r", "B1", ledger.Object{}, cfg, "", "forge", "1")
	if err != nil || old.Text != off.Text {
		t.Fatalf("disabled memory changed context: %v", err)
	}
}

func TestB1057MemoryConfig(t *testing.T) {
	cfg, _, err := config.ParseTextOrdered(b791Fixed, "example.yml")
	if err != nil {
		t.Fatal(err)
	}
	cfg["memory"] = map[string]any{"enabled": false}
	if err := config.ValidateSchema(cfg, ""); err != nil {
		t.Fatalf("memory.enabled rejected: %v", err)
	}
	got := initNewKeys(ledger.Object{})
	m, _ := got.Get("memory").(ledger.Object)
	if m.Get("enabled") != true {
		t.Fatalf("init memory default: %v", got)
	}
	fixed := cfxRun(".code-forge.yml", "version: 1\nmemory: {}\n")
	if fixed.unsafe != "" || !strings.Contains(fixed.after, "enabled: true") {
		t.Fatalf("upgrade memory default: %+v", fixed)
	}
	cfg["memory"] = map[string]any{"enabled": "false"}
	if config.ValidateSchema(cfg, "") == nil {
		t.Fatal("string boolean accepted")
	}
}
