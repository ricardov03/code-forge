package main

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1041TrivialLimits(t *testing.T) {
	f := newB667GateFixtureOn(t, map[string]string{"go.mod": "module test\n\ngo 1.23\n", "a.txt": "old\n"}, nil, nil)
	if err := os.WriteFile(filepath.Join(f.repo, "a.txt"), []byte(strings.Repeat("new\n", 40)), 0600); err != nil {
		t.Fatal(err)
	}
	entry := ledger.Object{{Key: "kind", Value: "trivial"}, {Key: "owned_files", Value: []any{"a.txt"}}}
	blocks, ok := lightLimits(f.repo, "HEAD", "", entry, []string{"a.txt"}, nil)
	if !ok || len(blocks) != 1 || blocks[0].Code != "trivial_limits" {
		t.Fatalf("41 changed lines: %v %v", blocks, ok)
	}
}
