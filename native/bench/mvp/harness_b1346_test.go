package mvp

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestB1346GroupCleanupEPERM(t *testing.T) {
	for _, tc := range []struct {
		name      string
		errors    []error
		wantError error
		wantCalls int
		wantWait  time.Duration
	}{
		{"transient-then-gone", []error{syscall.EPERM, syscall.EPERM, syscall.ESRCH}, nil, 3, 20 * time.Millisecond},
		{"transient-then-signaled", []error{syscall.EPERM, syscall.EPERM, nil}, nil, 3, 20 * time.Millisecond},
		{"persistent", []error{syscall.EPERM}, syscall.EPERM, 4, 30 * time.Millisecond},
		{"other-error", []error{syscall.EINVAL}, syscall.EINVAL, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kill, timeout, now, sleep := mvpGroupCleanupKill, mvpGroupCleanupTimeout, mvpGroupCleanupNow, mvpGroupCleanupSleep
			t.Cleanup(func() {
				mvpGroupCleanupKill, mvpGroupCleanupTimeout, mvpGroupCleanupNow, mvpGroupCleanupSleep = kill, timeout, now, sleep
			})
			clock := time.Unix(0, 0)
			var waited time.Duration
			mvpGroupCleanupTimeout = 30 * time.Millisecond
			mvpGroupCleanupNow = func() time.Time { return clock }
			mvpGroupCleanupSleep = func(d time.Duration) {
				if d <= 0 || d > 10*time.Millisecond {
					t.Fatalf("retry sleep = %v, want (0, 10ms]", d)
				}
				waited += d
				clock = clock.Add(d)
			}
			calls, group := 0, 0
			mvpGroupCleanupKill = func(pid int, signal syscall.Signal) error {
				if pid >= -1 || signal != syscall.SIGKILL || (calls > 0 && pid != group) {
					t.Fatalf("cleanup target = (%d, %v), want same negative group and SIGKILL", pid, signal)
				}
				group = pid
				i := calls
				calls++
				if i >= len(tc.errors) {
					i = len(tc.errors) - 1
				}
				return tc.errors[i]
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			out, err := command(ctx, t.TempDir(), []string{"sh", "-c", "printf done"}, nil, nil)
			if tc.wantError == nil {
				if err != nil || string(out) != "done" {
					t.Fatalf("command output = %q, error = %v; want done, nil", out, err)
				}
			} else if !errors.Is(err, tc.wantError) || !strings.Contains(err.Error(), "process group cleanup failed") {
				t.Fatalf("cleanup error = %v, want process group cleanup failed wrapping %v", err, tc.wantError)
			}
			if calls != tc.wantCalls || waited != tc.wantWait {
				t.Fatalf("cleanup calls = %d, wait = %v; want %d, %v", calls, waited, tc.wantCalls, tc.wantWait)
			}
			t.Logf("cleanup calls=%d, simulated wait=%v, deadline=%v", calls, waited, mvpGroupCleanupTimeout)
		})
	}
}
