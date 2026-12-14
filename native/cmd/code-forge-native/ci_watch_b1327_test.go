package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestB1327CIWatchSleepsOnlyTheTimeLeft(t *testing.T) {
	for _, tc := range []struct {
		timeout string
		waits   []time.Duration
	}{
		{"1s", []time.Duration{time.Second}},
		{"45s", []time.Duration{30 * time.Second, 15 * time.Second}},
	} {
		t.Run(tc.timeout, func(t *testing.T) {
			f := newCIFixture(t, []string{`[{"databaseId":77,"status":"in_progress","conclusion":"","name":"CI"}]`}, "")
			ciPollInterval = 30 * time.Second
			start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
			slept := fakeCIClock(start)
			if code := f.watch("--timeout", tc.timeout); code != 3 {
				t.Fatalf("exit=%d, want 3; stdout=%q stderr=%q", code, f.stdout, f.stderr)
			}
			timeout, _ := time.ParseDuration(tc.timeout)
			elapsed := ciNow().Sub(start)
			t.Logf("timeout=%s sleeps=%v elapsed=%s", tc.timeout, *slept, elapsed)
			if elapsed != timeout {
				t.Errorf("elapsed=%s, want exactly %s", elapsed, timeout)
			}
			if len(*slept) != len(tc.waits) {
				t.Fatalf("sleeps=%v, want %v", *slept, tc.waits)
			}
			for i, d := range *slept {
				if d <= 0 || d != tc.waits[i] {
					t.Errorf("sleep[%d]=%s, want positive %s", i, d, tc.waits[i])
				}
			}
			if want := "ci watch: CI still running for " + f.sha + " after " + timeout.String() + "\n"; f.stdout != want {
				t.Errorf("stdout=%q, want %q", f.stdout, want)
			}
			calls, err := os.ReadFile(filepath.Join(f.home, "gh-calls"))
			if err != nil {
				t.Fatal(err)
			}
			wantCall := "run list --commit " + f.sha + " --json databaseId,status,conclusion,name\n"
			if want := strings.Repeat(wantCall, len(tc.waits)+1); string(calls) != want {
				t.Errorf("gh calls=%q, want exactly initial poll plus %d checks: %q", calls, len(tc.waits), want)
			}
		})
	}
}

func TestB1327CIWatchLastCheckSeesGreen(t *testing.T) {
	f := newCIFixture(t, []string{`[{"databaseId":77,"status":"in_progress","conclusion":"","name":"CI"}]`}, "")
	ciPollInterval = 30 * time.Second
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	slept := fakeCIClock(start)
	advance := ciSleep
	ciSleep = func(d time.Duration) {
		advance(d)
		if ciNow().Equal(start.Add(45 * time.Second)) {
			f.write("runs-1", `[{"databaseId":77,"status":"completed","conclusion":"success","name":"CI"}]`)
		}
	}
	if code := f.watch("--timeout", "45s"); code != 0 {
		t.Fatalf("exit=%d, want 0 for CI green at deadline; sleeps=%v stdout=%q stderr=%q", code, *slept, f.stdout, f.stderr)
	}
	t.Logf("sleeps=%v elapsed=%s", *slept, ciNow().Sub(start))
	if len(*slept) != 2 || (*slept)[0] != 30*time.Second || (*slept)[1] != 15*time.Second || ciNow().Sub(start) != 45*time.Second {
		t.Errorf("sleeps=%v elapsed=%s, want [30s 15s] and 45s", *slept, ciNow().Sub(start))
	}
	if want := "ci watch: CI passed for " + f.sha + " (1 runs)\n"; f.stdout != want {
		t.Errorf("stdout=%q, want %q", f.stdout, want)
	}
	calls, err := os.ReadFile(filepath.Join(f.home, "gh-calls"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("run list --commit "+f.sha+" --json databaseId,status,conclusion,name\n", 3); string(calls) != want {
		t.Errorf("gh calls=%q, want exactly three polls: %q", calls, want)
	}
}
