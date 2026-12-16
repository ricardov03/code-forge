package session

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// B771: Deps.HardTimer starts the foreground session's hard timeout. A child
// that never answers times out when the seam fires (not when a real clock
// runs out); a child that answers is never cut and its timer is stopped.
func TestB771HardTimerSeam(t *testing.T) {
	o, dir := testSetup(t)
	o.Cfg = map[string]any{"levels": map[string]any{"L1": map[string]any{"provider": "anthropic", "model": "claude-x"}}}
	o.TimeoutMs = 1 // A requested duration only: the fake timer decides when to fire.
	fifo := filepath.Join(dir, "B1358-release.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := os.OpenFile(fifo, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = release.Close() })
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\nread -r ready < \"$B1358_RELEASE_FIFO\"\n" +
		"printf '%s' '{\"type\":\"result\",\"is_error\":false,\"result\":\"done\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var asked []time.Duration
	stopped := 0
	deps := Deps{Home: dir, Stderr: &strings.Builder{}, Bins: map[string]string{"claude": bin},
		Environ: []string{"PATH=/usr/bin:/bin", "B1358_RELEASE_FIFO=" + fifo},
		HardTimer: func(d time.Duration) (<-chan time.Time, func()) {
			asked = append(asked, d)
			c := make(chan time.Time, 1)
			if len(asked) == 1 {
				// Let the answering child proceed only after its timer was installed.
				if _, err := release.WriteString("answer\n"); err != nil {
					t.Error(err)
					c <- time.Time{}
				}
			} else {
				// The second child stays blocked on the FIFO until the seam kills it.
				c <- time.Time{}
			}
			return c, func() { stopped++ }
		}}
	// Answering and hanging children synchronize with the seam, without sleeps.
	res, err := Spawn(o, deps)
	if err != nil {
		t.Fatal(err)
	}
	if res.Get("status") != "ok" {
		t.Fatalf("answering child = %v, want ok", res)
	}
	res, err = Spawn(o, deps)
	if err != nil {
		t.Fatal(err)
	}
	if res.Get("status") != "timeout" || res.Get("reason") != "killed after 1 ms" {
		t.Fatalf("hanging child = %v, want the timeout the seam fired", res)
	}
	if len(asked) != 2 || asked[0] != time.Millisecond || asked[1] != time.Millisecond || stopped != 2 {
		t.Fatalf("seam asked %v, stopped %d", asked, stopped)
	}
}
