package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// Nil uses the real ps call and backoff. Tests inject only the listing path.
var b1268FixturePS func(...string) (string, error)
var b1268FixturePause func(time.Duration)

// The fixture needs diagnostics; ordinary runPsOutput callers keep their API.
func b1268FixturePsOutput(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, runPsBinary(), args...)
	cmd.Env = runPsEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		err = errors.Join(err, ctx.Err())
		if cause := strings.TrimSpace(stderr.String()); cause != "" {
			err = fmt.Errorf("%w; stderr: %s", err, cause)
		}
	}
	return string(out), err
}

func TestB1268ProcessListingRetries(t *testing.T) {
	for _, failures := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(failures), func(t *testing.T) {
			oldPS, oldPause := b1268FixturePS, b1268FixturePause
			t.Cleanup(func() { b1268FixturePS, b1268FixturePause = oldPS, oldPause })
			calls, pauses := 0, 0
			b1268FixturePause = func(time.Duration) { pauses++ }
			b1268FixturePS = func(args ...string) (string, error) {
				calls++
				if !slices.Equal(args, []string{"-A", "-ww", "-o", "uid=,pid=,ppid=,stat=,rss=,lstart=,command="}) {
					t.Fatalf("listing args = %v", args)
				}
				if calls <= failures {
					return "", fmt.Errorf("transient ps failure %d", calls)
				}
				return fmt.Sprintf("%d 900001 %d S 100 Wed Dec 16 12:00:00 2026 /b1268-fixture worker\n%d 900002 900001 S 100 Wed Dec 16 12:00:00 2026 reviewer\n", os.Getuid(), os.Getpid(), os.Getuid()), nil
			}
			got := b1113FixtureProcesses(t, "", "/b1268-fixture")
			if !slices.Equal(got, []int{900001, 900002}) || calls != failures+1 || pauses != failures {
				t.Fatalf("pids=%v attempts=%d backoffs=%d; want [900001 900002], %d, %d", got, calls, pauses, failures+1, failures)
			}
			t.Logf("listing attempts=%d backoffs=%d survivors=%d", calls, pauses, len(got))
		})
	}
}

func TestB1268ProcessListingFailureNamesCause(t *testing.T) {
	if os.Getenv("B1268_PS_FAILURE_CHILD") == "1" {
		calls, pauses := 0, 0
		b1268FixturePause = func(time.Duration) { pauses++ }
		b1268FixturePS = func(...string) (string, error) {
			calls++
			switch calls {
			case 1:
				return "", fmt.Errorf("exit status 23: b1268 ps temporarily unavailable")
			case 2:
				return "", context.DeadlineExceeded
			default:
				return "", fmt.Errorf("exit status 24: b1268 ps resource exhausted")
			}
		}
		got := b1113FixtureProcesses(t, "", "/b1268-fixture")
		fmt.Printf("b1268 attempts=%d backoffs=%d rows=%d failed=%t\n", calls, pauses, len(got), t.Failed())
		return
	}
	_, psErr := b1268FixturePsOutput("--b1268-invalid-option")
	var psExit *exec.ExitError
	if !errors.As(psErr, &psExit) || psExit.ExitCode() == 0 || !strings.Contains(psErr.Error(), "; stderr: ") {
		t.Fatalf("real ps failure must retain exit status and stderr: %v", psErr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestB1268ProcessListingFailureNamesCause$", "-test.v")
	cmd.Env = append(os.Environ(), "B1268_PS_FAILURE_CHILD=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("failure reporter child: %v\n%s", ctx.Err(), out)
	}
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		t.Fatalf("persistent listing failure must fail the test: err=%v\n%s", err, out)
	}
	for _, want := range []string{"fixture cleanup could not inspect processes", "attempt 1", "exit status 23: b1268 ps temporarily unavailable", "attempt 2", "context deadline exceeded", "attempt 3", "exit status 24: b1268 ps resource exhausted", "b1268 attempts=3 backoffs=2 rows=0 failed=true"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("failure report missing %q:\n%s", want, out)
		}
	}
	t.Logf("persistent listing report:\n%s", out)
}
