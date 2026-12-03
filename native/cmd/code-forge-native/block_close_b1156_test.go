package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

func TestB1156CloseVendorExclusions(t *testing.T) {
	for _, c := range []struct {
		name             string
		marker, override bool
		want             int
	}{{"generated", true, false, 0}, {"ordinary-source", false, false, 1}, {"explicit-empty", true, true, 2}} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			file := "services/api/vendor/example/lib.go"
			closeFixtureWrite(t, filepath.Join(root, file), []byte("package lib\n"))
			files := []gatecheck.File{{File: file, Hash: "hash"}}
			if c.marker {
				closeFixtureWrite(t, filepath.Join(root, "services/api/vendor/modules.txt"), []byte("# example\n"))
				files = append(files, gatecheck.File{File: "services/api/vendor/modules.txt", Hash: "marker"})
			}
			cfg := map[string]any{}
			if c.override {
				cfg["review"] = map[string]any{"exclude": []any{}}
			}
			kept, excluded, lock, rulesOK, lockOK := closeExclusions(cfg, root, files)
			if !rulesOK || !lockOK || len(lock) != 0 || len(kept) != c.want || len(excluded) != len(files)-c.want {
				t.Fatalf("kept=%v excluded=%v lock=%v rules=%v lockOK=%v", kept, excluded, lock, rulesOK, lockOK)
			}
			for _, e := range excluded {
				if e.Rule != "services/api/vendor/**" {
					t.Fatalf("wrong vendor rule: %+v", e)
				}
			}
		})
	}
}

func TestB1156CloseJoinVendorExclusions(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newCloseReviewFixture(t, 1)
	file := "services/api/vendor/example/lib.go"
	closeFixtureWrite(t, filepath.Join(f.top, file), []byte("package lib\n"))
	closeFixtureWrite(t, filepath.Join(f.top, "services/api/vendor/modules.txt"), []byte("# example\n"))
	if err := state.UpdateRun(f.home, "r-close-fixture", func(r *ledger.Object) error {
		entry := blockObject(blockObject(r.Get("blocks")).Get("B1"))
		entry.Set("owned_files", []any{"services/api/vendor"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := gitx.ContentHash(f.top, file)
	if err != nil {
		t.Fatal(err)
	}
	parts := ticket.Parts{Run: "r-close-fixture", Block: "B1", File: file, ContentHash: hash}
	id := ticket.ReviewID(parts)
	dir := filepath.Join(f.top, ".code-forge", "queue")
	if err := queue.Publish(dir, parts, id, time.Now()); err != nil {
		t.Fatal(err)
	}
	closeFixtureWrite(t, filepath.Join(dir, id+".done"), []byte(`{"ticket":"`+id+`","status":"stopped","open_findings":true}`))
	raw, err := ledger.Stringify(ledger.Object{{Key: "pid", Value: os.Getpid()}, {Key: "run", Value: "r-close-fixture"}, {Key: "start_time", Value: "unknown"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	closeFixtureWrite(t, filepath.Join(dir, "worker.json"), raw)
	raw, err = ledger.Stringify(record, false)
	if err != nil {
		t.Fatal(err)
	}
	closeFixtureWrite(t, filepath.Join(f.top, ".code-forge", "runs", "r-close-fixture.json"), raw)
	// Exercise the real join and verify both generated files, including the marker.
	joined, code, err := closeLocalJoin(f.home, "r-close-fixture", "B1", f.top, f.top, nil, false)
	if err != nil || code != 0 || joined.Get("done") != true {
		t.Fatalf("vendor join code=%d err=%v result=%v", code, err, joined)
	}
	files, _ := joined.Get("files").([]any)
	if len(files) != 2 {
		t.Fatalf("joined files=%v", files)
	}
	for _, v := range files {
		f := blockObject(v)
		if f.Get("status") != "excluded" || f.Get("rule") != "services/api/vendor/**" {
			t.Fatalf("vendor was not excluded: %v", f)
		}
	}
}
