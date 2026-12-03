package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/ticket"
)

func b1129Ticket(t *testing.T, root, run, file string) (string, []byte) {
	t.Helper()
	parts := ticket.Parts{Run: run, Block: "B1", File: file, ContentHash: strings.Repeat("a", 64)}
	id := ticket.ID(parts)
	body, err := json.Marshal(parts)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".code-forge", "queue")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	return id, body
}

func TestB1129ReloadDropsExcludedTickets(t *testing.T) {
	for _, mode := range []string{"glob", "vendor"} {
		t.Run(mode, func(t *testing.T) {
			f := b473Setup(t, "start-snapshot.json", "c2.yml", nil)
			prefix := "generated/"
			if mode == "glob" {
				config := filepath.Join(f.ws, ".code-forge.yml")
				data, err := os.ReadFile(config)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(config, append(data, []byte("  exclude: ['generated/**']\n")...), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				prefix = "native/vendor/"
				if err := os.MkdirAll(filepath.Join(f.ws, "native/vendor"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(f.ws, "native/vendor/modules.txt"), []byte("# example v1\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			drop, _ := b1129Ticket(t, f.ws, "r-fix", prefix+"queued.go")
			running, runningBody := b1129Ticket(t, f.ws, "r-fix", prefix+"running.go")
			keep, keepBody := b1129Ticket(t, f.ws, "r-fix", "src/keep.go")
			foreign, foreignBody := b1129Ticket(t, f.ws, "other-run", prefix+"foreign.go")
			done, doneBody := b1129Ticket(t, f.ws, "r-fix", prefix+"done.go")
			fresh, freshBody := b1129Ticket(t, f.ws, "r-fix", prefix+"fresh.go")
			dir := filepath.Join(f.ws, ".code-forge", "queue")
			for _, marker := range []string{done + ".done", fresh + ".done.12.0123abcd.fresh"} {
				if err := os.WriteFile(filepath.Join(dir, marker), []byte("existing marker"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			claim, err := filelock.TryLock("ticket\x00r-fix\x00"+running, filelock.Options{})
			if err != nil || !claim.OK {
				t.Fatalf("claim: %+v %v", claim, err)
			}
			defer claim.Release()
			code, out, errText := runCaptured(t, "run", "reload", "--run", "r-fix")
			if code != 0 || errText != "" || !strings.Contains(out, "dropped excluded review tickets: 1\n") {
				t.Fatalf("reload = %d %q %q; want count 1", code, out, errText)
			}
			if _, err := os.Stat(filepath.Join(dir, drop+".json")); !os.IsNotExist(err) {
				t.Fatalf("excluded ticket remains: %v", err)
			}
			for id, want := range map[string][]byte{running: runningBody, keep: keepBody, foreign: foreignBody, done: doneBody, fresh: freshBody} {
				got, err := os.ReadFile(filepath.Join(dir, id+".json"))
				if err != nil || string(got) != string(want) {
					t.Fatalf("retained ticket %s changed: %s %v", id, got, err)
				}
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(f.record(t)), &record); err != nil {
				t.Fatal(err)
			}
			pins := record["config"].(map[string]any)["pins"].(map[string]any)
			if _, ok := pins[drop]; ok {
				t.Fatal("cancelled ticket still pins the old config")
			}
			if _, ok := pins[running]; !ok {
				t.Fatal("running ticket lost its config pin")
			}
			if !strings.Contains(f.ledgerRows(t), `"dropped_excluded":1`) {
				t.Fatal("signed reload row lacks cancelled count")
			}
			// A worker that read its pending list before cancellation must skip this id.
			marker, err := os.ReadFile(filepath.Join(dir, drop+".done"))
			if err != nil || !strings.Contains(string(marker), `"status":"cancelled"`) {
				t.Fatalf("missing cancellation marker: %s %v", marker, err)
			}
		})
	}
}

func TestB1129ReloadRefusalKeepsTickets(t *testing.T) {
	f := b473Setup(t, "start-snapshot.json", "c2.yml", nil)
	config := filepath.Join(f.ws, ".code-forge.yml")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(data, []byte("  exclude: ['generated/**']\nclose:\n  require_human: true\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	id, body := b1129Ticket(t, f.ws, "r-fix", "generated/a.go")
	before := f.record(t)
	code, _, _ := runCaptured(t, "run", "reload", "--run", "r-fix")
	if code == 0 {
		t.Fatal("frozen close.require_human change accepted")
	}
	got, err := os.ReadFile(filepath.Join(f.ws, ".code-forge/queue", id+".json"))
	if err != nil || string(got) != string(body) || f.record(t) != before {
		t.Fatal("refused reload changed queue or run")
	}
}
