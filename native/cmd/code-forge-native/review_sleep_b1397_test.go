package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// B1397: `--max` counts awake time. A sleeping Mac stops Go's monotonic
// clock while the wall clock runs on, so a time read after a sleep of n
// seconds is a time.Now() whose wall part alone is n seconds ahead.

// b1397Slept is now as read after a sleep of secs seconds: only the wall part
// moves. A time.Time from time.Now() sets the top bit of its first word and
// holds the wall seconds from bit 30 up.
func b1397Slept(now time.Time, secs int64) time.Time {
	word := (*uint64)(unsafe.Pointer(&now))
	if *word>>63 == 1 {
		*word += uint64(secs) << 30
	}
	return now
}

// b1397CheckSlept proves that b1397Slept still fits Go's time.Time.
func b1397CheckSlept(t *testing.T, secs int64) {
	t.Helper()
	now := time.Now()
	woke := b1397Slept(now, secs)
	if awake, wall := woke.Sub(now), woke.UnixMilli()-now.UnixMilli(); awake.Abs() >= time.Second || wall != secs*1000 {
		t.Fatalf("a sleep of %d s must move only the wall clock: awake %s, wall %d ms", secs, awake, wall)
	}
}

// b1397Clock replaces rvfNow. Its times go through move once jumped is set.
type b1397Clock struct {
	move   func(time.Time) time.Time
	ready  string // written by the fake reviewer when it starts; "" for none
	polled func() // runs at the 8th moved time, a few polls after the jump
	jumped atomic.Bool
	seen   atomic.Int32
	moved  atomic.Int32
}

func (c *b1397Clock) now() time.Time {
	now := time.Now()
	if !c.jumped.Load() && c.ready != "" {
		// The first reviewer can start before the wait does, so the first
		// two times read after it are left alone: they can be the wait's
		// own start.
		if _, err := os.Stat(c.ready); err == nil && c.seen.Add(1) > 2 {
			c.jumped.Store(true)
		}
	}
	if !c.jumped.Load() {
		return now
	}
	if c.moved.Add(1) == 8 && c.polled != nil {
		c.polled()
	}
	return c.move(now)
}

func b1397SetClock(t *testing.T, c *b1397Clock) {
	t.Helper()
	old := rvfNow
	rvfNow = c.now
	t.Cleanup(func() { rvfNow = old })
}

// b1397Hold makes the fake reviewer write ready and then hold its answer
// until release is called (at most 30 s).
func b1397Hold(t *testing.T, f b1077Fixture) (ready string, release func()) {
	t.Helper()
	reviewer := filepath.Join(f.bin, "b1397-reviewer")
	if err := os.Rename(filepath.Join(f.bin, "claude"), reviewer); err != nil {
		t.Fatal(err)
	}
	ready = filepath.Join(f.dir, "b1397-ready")
	open := filepath.Join(f.dir, "b1397-open")
	f.reviewer(t, fmt.Sprintf(`#!/bin/sh
echo ready > '%s'
tries=0
while [ ! -f '%s' ] && [ "$tries" -lt 600 ]; do
  sleep 0.05
  tries=$((tries + 1))
done
exec '%s' "$@"
`, ready, open, reviewer))
	release = func() { _ = os.WriteFile(open, []byte("go\n"), 0600) }
	t.Cleanup(release)
	return ready, release
}

// b1397Review runs the review verb in this process, so that rvfNow is ours;
// every step and the worker are children of the built binary, as always.
func b1397Review(t *testing.T, repo, binary string, env []string, args ...string) (code int, out, errOut string) {
	t.Helper()
	for _, kv := range env {
		key, value, _ := strings.Cut(kv, "=")
		t.Setenv(key, value)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	oldSelf, oldOut, oldErr := rvfSelf, safeStdout, safeStderr
	defer func() {
		rvfSelf, safeStdout, safeStderr = oldSelf, oldOut, oldErr
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
	}()
	var stdout, stderr bytes.Buffer
	rvfSelf = func() (string, error) { return binary, nil }
	safeStdout, safeStderr = &stdout, &stderr
	code = runReviewVerb(args)
	return code, stdout.String(), stderr.String()
}

var b1397Line = regexp.MustCompile(`(?m)^review: .*\bslept (\d+) s\b.*$`)

// b1397Sleeps is the length named by each sleep line of a stderr text.
func b1397Sleeps(text string) []int {
	out := []int{}
	for _, m := range b1397Line.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	return out
}

func b1397OneSleep(t *testing.T, stderr string) {
	t.Helper()
	if got := b1397Sleeps(stderr); len(got) != 1 || got[0] < 801 || got[0] > 803 {
		t.Errorf("sleep lines = %v, want exactly one that names 802 s\n%s", got, stderr)
	}
}

// b1397Files are the files a whole-tree review of b1233Setup(t, 1) reads.
var b1397Files = []string{".gitignore", "src/a.txt", "src/b.txt", "src/f00.go"}

// b1397Jumped reviews those files with --json --max 300 while the wall clock
// jumps secs seconds after the reviewer started (0: an unchanged clock).
func b1397Jumped(t *testing.T, secs int64) (code int, out, errOut string) {
	t.Helper()
	b1397CheckSlept(t, secs)
	s := b1233Setup(t, 1)
	ready, release := b1397Hold(t, s.b1077Fixture)
	c := &b1397Clock{ready: ready, polled: release, move: func(now time.Time) time.Time { return b1397Slept(now, secs) }}
	b1397SetClock(t, c)
	code, out, errOut = b1397Review(t, s.repo, s.binary, s.env, "--json", "--max", "300")
	if !c.jumped.Load() {
		t.Fatalf("the clock never jumped: the reviewer did not start\n%s", errOut)
	}
	return code, out, errOut
}

func b1397Approved(t *testing.T, code int, stderr string) {
	t.Helper()
	labels := b1233Labels(stderr)
	for _, file := range b1397Files {
		if labels[file] != "approved" {
			t.Errorf("%s label = %q, want approved", file, labels[file])
		}
	}
	if code != 0 || t.Failed() {
		t.Fatalf("review = %d, want 0 with %d approved files\n%s", code, len(b1397Files), stderr)
	}
}

func TestB1397SleepIsNotReviewTime(t *testing.T) {
	t.Run("ticket wait", func(t *testing.T) {
		code, _, stderr := b1397Jumped(t, 802)
		b1397Approved(t, code, stderr)
	})

	// The wait for another review's worker (B997) has the same limit.
	t.Run("queue wait", func(t *testing.T) {
		b1397CheckSlept(t, 802)
		bin, f, env := b997Setup(t)
		b460Write(t, filepath.Join(f.bin, "claude"), b553Claude)
		other := "r-20260101-000000-b13970"
		b997StartRun(t, bin, f, env, other)
		c := &b1397Clock{move: func(now time.Time) time.Time { return b1397Slept(now, 802) }}
		b1397SetClock(t, c)
		polls, oldSleep := 0, rvfQueueSleep
		t.Cleanup(func() { rvfQueueSleep = oldSleep })
		rvfQueueSleep = func(time.Duration) {
			polls++
			switch polls {
			case 1:
				c.jumped.Store(true)
			case 3:
				if r := b997Exec(t, f, env, bin, "run", "end", "--run", other); r.code != 0 {
					t.Errorf("run end %s: exit %d %q", other, r.code, r.err)
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		code, _, stderr := b1397Review(t, f.repo, bin, env, "--files", "src/a.txt", "--max", "300")
		if label := b1233Labels(stderr)["src/a.txt"]; code != 0 || label != "approved" || polls < 3 {
			t.Fatalf("review = %d, src/a.txt %q after %d queue polls; want 0, approved, at least 3\n%s", code, label, polls, stderr)
		}
		b1397OneSleep(t, stderr)
	})
}

func TestB1397AwakeLimitStillEnds(t *testing.T) {
	stopped := func(t *testing.T, code int, stderr string, files ...string) {
		t.Helper()
		labels := b1233Labels(stderr)
		for _, file := range files {
			if labels[file] != "stopped: timeout" {
				t.Errorf("%s label = %q, want \"stopped: timeout\"", file, labels[file])
			}
		}
		if code != 1 || t.Failed() {
			t.Fatalf("review past its limit = %d, want 1\n%s", code, stderr)
		}
		if got := b1397Sleeps(stderr); len(got) != 0 {
			t.Fatalf("an awake wait named a sleep: %v\n%s", got, stderr)
		}
	}
	t.Run("in process", func(t *testing.T) {
		s := b1233Setup(t, 1)
		ready, _ := b1397Hold(t, s.b1077Fixture)
		// Both clocks move: 802 s passed awake.
		b1397SetClock(t, &b1397Clock{ready: ready, move: func(now time.Time) time.Time { return now.Add(802 * time.Second) }})
		code, _, stderr := b1397Review(t, s.repo, s.binary, s.env, "--json", "--max", "300")
		stopped(t, code, stderr, b1397Files...)
	})
	// One file is waited for by a `review-file --wait` child.
	t.Run("child", func(t *testing.T) {
		s := b1233Setup(t, 1)
		b1397Hold(t, s.b1077Fixture)
		code, _, stderr := b1397Review(t, s.repo, s.binary, s.env, "--files", "src/a.txt", "--max", "1")
		stopped(t, code, stderr, "src/a.txt")
	})
}

func TestB1397SleepIsNamed(t *testing.T) {
	docs := map[int64]string{}
	for _, secs := range []int64{0, 30, 802} {
		t.Run(fmt.Sprintf("%d s", secs), func(t *testing.T) {
			code, stdout, stderr := b1397Jumped(t, secs)
			b1397Approved(t, code, stderr)
			docs[secs] = b553Mask(stdout)
			if secs == 802 {
				b1397OneSleep(t, stderr)
			} else if got := b1397Sleeps(stderr); len(got) != 0 {
				t.Errorf("a %d s sleep was named: %v\n%s", secs, got, stderr)
			}
		})
	}
	t.Run("timeout after a sleep", func(t *testing.T) {
		s := b1233Setup(t, 1)
		ready, _ := b1397Hold(t, s.b1077Fixture)
		b1397SetClock(t, &b1397Clock{ready: ready, move: func(now time.Time) time.Time {
			return b1397Slept(now, 802).Add(301 * time.Second)
		}})
		env := append(s.env, "CODE_FORGE_NO_ERROR_LOG=")
		code, _, stderr := b1397Review(t, s.repo, s.binary, env, "--json", "--max", "300")
		if label := b1233Labels(stderr)["src/a.txt"]; code != 1 || label != "stopped: timeout" {
			t.Errorf("review = %d, src/a.txt %q; want 1, stopped: timeout\n%s", code, label, stderr)
		}
		b1397OneSleep(t, stderr)
		// The error log keeps the review's own last message.
		if message, _, _ := b699LastEntry(t, s.home); !strings.HasSuffix(message, "stopped: timeout") {
			t.Errorf("error log message = %q, want the file's \"stopped: timeout\"", message)
		}
	})
	if !strings.HasPrefix(docs[0], `{"ok":true,`) || !strings.Contains(docs[0], `"totals":{"files":4,"approved":4,`) {
		t.Fatalf("result JSON without a sleep:\n%s", docs[0])
	}
	for _, secs := range []int64{30, 802} {
		if docs[secs] != docs[0] {
			t.Errorf("result JSON after a %d s sleep differs:\n%s\nwithout a sleep:\n%s", secs, docs[secs], docs[0])
		}
	}
}
