package testslot

import (
	"context"
	"strings"
)

// MemoryShort includes pressure hidden by reclaimable file-backed pages.
// Missing counters do not turn an otherwise unknown probe into a refusal.
func (r Resources) MemoryShort() bool {
	return r.SwapTotal > 0 && float64(r.SwapUsed)/float64(r.SwapTotal) > .8 ||
		r.TotalBytes > 0 && float64(r.CompressorBytes)/float64(r.TotalBytes) > .25
}

// AcquireDefault uses the caller's HOME before any disposable test HOME is
// installed. Children must receive HeldEnv to avoid waiting on their parent.
func AcquireDefault(ctx context.Context, request Request) (func(), error) {
	q, err := Default()
	if err != nil {
		return nil, err
	}
	return q.Acquire(ctx, request)
}

// HeldEnv marks a child as inside its parent's slot and removes run identity:
// tests that launch a CLI must use their own fixture run.
func HeldEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if len(kv) >= len(EnvHeld)+1 && kv[:len(EnvHeld)+1] == EnvHeld+"=" {
			continue
		}
		if strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, EnvHeld+"=1")
}
