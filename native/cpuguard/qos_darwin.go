//go:build darwin

package cpuguard

import "syscall"

func background() error {
	// Darwin's process background policy (sys/resource.h), not POSIX nice.
	return syscall.Setpriority(4 /* PRIO_DARWIN_PROCESS */, 0, 0x1000 /* PRIO_DARWIN_BG */)
}
