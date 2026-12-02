package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func b1040WasteFixture(t *testing.T, grant bool) *closeReviewFixture {
	t.Helper()
	f := newCloseReviewFixture(t, 1)
	if grant {
		data, _ := ledger.Stringify(b950Grant(), false)
		value, err := ledger.ParseObject(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := state.UpdateRun(f.home, "r-close-fixture", func(r *ledger.Object) error { r.Set("autopilot", value); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, block := range []string{"B1", "B2"} {
		for n := 1; n <= 3; n++ {
			if _, err := state.WriteSigned(f.home, "r-close-fixture", ledger.Object{{Key: "event", Value: "review.round"}, {Key: "block", Value: block}, {Key: "file", Value: "file0.txt"}, {Key: "round", Value: float64(n)}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(f.top, ".code-forge/queue"), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestB1040CloseWasteGrant(t *testing.T) {
	f := b1040WasteFixture(t, true)
	done := f.reviewer("approved")
	code, out, errs := f.close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if code != 0 || !strings.Contains(out, "block B1 closed") {
		t.Fatalf("close = %d %s %s", code, out, errs)
	}
	found := b821Found(t, f.home, "r-close-fixture")
	if len(found) != 1 || found[0].Get("source") != "speed" || found[0].Get("from_block") != "B1" || found[0].Get("seen") != float64(1) || found[0].Get("state") != "backlog" {
		t.Fatalf("found = %v; stderr %s", found, errs)
	}
	if !strings.Contains(autopilotText(found[0].Get("evidence")), "review_rounds") {
		t.Fatalf("missing waste evidence: %v", found)
	}
	rows, err := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge/ledger"), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, r := range rows {
		if r, ok := r.(map[string]any); ok && r["event"] == "autopilot.found" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("found ledger rows = %d", count)
	}
	data, err := os.ReadFile(filepath.Join(f.top, ".code-forge/next-release.md"))
	if err != nil || !strings.Contains(string(data), "speed") {
		t.Fatalf("backlog = %s %v", data, err)
	}
	// A reopened block closing with the same waste must not add or inflate it.
	if err := state.UpdateRun(f.home, "r-close-fixture", func(r *ledger.Object) error {
		blocks := blockObject(r.Get("blocks"))
		b := blockObject(blocks.Get("B1"))
		b.Set("status", "open")
		blocks.Set("B1", b)
		r.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, out, errs = f.close()
	if code != 0 {
		t.Fatalf("second close = %d %s %s", code, out, errs)
	}
	rows, _ = ledger.ReadAllRows(filepath.Join(f.home, ".code-forge/ledger"), "fixture")
	count = 0
	for _, r := range rows {
		if r, ok := r.(map[string]any); ok && r["event"] == "autopilot.found" {
			count++
		}
	}
	if count != 1 || len(b821Found(t, f.home, "r-close-fixture")) != 1 || b821Found(t, f.home, "r-close-fixture")[0].Get("seen") != float64(1) {
		t.Fatalf("duplicate found rows: %d", count)
	}

	t.Run("refused close does not record waste", func(t *testing.T) {
		failed := b1040WasteFixture(t, true)
		done := failed.reviewer("findings")
		code, out, errs := failed.close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if code != 1 {
			t.Fatalf("expected refused close: %d %s %s", code, out, errs)
		}
		if found := b821Found(t, failed.home, "r-close-fixture"); len(found) != 0 {
			t.Fatalf("refused close recorded waste: %v", found)
		}
	})
}

func TestB1040CloseWasteWithoutGrant(t *testing.T) {
	for _, grantState := range []string{"absent", "stopped", "expired"} {
		t.Run(grantState, func(t *testing.T) {
			f := b1040WasteFixture(t, false)
			if grantState != "absent" {
				if err := state.UpdateRun(f.home, "r-close-fixture", func(r *ledger.Object) error {
					raw := b950Grant()
					raw["status"] = "stopped"
					if grantState == "expired" {
						raw["status"] = "active"
						delete(raw, "until_done")
						delete(raw, "planned_blocks")
						raw["until"] = "2000-01-01T00:00:00.000Z"
					}
					data, _ := ledger.Stringify(raw, false)
					g, err := ledger.ParseObject(data)
					if err != nil {
						return err
					}
					r.Set("autopilot", g)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			done := f.reviewer("approved")
			code, out, errs := f.close()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if code != 0 || !strings.Contains(out, "block B1 closed") || !strings.Contains(errs, "waste") || !strings.Contains(errs, "no active autopilot grant") {
				t.Fatalf("close = %d %s %s", code, out, errs)
			}
			if found := b821Found(t, f.home, "r-close-fixture"); len(found) != 0 {
				t.Fatalf("no-grant found = %v", found)
			}
			if _, err := os.Stat(filepath.Join(f.top, ".code-forge/next-release.md")); !os.IsNotExist(err) {
				t.Fatalf("no-grant wrote backlog: %v", err)
			}
		})
	}
}
