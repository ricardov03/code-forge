package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// These are kernel flock locks, unlike filelock's exclusive-create owner
// files. Never unlink: waiters must all lock the same inode, even after a crash.
func hookDeferredSlot(deadline time.Time, log io.Writer) (func(), error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".code-forge", "locks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	said := false
	for time.Now().Before(deadline) {
		for slot := 0; slot < 2; slot++ {
			f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("deferred-review-%d.flock", slot)), os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				return nil, err
			}
			// os.OpenFile already marks close-on-exec: review children never hold slots.
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err == nil {
				return func() { _ = f.Close() }, nil
			}
			_ = f.Close()
			if err != syscall.EWOULDBLOCK && err != syscall.EAGAIN {
				return nil, err
			}
		}
		if !said {
			fmt.Fprintln(log, "waiting for a deferred-review slot (2 busy)")
			said = true
		}
		time.Sleep(min(50*time.Millisecond, max(0, time.Until(deadline))))
	}
	return nil, fmt.Errorf("timeout waiting for a deferred-review slot")
}
