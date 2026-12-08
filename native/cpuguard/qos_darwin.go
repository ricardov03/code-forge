//go:build darwin

package cpuguard

import "syscall"

func background() error {
	// Darwin's process background policy (sys/resource.h), not POSIX nice.
	return syscall.Setpriority(4 /* PRIO_DARWIN_PROCESS */, 0, 0x1000 /* PRIO_DARWIN_BG */)
}

func lower() error {
	priority, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	if err != nil {
		return err
	}
	if priority >= 10 {
		return nil
	}
	return syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)
}
