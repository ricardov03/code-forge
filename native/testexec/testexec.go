// Package testexec gives test helpers child commands that cannot hang the
// test binary (B1195). A child that outlives its limit is killed, the test is
// marked failed with its name and the command line, and WaitDelay stops a
// grandchild that holds the output pipes open from blocking Wait.
//
// Use it only from tests, for commands the test waits on (Run, Output,
// CombinedOutput). Background children that a test starts and stops itself
// keep their own lifecycle.
package testexec

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// DefaultTimeout bounds one child command. Fixture git calls take
// milliseconds and test-binary or go build children a few minutes at most,
// so five minutes fails a stuck child long before the package's -timeout.
const DefaultTimeout = 5 * time.Minute

// WaitDelay is how long Wait waits for the output pipes to close after the
// child exits or is killed, before it closes them itself.
const WaitDelay = 10 * time.Second

// SlowTimeout bounds heavy children: go build, or the test binary re-run as
// a CLI child that may itself build or test a fixture.
const SlowTimeout = 15 * time.Minute

// Command is exec.Command with DefaultTimeout. See CommandTimeout.
func Command(t testing.TB, name string, args ...string) *exec.Cmd {
	t.Helper()
	return CommandTimeout(t, DefaultTimeout, name, args...)
}

// Slow is exec.Command with SlowTimeout. See CommandTimeout.
func Slow(t testing.TB, name string, args ...string) *exec.Cmd {
	t.Helper()
	return CommandTimeout(t, SlowTimeout, name, args...)
}

// CommandTimeout returns a command that is killed after d. When the limit
// fires, t gets an error that names the test, the limit, the command line
// and its folder, and the caller's Run/Output returns the kill error. The
// context is released when the test ends.
func CommandTimeout(t testing.TB, d time.Duration, name string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = WaitDelay
	if d < WaitDelay {
		cmd.WaitDelay = d
	}
	line := strings.Join(append([]string{name}, args...), " ")
	cmd.Cancel = func() error {
		// Only the deadline is a failure. A cancel from t.Cleanup means the
		// test already ended; reporting then would log after completion.
		if ctx.Err() == context.DeadlineExceeded {
			t.Errorf("%s: child command timed out after %s and was killed: %s (dir %q)", t.Name(), d, line, cmd.Dir)
		}
		return cmd.Process.Kill()
	}
	return cmd
}
