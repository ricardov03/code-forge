package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestB1109RedgreenQueue(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODE_FORGE_TEST_QUEUE_HELD", "")
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	script := `#!/bin/sh
if [ "$CODE_FORGE_TEST_QUEUE_HELD" = 1 ]; then
 printf '%s\n' '{"Action":"pass","Test":"TestProbe"}'
else
 printf '%s\n' '{"Action":"fail","Test":"TestProbe"}'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if got := redgreenGoTest(dir, ".", []string{"TestProbe"}); got["TestProbe"] != "pass" {
		t.Fatalf("proof child bypassed queue: %v", got)
	}
}
