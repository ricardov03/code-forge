package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1029GotestCleanRoom(t *testing.T) {
	log := fakeGo(t, "0")
	host := t.TempDir()
	t.Setenv("HOME", host)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(host, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
	t.Setenv("GOTOOLCHAIN", "auto")
	script := "#!/bin/sh\nprintf '%s\\n' \"$HOME\" \"$GIT_CONFIG_GLOBAL\" \"$GIT_CONFIG_NOSYSTEM\" \"$GOTOOLCHAIN\" > '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(log), "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run([]string{"native/gates/scope_test.go"}, &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, &out)
	}
	fields := strings.Split(strings.TrimSpace(readLog(t, log)), "\n")
	if len(fields) != 4 || fields[0] == host || fields[1] != "/dev/null" || fields[2] != "1" || fields[3] != "local" {
		t.Fatalf("host environment leaked: %q", fields)
	}
	if _, err := os.Stat(fields[0]); !os.IsNotExist(err) {
		t.Fatalf("temporary HOME not removed: %v", err)
	}
}
