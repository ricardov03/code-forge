package session

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

// Same-package tests replace the probe so fake coders ignore host pressure.
var coderResources = testslot.SystemResources

// Coder pressure admission supplements, rather than raises, caps.coders.
// It runs for foreground and detached coders, never preview or review jobs.
func coderAdmission(o Opts) error {
	if o.Role != "coder" || testslot.Disabled() {
		return nil
	}
	timeout := time.Duration(o.TimeoutMs * float64(time.Millisecond))
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return coderMemoryWait(ctx, coderResources)
}

func coderMemoryWait(ctx context.Context, probe func() testslot.Resources) error {
	started := time.Now()
	announced := false
	for resources := probe(); resources.MemoryShort(); resources = probe() {
		if !announced {
			limit := "none"
			if deadline, ok := ctx.Deadline(); ok {
				limit = max(0, time.Until(deadline)).Round(time.Millisecond).String()
			}
			fmt.Fprintf(os.Stderr, "coder admission: waiting for memory; free=%d bytes; swap=%d/%d bytes; compressor=%d/%d bytes; need swap<=80%% and compressor<=25%%; elapsed=%s; limit=%s\n",
				resources.FreeBytes, resources.SwapUsed, resources.SwapTotal, resources.CompressorBytes, resources.TotalBytes, time.Since(started).Round(time.Millisecond), limit)
			announced = true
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
