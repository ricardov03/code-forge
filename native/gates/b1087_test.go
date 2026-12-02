package gates

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1087NonGoGateKeepsEnvironment(t *testing.T) {
	inherited := t.TempDir()
	t.Setenv("HOME", inherited)
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "inherited", true: "explicit"}[explicit], func(t *testing.T) {
			home := inherited
			env := map[string]string{"GOTOOLCHAIN": "auto", "GIT_CONFIG_GLOBAL": "gate-config", "GIT_CONFIG_NOSYSTEM": "0", "B1087_MARKER": "configured"}
			if explicit {
				home = t.TempDir()
				env["HOME"] = home
			}
			dir := t.TempDir()
			gradle := filepath.Join(dir, "gradlew")
			if err := os.WriteFile(gradle, []byte("#!/bin/sh\nprintf '%s\\n' \"$HOME\" \"$GIT_CONFIG_GLOBAL\" \"$GIT_CONFIG_NOSYSTEM\" \"$GOTOOLCHAIN\" \"$B1087_MARKER\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			p := Plan{Commands: map[string]*Command{"test": {Argv: []string{gradle, "test"}, Env: env}}}
			results, ok, err := Run(context.Background(), p, dir, "", 30000, Scope{Kind: "full"})
			if err != nil || !ok {
				t.Fatalf("gate: %v %v %v", results, ok, err)
			}
			for _, value := range results {
				row := value.(ledger.Object)
				if row.Get("gate") == "test" {
					want := strings.Join([]string{home, "gate-config", "0", "auto", "configured"}, "\n") + "\n"
					if row.Get("stdout") != want {
						t.Fatalf("non-Go gate environment: %q; want %q", row.Get("stdout"), want)
					}
					return
				}
			}
			t.Fatal("missing test gate")
		})
	}
}
