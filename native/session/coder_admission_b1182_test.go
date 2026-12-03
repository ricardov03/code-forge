package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

// Fake coders must never depend on the host's swap or compressor pressure.
// Admission tests below replace this probe explicitly; no test runs in parallel.
func TestMain(m *testing.M) {
	coderResources = func() testslot.Resources {
		return testslot.Resources{Known: true, Cores: 4, FreeBytes: 8 << 30}
	}
	os.Exit(m.Run())
}

func b1182CaptureStderr(t *testing.T) func() string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "B1182-stderr.txt"))
	if err != nil {
		t.Fatal(err)
	}
	before := os.Stderr
	os.Stderr = f
	t.Cleanup(func() { os.Stderr = before; _ = f.Close() })
	return func() string {
		t.Helper()
		data, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func TestB1182CoderAdmissionProbe(t *testing.T) {
	t.Setenv("CODE_FORGE_TEST_QUEUE", "")
	t.Setenv("CODE_FORGE_TEST_QUEUE_HELD", "")
	before := coderResources
	t.Cleanup(func() { coderResources = before })
	capture := b1182CaptureStderr(t)
	calls := 0
	coderResources = func() testslot.Resources {
		calls++
		return testslot.Resources{FreeBytes: 4096, SwapUsed: 94, SwapTotal: 100}
	}
	for _, role := range []string{"reviewer", "facts", "author"} {
		if err := coderAdmission(Opts{Role: role, TimeoutMs: 1}); err != nil || calls != 0 {
			t.Fatalf("%s consulted coder resources: calls=%d err=%v", role, calls, err)
		}
	}
	if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 1}); !errors.Is(err, context.DeadlineExceeded) || calls == 0 {
		t.Fatalf("coder did not wait on fake pressure: calls=%d err=%v stderr=%s", calls, err, capture())
	}
	coderResources = func() testslot.Resources { return testslot.Resources{} }
	if err := coderAdmission(Opts{Role: "coder", TimeoutMs: 1}); err != nil {
		t.Fatalf("unknown resource counters blocked coder: %v", err)
	}
}

func TestB1182CoderMemoryWaitMessage(t *testing.T) {
	capture := b1182CaptureStderr(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	err := coderMemoryWait(ctx, func() testslot.Resources {
		calls++
		if calls == 2 && !strings.Contains(capture(), "coder admission: waiting for memory") {
			t.Error("memory wait remained silent before its deadline")
		}
		return testslot.Resources{FreeBytes: 4096, SwapUsed: 94, SwapTotal: 100}
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("short probe did not refuse at one-second deadline: %v", err)
	}
	text := capture()
	for _, want := range []string{"coder admission: waiting for memory", "free=4096 bytes", "swap=94/100 bytes", "need swap<=80%", "compressor<=25%", "memory wait stopped after", "context deadline exceeded"} {
		if !strings.Contains(text, want) {
			t.Errorf("memory wait stderr missing %q: %s", want, text)
		}
	}
	limit := regexp.MustCompile(`limit=([^\n;]+)`).FindStringSubmatch(text)
	if len(limit) != 2 {
		t.Fatalf("memory wait omitted its limit: %s", text)
	}
	remaining, parseErr := time.ParseDuration(limit[1])
	if parseErr != nil || remaining < 0 || remaining > time.Second {
		t.Errorf("memory wait limit=%q, want between zero and one second", limit[1])
	}
	if strings.Count(text, "coder admission: waiting for memory") != 1 {
		t.Errorf("memory wait must announce once, got: %s", text)
	}
}
