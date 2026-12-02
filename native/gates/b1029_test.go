package gates

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1029GateCleanRoom(t *testing.T) {
	host := t.TempDir()
	t.Setenv("HOME", host)
	t.Setenv("GOTOOLCHAIN", "auto")
	dir := t.TempDir()
	goBin := filepath.Join(dir, "go")
	if err := os.WriteFile(goBin, []byte("#!/bin/sh\nprintf '%s\\n' \"$HOME\" \"$GIT_CONFIG_GLOBAL\" \"$GIT_CONFIG_NOSYSTEM\" \"$GOTOOLCHAIN\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"test", "./..."}, {"-C", "native", "test"}, {"-C=native", "test"}, {"run", "./cmd/cf-gotest"}, {"-C", "native", "run", "./cmd/cf-redgreen"}} {
		p := Plan{Commands: map[string]*Command{"test": {Argv: append([]string{goBin}, args...), Env: map[string]string{"HOME": host, "GIT_CONFIG_GLOBAL": "host", "GIT_CONFIG_NOSYSTEM": "0", "GOTOOLCHAIN": "auto"}}}}
		results, ok, err := Run(context.Background(), p, t.TempDir(), "", 30000, Scope{Kind: "full"})
		if err != nil || !ok {
			t.Fatalf("gate: %v %v %v", results, ok, err)
		}
		found := false
		for _, r := range results {
			row := r.(ledger.Object)
			if row.Get("gate") != "test" {
				continue
			}
			found = true
			fields := strings.Fields(row.Get("stdout").(string))
			if len(fields) != 4 || fields[0] == host || fields[1] != "/dev/null" || fields[2] != "1" || fields[3] != "local" {
				t.Fatalf("host environment leaked: %q", fields)
			}
			if _, err := os.Stat(filepath.Clean(fields[0])); !os.IsNotExist(err) {
				t.Fatalf("temporary HOME not removed: %v", err)
			}
			break
		}
		if !found {
			t.Fatal("missing test gate")
		}
	}
}
