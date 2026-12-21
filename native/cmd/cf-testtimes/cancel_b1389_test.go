package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

// The fake go command emits a finished TestA, announces its pid and then hangs without
// ever emitting a run event for TestB: the recorder is cancelled before it sees TestB.
func TestB1389CancelBeforeRunEventMarksIncomplete(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fakego")
	b1318Write(t, script, "#!/bin/sh\n"+
		`echo '{"Action":"run","Package":"p","Test":"TestA"}'`+"\n"+
		`echo '{"Action":"pass","Package":"p","Test":"TestA","Elapsed":0.5}'`+"\n"+
		"echo $$ > child.pid\nexec sleep 60\n")
	if err := os.Chmod(script, 0700); err != nil {
		t.Fatal(err)
	}
	b1318Write(t, filepath.Join(dir, "list.txt"), "TestA\nTestB\nTestC\n")
	cmd := testexec.Slow(t, os.Args[0], "record", "--lane", "cancel", "--shard", "1", "--of", "1", "--list", "list.txt", "--out", "times.json", "--", script, "test", "-json", "-run", "^(TestA|TestB)$", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "B1318_MAIN=1")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	pid := 0
	cleanup := func() {
		_ = cmd.Process.Kill()
		if pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	t.Cleanup(cleanup)
	deadline := time.Now().Add(45 * time.Second)
	for pid == 0 && time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("recorder exited before readiness: %v %s", err, output.String())
		default:
		}
		data, _ := os.ReadFile(filepath.Join(dir, "child.pid"))
		pid, _ = strconv.Atoi(string(bytes.TrimSpace(data)))
		if pid == 0 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("fake go command never announced readiness")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled record passed")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("cancelled record did not stop")
	}
	data, err := os.ReadFile(filepath.Join(dir, "times.json"))
	if err != nil {
		t.Fatalf("no record: %v log=%s", err, output.String())
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Failure != "signal: killed" {
		t.Fatalf("failure = %q, want %q; record=%s", r.Failure, "signal: killed", data)
	}
	want := []testTime{{Test: "TestA", Seconds: 0.5, Result: "pass"}, {Test: "TestB", Result: "incomplete"}}
	if len(r.Tests) != len(want) {
		t.Fatalf("tests = %+v, want %+v (TestC is not selected)", r.Tests, want)
	}
	for i := range want {
		if r.Tests[i] != want[i] {
			t.Fatalf("tests[%d] = %+v, want %+v; all=%+v", i, r.Tests[i], want[i], r.Tests)
		}
	}
}
