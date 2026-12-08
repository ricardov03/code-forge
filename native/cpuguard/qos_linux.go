//go:build linux

package cpuguard

import (
	"os"
	"strconv"
	"syscall"
)

func background() error { return lower() }

func lower() error {
	// Linux nice is per-thread. Cover existing Go runtime threads; repeat
	// until no thread needed a change so concurrently created threads inherit
	// nice >= 10 from a parent already covered by the walk.
	for {
		threads, err := os.ReadDir("/proc/self/task")
		if err != nil {
			return err
		}
		changed := false
		for _, thread := range threads {
			tid, err := strconv.Atoi(thread.Name())
			if err != nil {
				continue
			}
			priority, err := syscall.Getpriority(syscall.PRIO_PROCESS, tid)
			if err == syscall.ESRCH {
				continue
			}
			if err != nil {
				return err
			}
			// Go Getpriority returns 20 - nice on Linux. Never lower niceness.
			if 20-priority >= 10 {
				continue
			}
			if err := syscall.Setpriority(syscall.PRIO_PROCESS, tid, 10); err != nil {
				if err == syscall.ESRCH {
					continue
				}
				return err
			}
			changed = true
		}
		if !changed {
			return nil
		}
	}
}
