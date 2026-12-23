package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testslot"
)

var b1394Short = testslot.Resources{FreeBytes: 4096, SwapUsed: 94, SwapTotal: 100, CompressorBytes: 30, TotalBytes: 100}

// b1394Probe turns the queue on, fakes the host and restores both intervals.
func b1394Probe(t *testing.T, probe func() testslot.Resources) {
	t.Helper()
	t.Setenv("CODE_FORGE_TEST_QUEUE", "")
	t.Setenv("CODE_FORGE_TEST_QUEUE_HELD", "")
	before, wait, repeat := coderResources, coderBackgroundWait, coderWaitRepeat
	t.Cleanup(func() { coderResources, coderBackgroundWait, coderWaitRepeat = before, wait, repeat })
	coderResources = probe
}

type b1394Run struct {
	opts   Opts
	deps   Deps
	marker string
	rows   []ledger.Object
}

// b1394Background is a background coder whose fake CLI leaves a marker file.
func b1394Background(t *testing.T, timeoutMs float64) *b1394Run {
	t.Helper()
	o, dir := testSetup(t)
	o.Role, o.Background, o.TimeoutMs = "coder", true, timeoutMs
	r := &b1394Run{opts: o, marker: filepath.Join(dir, "child-ran")}
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n: > '"+r.marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.deps = Deps{Stderr: &strings.Builder{}, Bins: map[string]string{"claude": bin}, Environ: []string{"PATH=/usr/bin:/bin"},
		WriteRow: func(row ledger.Object) error { r.rows = append(r.rows, row); return nil }}
	return r
}

func (r *b1394Run) sessions() int {
	entries, _ := os.ReadDir(filepath.Join(r.opts.RunRoot, "sessions"))
	return len(entries)
}

func (r *b1394Run) childRan(within time.Duration) bool {
	for deadline := time.Now().Add(within); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(r.marker); err == nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

func TestB1394BackgroundCoderRefusesWithReason(t *testing.T) {
	b1394Probe(t, func() testslot.Resources { return b1394Short })
	b1182CaptureStderr(t)

	// The session timeout is shorter than the background wait: it wins.
	r := b1394Background(t, 400)
	res, err := Spawn(r.opts, r.deps)
	if err == nil {
		t.Fatalf("background coder started under pressure: %v", res)
	}
	for _, want := range []string{"coder-memory-wait: the coder was not started", "waiting for memory for ", "free=4096 bytes",
		"swap=94/100 bytes", "compressor=30/100 bytes", "need swap<=80% and compressor<=25%", "\nnext: free memory, then run the same command again"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal missing %q: %v", want, err)
		}
	}
	elapsed := regexp.MustCompile(`waiting for memory for ([0-9.]+[a-zµ]+)`).FindStringSubmatch(err.Error())
	if len(elapsed) != 2 {
		t.Fatalf("refusal has no elapsed time: %v", err)
	}
	if d, perr := time.ParseDuration(elapsed[1]); perr != nil || d < 300*time.Millisecond || d > 5*time.Second {
		t.Errorf("elapsed=%q, want about the 400ms session timeout", elapsed[1])
	}
	// the spawn verb prints this code as "spawn: <message>" with exit 1
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Code != "forbidden" {
		t.Errorf("refusal is not an exit-1 spawn refusal: %#v", err)
	}
	if r.sessions() != 0 || len(r.rows) != 0 || r.childRan(200*time.Millisecond) {
		t.Errorf("refused spawn left work: sessions=%d rows=%d", r.sessions(), len(r.rows))
	}

	// A long session timeout: only the background wait counts.
	coderBackgroundWait = 100 * time.Millisecond
	r = b1394Background(t, 3_600_000)
	started := time.Now()
	if _, err := Spawn(r.opts, r.deps); err == nil || !strings.Contains(err.Error(), "the coder was not started") {
		t.Fatalf("long-timeout background coder was not refused: %v", err)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("refusal took %s with a 100ms background wait", took)
	}
}

func TestB1394BackgroundCoderStartsWhenMemoryClears(t *testing.T) {
	var clearsAt time.Time
	calls := 0
	b1394Probe(t, func() testslot.Resources {
		calls++
		if time.Now().Before(clearsAt) {
			return b1394Short
		}
		return testslot.Resources{Known: true, FreeBytes: 8 << 30}
	})
	b1182CaptureStderr(t)

	// Boundary: memory that clears only after the wait does not start a coder.
	coderBackgroundWait = 100 * time.Millisecond
	r := b1394Background(t, 1000)
	clearsAt = time.Now().Add(500 * time.Millisecond)
	if res, err := Spawn(r.opts, r.deps); err == nil || len(r.rows) != 0 || r.sessions() != 0 {
		t.Fatalf("coder started after the background wait ended: res=%v err=%v rows=%d", res, err, len(r.rows))
	}

	// Memory that clears inside the wait starts the coder.
	coderBackgroundWait = 5 * time.Second
	r = b1394Background(t, 1000)
	calls, clearsAt = 0, time.Now().Add(250*time.Millisecond)
	res, err := Spawn(r.opts, r.deps)
	if err != nil {
		t.Fatalf("coder did not start after memory cleared: %v", err)
	}
	if res.Get("status") != "started" || calls < 2 || r.sessions() != 1 || len(r.rows) != 1 || r.rows[0].Get("event") != "session.background" {
		t.Fatalf("res=%v probes=%d sessions=%d rows=%v", res, calls, r.sessions(), r.rows)
	}
	if !r.childRan(10 * time.Second) {
		t.Fatal("the background child never ran")
	}
}

func TestB1394ForegroundWaitRepeatsReason(t *testing.T) {
	calls := 0
	b1394Probe(t, func() testslot.Resources {
		calls++
		r := b1394Short
		r.FreeBytes = uint64(calls) * 4096
		return r
	})
	defaultWait, defaultRepeat := coderBackgroundWait, coderWaitRepeat
	coderBackgroundWait, coderWaitRepeat = 50*time.Millisecond, 100*time.Millisecond
	capture := b1182CaptureStderr(t)
	started := time.Now()
	err := coderAdmission(Opts{Role: "coder", TimeoutMs: 900})
	text := capture()
	lines := regexp.MustCompile(`coder admission: waiting for memory; free=(\d+) bytes;[^\n]*elapsed=([^;\n]+); limit=([^\n]+)`).FindAllStringSubmatch(text, -1)
	if len(lines) < 2 {
		t.Fatalf("wait lines=%d, want a repeated reason: %s", len(lines), text)
	}
	first, last := lines[0], lines[len(lines)-1]
	a, aerr := time.ParseDuration(first[2])
	b, berr := time.ParseDuration(last[2])
	if aerr != nil || berr != nil || b <= a || first[1] == last[1] || first[3] != last[3] {
		t.Errorf("repeat must carry new readings, a larger elapsed and the same limit: first=%q last=%q", first[0], last[0])
	}
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) < 800*time.Millisecond {
		t.Errorf("foreground coder must wait its session timeout, not the background wait: after %s err=%v", time.Since(started), err)
	}
	if defaultRepeat != 30*time.Second || defaultWait != 20*time.Second {
		t.Errorf("defaults: repeat=%s background wait=%s, want 30s and 20s", defaultRepeat, defaultWait)
	}
}
