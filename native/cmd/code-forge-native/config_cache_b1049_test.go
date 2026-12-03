package main

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1049ConfigCache(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, value := range []string{"true", "false"} {
		// B845 added a trailing MVP section to the shared fixture.
		old := strings.Replace(b791Old, "review:\n", "review:\n  cache: "+value+" # keep\n", 1)
		_, repo := smallProject(t, old)
		file := filepath.Join(repo, ".code-forge.yml")
		checkSmallCases(t, []smallCase{{[]string{"config", "fix"}, 0, b791Fix + file + ": fixed (1 rule); run code-forge validate to check it\n", ""}})
		b791Unchanged(t, file, strings.Replace(old, "    invariants: scripts/inv.sh # old\n", "", 1))
		side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, b527Files(map[string]string{".code-forge.yml": "version: 1\nreview:\n  cache: " + value + "\n"}))
		if side.code != 0 || !strings.Contains(b939Config(t, side), "cache: "+value) {
			t.Fatalf("init lost opt out: %v", side)
		}
	}
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if side.code != 0 || !strings.Contains(b939Config(t, side), "cache: true") {
		t.Fatalf("cache default missing: code=%d config=%s stderr=%s", side.code, b939Config(t, side), side.stderr)
	}
}

func TestB1049ReportCacheHits(t *testing.T) {
	rows := []ledger.Object{{{Key: "event", Value: "review.approved"}, {Key: "source", Value: "cache"}, {Key: "run", Value: "r2"}, {Key: "block", Value: "B1"}}}
	counts, _ := rpBuild(rows).sections.Get("review_cache").(ledger.Object)
	if counts.Get("hits") != float64(1) {
		t.Fatalf("cache hits missing: %v", counts)
	}
}
