package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

// Same-package tests replace the probe so fake coders ignore host pressure.
var coderResources = testslot.SystemResources

var (
	// spawn --background returns at once, so its coder waits only briefly (B1394).
	coderBackgroundWait = 20 * time.Second
	// A long wait repeats its reason, so a late reader of stderr sees it (B1394).
	coderWaitRepeat = 30 * time.Second
)

// Coder pressure admission supplements, rather than raises, caps.coders.
// It runs for foreground and detached coders, never preview or review jobs.
// A foreground coder waits up to its session timeout; a background coder waits
// coderBackgroundWait at most and is then refused.
func coderAdmission(o Opts) error {
	if o.Role != "coder" || testslot.Disabled() {
		return nil
	}
	timeout := time.Duration(o.TimeoutMs * float64(time.Millisecond))
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	if o.Background {
		timeout = min(timeout, coderBackgroundWait)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	started := time.Now()
	var last testslot.Resources
	err := coderMemoryWait(ctx, func() testslot.Resources {
		last = coderResources()
		return last
	})
	if o.Background && errors.Is(err, context.DeadlineExceeded) {
		// "forbidden" is a code the spawn verb prints as "spawn: ..." with exit 1
		return &Error{"forbidden", fmt.Sprintf("coder-memory-wait: the coder was not started; waiting for memory for %s; %s\nnext: free memory, then run the same command again",
			time.Since(started).Round(time.Millisecond), coderReadings(last))}
	}
	return err
}

func coderReadings(r testslot.Resources) string {
	return fmt.Sprintf("free=%d bytes; swap=%d/%d bytes; compressor=%d/%d bytes; need swap<=80%% and compressor<=25%%",
		r.FreeBytes, r.SwapUsed, r.SwapTotal, r.CompressorBytes, r.TotalBytes)
}

func coderMemoryWait(ctx context.Context, probe func() testslot.Resources) error {
	started := time.Now()
	limit := "none"
	if deadline, ok := ctx.Deadline(); ok {
		limit = max(0, time.Until(deadline)).Round(time.Millisecond).String()
	}
	var announced time.Time
	for resources := probe(); resources.MemoryShort(); resources = probe() {
		if announced.IsZero() || time.Since(announced) >= coderWaitRepeat {
			announced = time.Now()
			fmt.Fprintf(os.Stderr, "coder admission: waiting for memory; %s; elapsed=%s; limit=%s\n",
				coderReadings(resources), time.Since(started).Round(time.Millisecond), limit)
		}
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			fmt.Fprintf(os.Stderr, "coder admission: memory wait stopped after %s: %v\n", time.Since(started).Round(time.Millisecond), ctx.Err())
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}
