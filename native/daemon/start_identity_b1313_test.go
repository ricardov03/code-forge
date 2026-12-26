package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

// TestB1313LiveAcrossTimeZones: the daemon sees a silent worker as live after
// the time zone changed, from its start token and from the local text of an
// older version, and a reused pid as gone.
func TestB1313LiveAcrossTimeZones(t *testing.T) {
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	pid := child.Process.Pid
	ps := exec.Command("/bin/ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	ps.Env = append(os.Environ(), "LC_ALL=C", "LANG=C", "TZ=America/Santo_Domingo")
	out, err := ps.Output()
	if err != nil {
		t.Fatal(err)
	}
	const layout = "Mon Jan 2 15:04:05 2006"
	local := strings.Join(strings.Fields(string(out)), " ")
	at, err := time.Parse(layout, local)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := testslot.ProcessStart(pid)
	if token == "" {
		t.Fatal("no start token for a live child")
	}
	s := &server{run: "r-test"}
	s.queue.Dir = t.TempDir()
	stale := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	for _, zone := range []string{"America/Santo_Domingo", "Asia/Tokyo", "Asia/Kolkata"} {
		t.Setenv("TZ", zone)
		for _, tc := range []struct {
			name, start, token string
			live               bool
		}{
			{"new record", local, token, true},
			{"old record", local, "", true},
			{"reused pid", at.Add(7 * time.Minute).Format(layout), "", false},
		} {
			writeObject(t, filepath.Join(s.queue.Dir, "worker.json"), object{"pid": pid, "run": s.run, "start_time": tc.start, "start_token": tc.token, "heartbeat_at": stale})
			s.psProcesses = 0
			if live := s.workerLive(); live != tc.live {
				t.Errorf("TZ=%s, %s: live = %v, want %v", zone, tc.name, live, tc.live)
			}
			if tc.token != "" && s.psProcesses != 0 {
				t.Errorf("TZ=%s, %s: the token alone must decide, but ps ran", zone, tc.name)
			}
		}
	}
}
