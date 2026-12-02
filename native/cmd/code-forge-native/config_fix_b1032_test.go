package main

import (
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1032ConfigInputs(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if cfg := b939Config(t, side); !strings.Contains(cfg, "read_deny: []") {
		t.Fatalf("init missing read_deny: %s", cfg)
	}
	old := b791Old + "coder:\n  read_deny: [private/**] # keep\n"
	_, repo := smallProject(t, old)
	file := filepath.Join(repo, ".code-forge.yml")
	checkSmallCases(t, []smallCase{{[]string{"config", "fix"}, 0, b791Fix + file + ": fixed (1 rule); run code-forge validate to check it\n", ""}})
	b791Unchanged(t, file, strings.Replace(old, "    invariants: scripts/inv.sh # old\n", "", 1))
}

func TestB1032CloseProjectReadDeny(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newCloseReviewFixture(t, 1)
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	cfg := ledger.Object{{Key: "review", Value: ledger.Object{{Key: "close_wait_s", Value: 0}}}, {Key: "coder", Value: ledger.Object{{Key: "read_deny", Value: []any{"private/**", f.home + "/protected/**"}}}}}
	hash := config.Hash(cfg)
	record.Set("config", ledger.Object{{Key: "hash", Value: hash}, {Key: "snapshots", Value: ledger.Object{{Key: hash, Value: cfg}}}})
	if err := state.SaveRun(f.home, record); err != nil {
		t.Fatal(err)
	}
	for _, p := range f.parts {
		if _, err := state.WriteSigned(f.home, "r-close-fixture", ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "block", Value: "B1"}, {Key: "file", Value: p.File}, {Key: "content_hash", Value: p.ContentHash}}); err != nil {
			t.Fatal(err)
		}
	}
	closeFixtureWrite(t, f.transcript, []byte("cat /repo/private/credentials.json\ncat "+f.home+"/protected/token\n"))
	cwd, _ := os.Getwd()
	if err := os.Chdir(f.top); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	code, out, errs := f.close()
	if code == 0 || !strings.Contains(out+errs, "transcript line 1: sensitive-path-read") || !strings.Contains(out+errs, "transcript line 2: sensitive-path-read") {
		t.Fatalf("close=%d %s %s", code, out, errs)
	}
}
