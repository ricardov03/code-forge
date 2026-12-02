package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestB1029RedgreenCleanRoom(t *testing.T) {
	dir := t.TempDir()
	host := t.TempDir()
	t.Setenv("HOME", host)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(host, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
	t.Setenv("GOTOOLCHAIN", "auto")
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	script := `#!/bin/sh
if [ "$HOME" != '` + host + `' ] && [ "$GIT_CONFIG_GLOBAL" = /dev/null ] && [ "$GIT_CONFIG_NOSYSTEM" = 1 ] && [ "$GOTOOLCHAIN" = local ]; then
 printf '%s\n' '{"Action":"pass","Test":"TestProbe"}'
else
 printf '%s\n' '{"Action":"fail","Test":"TestProbe"}'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if got := redgreenGoTest(dir, ".", []string{"TestProbe"}); got["TestProbe"] != "pass" {
		t.Fatalf("proof child inherited host environment: %v", got)
	}
}
