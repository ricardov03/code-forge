package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1109VetSelectionAndQueue(t *testing.T) {
	log := fakeGo(t, "0")
	t.Setenv("CODE_FORGE_TEST_QUEUE_HELD", "")
	script := "#!/bin/sh\nprintf '%s|%s\\n' \"$*\" \"$CODE_FORGE_TEST_QUEUE_HELD\" >> '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(log), "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"--vet", "native/gates/scope.go", "native/gates/scope_test.go", "docs/proof.md"}, &out, &errb); code != 0 {
		t.Fatalf("vet selection: %d %s", code, &errb)
	}
	if got := readLog(t, log); got != "vet -p 2 ./gates|1\n" {
		t.Fatalf("vet did not select/queue touched package: %q", got)
	}
	out.Reset()
	errb.Reset()
	if code := run([]string{"--vet", "docs/proof.md"}, &out, &errb); code != 0 {
		t.Fatal(code, errb.String())
	}
	if got := readLog(t, log); got != "vet -p 2 ./gates|1\n" {
		t.Fatalf("non-Go selection ran vet: %q", got)
	}
	if code := run([]string{"--vet"}, &out, &errb); code != 2 {
		t.Fatalf("empty vet must refuse unscoped module: %d", code)
	}
}

func TestB1109HelpersQueue(t *testing.T) {
	log := fakeGo(t, "0")
	t.Setenv("CODE_FORGE_TEST_QUEUE_HELD", "")
	script := "#!/bin/sh\nprintf '%s|%s\\n' \"$*\" \"$CODE_FORGE_TEST_QUEUE_HELD\" >> '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(log), "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"native/gates/scope_test.go"}, &out, &errb); code != 0 {
		t.Fatalf("%d: %s", code, &errb)
	}
	calls := strings.Split(strings.TrimSpace(readLog(t, log)), "\n")
	if len(calls) != 1 || !strings.HasSuffix(calls[0], "|1") {
		t.Fatalf("Go child bypassed slot: calls=%q", calls)
	}
}
