package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func b1366Script(t *testing.T, f *ciFixture, body string) {
	t.Helper()
	b1345Write(t, filepath.Join(f.repo, "scripts", "ci-local.sh"), "#!/bin/sh\nset -eu\n"+body)
	b1345Git(t, f.repo, "add", "scripts/ci-local.sh")
	b1345Git(t, f.repo, "commit", "-qm", "fixture parallel macOS runner")
	f.sha = b1345Git(t, f.repo, "rev-parse", "HEAD")
}

func TestB1366MacProofRunsShardLanesInParallel(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("local macOS proof runs on macOS")
	}
	for _, procs := range []string{"", "3"} {
		t.Run("GOMAXPROCS="+procs, func(t *testing.T) {
			f := b1345Fixture(t, 1)
			t.Setenv("GOMAXPROCS", procs)
			b1366Script(t, f, `
case "$1" in
shard)
 n=$2
 echo "stdout shard $n procs=$GOMAXPROCS"
 echo "stderr shard $n" >&2
 case "$n" in
 1|2)
  touch "$CI_LOCAL_RECORDS/start$n"
  other=$((3 - n)); tries=0
  until [ -f "$CI_LOCAL_RECORDS/start$other" ]; do
   tries=$((tries + 1)); [ "$tries" -lt 100 ] || { echo 'no overlap'; exit 21; }
   sleep .02
  done ;;
 *) [ -f "$CI_LOCAL_RECORDS/end$((n - 2))" ] ;;
 esac
 touch "$CI_LOCAL_RECORDS/end$n" ;;
check)
 [ "$2" = "$CI_LOCAL_RECORDS" ]
 for n in 1 2 3 4 5; do [ -f "$2/end$n" ]; done
 echo 'macos: listed=10 run=10 skipped=0 seconds=1.000' ;;
esac
`)
			start := time.Now()
			code, out, errs := b799Call(t, "ci", "mac-proof", "--sha", f.sha, "--cwd", f.repo)
			t.Logf("two-lane marker handshake elapsed=%s exit=%d", time.Since(start), code)
			if code != 0 {
				t.Fatalf("shards 1 and 2 must overlap and both lane sequences must finish: exit=%d stdout=%s stderr=%s", code, out, errs)
			}
			if !ciMacProofValid(f.repo, f.sha) {
				t.Fatal("parallel shards did not produce a verifying ordered proof")
			}
			data, err := os.ReadFile(ciMacProofPath(f.repo, f.sha))
			var row map[string]any
			if err != nil || json.Unmarshal(data, &row) != nil || row["check"].(map[string]any)["summary"] != b1345Summary {
				t.Fatalf("proof check summary: data=%s err=%v", data, err)
			}
			wantProcs := procs
			if wantProcs == "" {
				wantProcs = "2"
			}
			logDir := ""
			for n := 1; n <= 5; n++ {
				prefix := fmt.Sprintf("shard %d exit=0 seconds=", n)
				matches := 0
				for _, line := range strings.Split(out, "\n") {
					if !strings.HasPrefix(line, prefix) {
						continue
					}
					matches++
					_, log, ok := strings.Cut(line, " log=")
					if !ok || filepath.Base(log) != fmt.Sprintf("shard%d.log", n) || !strings.HasPrefix(log, filepath.Join(f.repo, ".code-forge", "tmp", "mac-proof")+string(os.PathSeparator)) {
						t.Fatalf("shard %d summary lacks main-checkout log: %s", n, line)
					}
					if logDir != "" && filepath.Dir(log) != logDir {
						t.Fatalf("shard %d has different run log directory: %s", n, log)
					}
					logDir = filepath.Dir(log)
					body, err := os.ReadFile(log)
					if err != nil || string(body) != fmt.Sprintf("stdout shard %d procs=%s\nstderr shard %d\n", n, wantProcs, n) {
						t.Fatalf("shard %d combined log=%q err=%v", n, body, err)
					}
				}
				if matches != 1 {
					t.Fatalf("shard %d summary count=%d; output=%s", n, matches, out)
				}
			}
			check, err := os.ReadFile(filepath.Join(logDir, "check.log"))
			if err != nil || string(check) != b1345Summary+"\n" || !strings.Contains(out, b1345Summary) || strings.Contains(out+errs, "stdout shard") || strings.Contains(out+errs, "stderr shard") {
				t.Fatalf("check log=%q err=%v output=%s stderr=%s", check, err, out, errs)
			}
		})
	}
}

func TestB1366MacProofFailingShardStopsOtherLane(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("local macOS proof runs on macOS")
	}
	f := b1345Fixture(t, 1)
	b1366Script(t, f, `
case "$1 $2" in
'shard 1')
 sleep 6 &
 echo $! > "$HOME/b1366-child"
 wait
 touch "$HOME/b1366-finished" ;;
'shard 2')
 tries=0
 until [ -s "$HOME/b1366-child" ]; do
  tries=$((tries + 1)); [ "$tries" -lt 100 ] || exit 22
  sleep .02
 done
 echo 'shard two failed' >&2
 exit 7 ;;
*) touch "$HOME/b1366-unexpected" ;;
esac
`)
	cleanup := func() {
		data, _ := os.ReadFile(filepath.Join(f.home, "b1366-child"))
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(data))); pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	t.Cleanup(cleanup)
	defer cleanup()
	// An older proof must be invalidated by the failed attempt too.
	b1345Proof(t, f.repo, f.sha)
	start := time.Now()
	code, out, errs := b799Call(t, "ci", "mac-proof", "--sha", f.sha, "--cwd", f.repo)
	t.Logf("failing shard cancellation elapsed=%s exit=%d", time.Since(start), code)
	if _, err := os.Stat(filepath.Join(f.home, "b1366-finished")); !os.IsNotExist(err) {
		t.Error("shard 1 finished its sleeping child before shard 2 ran; want concurrent cancellation")
	}
	data, err := os.ReadFile(filepath.Join(f.home, "b1366-child"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		t.Fatalf("missing other lane's child pid: %q err=%v", data, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && syscall.Kill(pid, 0) == nil {
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Errorf("other lane child %d survived: %v", pid, err)
	}
	_, log, hasLog := strings.Cut(strings.TrimSpace(errs), "log=")
	logBody, logErr := os.ReadFile(log)
	if code == 0 || !strings.Contains(errs, "shard 2") || !hasLog || logErr != nil || !strings.Contains(string(logBody), "shard two failed") {
		t.Errorf("want shard 2 failure and its readable log: exit=%d stdout=%s stderr=%s log=%q err=%v", code, out, errs, logBody, logErr)
	}
	if _, err := os.Stat(ciMacProofPath(f.repo, f.sha)); !os.IsNotExist(err) {
		t.Errorf("failed attempt left a proof: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, "b1366-unexpected")); !os.IsNotExist(err) {
		t.Errorf("failure started a later shard or check: %v", err)
	}
}
