package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Review processes share numbered, persistent flock files. Never unlink them:
// a waiter may already have the inode open. Close-on-exec keeps the provider
// from inheriting a slot; an exited worker releases its flock automatically.
func acquireReviewSlot(o Opts, deps Deps, provider string) (func(), error) {
	if provider != "anthropic" || o.Role != "reviewer" && o.Role != "judge" {
		return func() {}, nil
	}
	limit := 4
	if n, ok := section(o.Cfg, "review")["machine_parallel"].(float64); ok && n >= 1 && n <= 16 && n == float64(int(n)) {
		limit = int(n)
	}
	home := deps.Home
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	dir := filepath.Join(home, ".code-forge", "queue", "review")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("review slots: %w", err)
	}
	timeout := time.Duration(o.TimeoutMs * float64(time.Millisecond))
	if timeout <= 0 {
		timeout = DefaultTimeoutMs * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		for i := 0; i < limit; i++ {
			f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("anthropic-%02d.lock", i)), os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				return nil, fmt.Errorf("review slots: %w", err)
			}
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err == nil {
				var once sync.Once
				return func() { once.Do(func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }) }, nil
			}
			_ = f.Close()
			if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
				return nil, fmt.Errorf("review slots: %w", err)
			}
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("review slots: %w", ctx.Err())
		case <-timer.C:
		}
	}
}
