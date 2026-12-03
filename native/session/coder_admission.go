package session

import (
	"context"
	"github.com/ricardov03/code-forge/native/testslot"
	"time"
)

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
	return coderMemoryWait(ctx, testslot.SystemResources)
}

func coderMemoryWait(ctx context.Context, probe func() testslot.Resources) error {
	for probe().MemoryShort() {
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}
