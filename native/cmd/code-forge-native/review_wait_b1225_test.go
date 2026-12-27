package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1225: the worker of another review registers after the first check of
// `run start`, so the launch is refused with this review's run on disk.

// TestB1225StartChild is a child process, not a test of its own: it runs the
// arguments after "--" with the script of B1225_WORKER as the worker binary.
func TestB1225StartChild(t *testing.T) {
	script := os.Getenv("B1225_WORKER")
	if script == "" {
		return // started by the other tests of this file only
	}
	runWorkerBinary = func() (string, error) { return script, nil }
	for i, arg := range os.Args {
		if arg == "--" {
			code, err := run(os.Args[i+1:])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			os.Exit(code)
		}
	}
	os.Exit(97)
}

type b1225Got struct {
	code, polls int
	stderr      string
	runs        map[string]any // run id -> status of its record
}

// b1225Review reviews one file. The worker of its first `run start` is the
// shell text atLaunch, which runs after the check that no other worker lives
// and before the worker; onPoll runs in place of each pause of the wait. Every
// pause moves the review's clock 10 s, and the review has 60 s.
func b1225Review(t *testing.T, atLaunch string, onPoll func(poll int, cf func(args ...string))) b1225Got {
	t.Helper()
	bin, f, env := b997Setup(t)
	b460Write(t, filepath.Join(f.bin, "claude"), b553Claude)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	worker, wrapper, used := filepath.Join(f.dir, "worker.sh"), filepath.Join(f.dir, "cf.sh"), filepath.Join(f.dir, "used")
	for path, text := range map[string]string{
		worker: "#!/bin/sh\ncf='" + bin + "'\n" + atLaunch + "\nexec \"$cf\" \"$@\"\n",
		wrapper: "#!/bin/sh\nif [ \"$1 $2\" = 'run start' ] && [ ! -e '" + used + "' ]; then\n: > '" + used + "'\n" +
			"B1225_WORKER='" + worker + "' exec '" + self + "' '-test.run=^TestB1225StartChild$' -- \"$@\"\nfi\nexec '" + bin + "' \"$@\"\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := b1225Got{runs: map[string]any{}}
	var moved atomic.Int64
	oldNow, oldSleep := rvfNow, rvfQueueSleep
	defer func() { rvfNow, rvfQueueSleep = oldNow, oldSleep }()
	rvfNow = func() time.Time { return oldNow().Add(time.Duration(moved.Load())) }
	rvfQueueSleep = func(time.Duration) {
		got.polls++
		moved.Add(int64(10 * time.Second))
		if onPoll != nil {
			onPoll(got.polls, func(args ...string) {
				if r := b997Exec(t, f, env, append([]string{bin}, args...)...); r.code != 0 {
					t.Errorf("%v: exit %d %q", args, r.code, r.err)
				}
			})
		}
	}
	got.code, _, got.stderr = b1397Review(t, f.repo, wrapper, env, "--files", "src/a.txt", "--max", "60")
	records, _ := filepath.Glob(filepath.Join(f.home, ".code-forge", "runs", "*.json"))
	for _, path := range records {
		data, _ := os.ReadFile(path)
		record, err := ledger.DecodeObject(data)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		got.runs[runString(record.Get("run_id"))] = record.Get("status")
	}
	return got
}

const b1225Other = "r-20260101-000000-b12250"

// b1225Start is the shell line that starts run id with its own live worker.
func b1225Start(id string) string {
	return `"$cf" run start --cwd "$PWD" --run ` + id + ` >/dev/null || exit 9`
}

func TestB1225LaunchRefusalWaits(t *testing.T) {
	got := b1225Review(t, b1225Start(b1225Other), func(poll int, cf func(args ...string)) {
		if poll == 3 {
			cf("run", "end", "--run", b1225Other)
		}
	})
	if got.code != 0 || got.polls != 3 || b1233Labels(got.stderr)["src/a.txt"] != "approved" {
		t.Fatalf("review = %d after %d pauses, want 0 after 3 with src/a.txt approved\n%s", got.code, got.polls, got.stderr)
	}
	if n := strings.Count(got.stderr, "waiting for review run "+b1225Other+" to end"); n != 1 {
		t.Errorf("%d wait notes, want 1\n%s", n, got.stderr)
	}
	// The run on disk was used: no second record, and both runs ended.
	if len(got.runs) != 2 {
		t.Errorf("run records %v, want this review's and %s", got.runs, b1225Other)
	}
	for id, status := range got.runs {
		if status != "ended" {
			t.Errorf("run %s is %v after the review, want ended", id, status)
		}
	}
}

func TestB1225OtherRefusalsFailAtOnce(t *testing.T) {
	for _, c := range []struct {
		name, atLaunch string
		onPoll         func(poll int, cf func(args ...string))
		polls          int
		want           string
	}{
		{"a lane's worker", b1225Start("lane-b1225"), nil, 0, "run lane-b1225 still has a live worker"},
		{"a worker that dies", "exit 3", nil, 0, "the worker did not start (run `code-forge worker"},
		{"a lane's worker after the wait", b1225Start(b1225Other), func(poll int, cf func(args ...string)) {
			if poll == 2 {
				cf("run", "end", "--run", b1225Other)
				cf("run", "start", "--run", "lane-b1225")
			}
		}, 2, "the live worker serves run lane-b1225"},
		{"the time limit", b1225Start(b1225Other), nil, 6, "run " + b1225Other + " still has a live worker"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := b1225Review(t, c.atLaunch, c.onPoll)
			if got.code != 1 || got.polls != c.polls || !strings.Contains(got.stderr, c.want) {
				t.Fatalf("review = %d after %d pauses, want 1 after %d with %q\n%s", got.code, got.polls, c.polls, c.want, got.stderr)
			}
		})
	}
}
