package testexec

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// b1195Recorder records the errors a helper reports, so a test can check a
// timeout failure without failing itself.
type b1195Recorder struct {
	testing.TB
	mu   sync.Mutex
	errs []string
}

func (r *b1195Recorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func (r *b1195Recorder) errors() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.errs...)
}

func b1195NeedSh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
}

func TestB1195StuckChildFailsWithinTimeout(t *testing.T) {
	b1195NeedSh(t)
	rec := &b1195Recorder{TB: t}
	cmd := CommandTimeout(rec, 300*time.Millisecond, "sh", "-c", "sleep 600")
	start := time.Now()
	out, err := cmd.CombinedOutput()
	took := time.Since(start)
	if err == nil {
		t.Fatalf("a child that never exits returned no error; output %q", out)
	}
	if took > 5*time.Second {
		t.Fatalf("stuck child took %s, want under 5s", took)
	}
	errs := rec.errors()
	if len(errs) != 1 {
		t.Fatalf("errors = %q, want one timeout error", errs)
	}
	for _, want := range []string{t.Name(), "timed out after 300ms", "sh -c sleep 600"} {
		if !strings.Contains(errs[0], want) {
			t.Fatalf("timeout error %q does not name %q", errs[0], want)
		}
	}
}

// A grandchild that keeps the output pipe open must not hang Wait after the
// direct child is killed (the B799 hang was a goroutine stuck on a pipe).
func TestB1195GrandchildHoldingPipeCannotHang(t *testing.T) {
	b1195NeedSh(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Cleanup(func() {
		data, err := os.ReadFile(pidFile)
		if err != nil {
			return
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	})
	rec := &b1195Recorder{TB: t}
	cmd := CommandTimeout(rec, 300*time.Millisecond, "sh", "-c", `sleep 600 & echo $! > "$1"; wait`, "sh", pidFile)
	start := time.Now()
	_, err := cmd.CombinedOutput()
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("child with a pipe-holding grandchild took %s, want under 5s", took)
	}
	if err == nil {
		t.Fatal("killed child returned no error")
	}
	if errs := rec.errors(); len(errs) != 1 || !strings.Contains(errs[0], "timed out") {
		t.Fatalf("errors = %q, want one timeout error", errs)
	}
}

func TestB1195FastChildPassesClean(t *testing.T) {
	b1195NeedSh(t)
	var rec *b1195Recorder
	t.Run("child", func(t *testing.T) {
		rec = &b1195Recorder{TB: t}
		out, err := Command(rec, "sh", "-c", "echo ok").CombinedOutput()
		if err != nil || string(out) != "ok\n" {
			t.Fatalf("out %q err %v", out, err)
		}
	})
	// The context is released at test end without a timeout error.
	if errs := rec.errors(); len(errs) != 0 {
		t.Fatalf("errors = %q, want none", errs)
	}
}
