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
//
// Over the limits, a coder still starts at once when macOS itself reports
// normal pressure and no other coder is alive on the machine (B1399). Every
// coder that starts at a known pressure level holds a place (coderPlace), so
// later ones see it. A failed check never starts a coder.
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
	place := o.place
	if place == nil { // no session follows: the place ends with this call
		place = &coderPlace{}
		defer place.close()
	}
	ctx = context.WithValue(ctx, coderPlaceKey{}, place)
	started := time.Now()
	var last testslot.Resources
	err := coderMemoryWait(ctx, func() testslot.Resources {
		last = coderResources()
		return last
	})
	if o.Background && errors.Is(err, context.DeadlineExceeded) {
		// "forbidden" is a code the spawn verb prints as "spawn: ..." with exit 1
		return &Error{"forbidden", fmt.Sprintf("coder-memory-wait: the coder was not started; waiting for memory for %s; %s\nnext: free memory, then run the same command again",
			time.Since(started).Round(time.Millisecond), coderReadings(last, place))}
	}
	if err == nil && place.file == nil && last.PressureLevel != 0 {
		if serr := place.share(); serr != nil {
			fmt.Fprintf(os.Stderr, "coder admission: other coders cannot see this one: %v\n", serr)
		}
	}
	return err
}

// coderReadings says what the coder waits for. At normal pressure the last
// try to start alone has already answered if another coder is running; at the
// other known levels it is asked here, so only when a text is written.
func coderReadings(r testslot.Resources, place *coderPlace) string {
	level, other, hint := "unknown", "unknown", ""
	switch r.PressureLevel {
	case 0:
	case 1:
		level, other = "normal(1)", place.other
		hint = "; the limits stay because the check for other coders gave no answer"
		if other == "yes" {
			hint = "; may start when the other coder ends"
		}
	default:
		switch r.PressureLevel {
		case 2:
			level = "warning(2)"
		case 4:
			level = "critical(4)"
		default:
			level = fmt.Sprintf("unknown(%d)", r.PressureLevel)
		}
		place.look()
		other = place.other
		hint = "; a coder may start alone at pressure=normal(1)"
	}
	return fmt.Sprintf("free=%d bytes; swap=%d/%d bytes; compressor=%d/%d bytes; need swap<=80%% and compressor<=25%%; pressure=%s; another coder is running: %s%s",
		r.FreeBytes, r.SwapUsed, r.SwapTotal, r.CompressorBytes, r.TotalBytes, level, other, hint)
}

// coderMemoryWait returns when the readings are within the limits, or when the
// coder took the place in ctx as the only one at normal pressure.
func coderMemoryWait(ctx context.Context, probe func() testslot.Resources) error {
	place, _ := ctx.Value(coderPlaceKey{}).(*coderPlace)
	if place == nil {
		place = &coderPlace{}
		defer place.close()
	}
	started := time.Now()
	limit := "none"
	if deadline, ok := ctx.Deadline(); ok {
		limit = max(0, time.Until(deadline)).Round(time.Millisecond).String()
	}
	var announced time.Time
	for resources := probe(); resources.MemoryShort(); resources = probe() {
		if resources.PressureLevel == 1 && place.takeAlone() {
			return nil
		}
		if announced.IsZero() || time.Since(announced) >= coderWaitRepeat {
			announced = time.Now()
			fmt.Fprintf(os.Stderr, "coder admission: waiting for memory; %s; elapsed=%s; limit=%s\n",
				coderReadings(resources, place), time.Since(started).Round(time.Millisecond), limit)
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
