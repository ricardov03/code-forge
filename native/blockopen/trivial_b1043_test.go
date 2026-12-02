package blockopen

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1043TrivialSwitch(t *testing.T) {
	f := newFitFixture(t)
	o := f.options(t, "# Tiny\n")
	o.Kind = "trivial"
	o.Level = "L0"
	o.Lines = int64(10)
	o.Acceptance = []any{ledger.Object{{Key: "clause", Value: "tiny"}, {Key: "tests", Value: []any{"TestTiny"}}}}
	// One existing run sees a live project switch, independent of its snapshot.
	file := filepath.Join(f.repo, ".code-forge.yml")
	if err := os.WriteFile(file, []byte("version: 1\ntrivial:\n  enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(o); err != nil {
		t.Fatalf("enabled trivial: %v", err)
	}
	o.ID = "B2"
	o.Owned = []string{"other.go"}
	if err := os.WriteFile(file, []byte("version: 1\ntrivial:\n  enabled: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var refused *state.Error
	if _, err := Open(o); !errors.As(err, &refused) || refused.Code != "trivial-disabled" {
		t.Fatalf("live project off switch: got %v, want trivial-disabled", err)
	}
	if err := os.WriteFile(file, []byte("version: 1\ntrivial:\n  enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// A human edit can re-enable the lane; use distinct files to avoid overlap.
	o.Owned = []string{"other.go"}
	if _, err := Open(o); err != nil {
		t.Fatalf("human re-enable: %v", err)
	}
	// Linked runs honor a main checkout stop even with a true local config.
	linked := filepath.Join(t.TempDir(), "linked")
	if _, err := gitx.Run(f.repo, "worktree", "add", "--detach", linked, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linked, ".code-forge.yml"), []byte("version: 1\ntrivial: {enabled: true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("version: 1\ntrivial: {enabled: false}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	record, err := state.ReadRun(f.home, f.run)
	if err != nil {
		t.Fatal(err)
	}
	record.Set("workspace", linked)
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	o.ID = "B3"
	o.Owned = []string{"linked.go"}
	if _, err := Open(o); !errors.As(err, &refused) || refused.Code != "trivial-disabled" {
		t.Fatalf("linked project off switch: got %v, want trivial-disabled", err)
	}

}
