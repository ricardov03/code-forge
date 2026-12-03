package diskguard

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestB1169FakeLowDisk(t *testing.T) {
	original := freeBytes
	t.Cleanup(func() { freeBytes = original })
	calls := 0
	freeBytes = func(string) (uint64, error) {
		calls++
		return 1_000_000_000, nil
	}
	// A missing path ensures the base fails independently of host disk space.
	path := filepath.Join(t.TempDir(), "missing")
	free, err := Free(path)
	if err != nil || free != 1_000_000_000 {
		t.Fatalf("fake Free: bytes=%d err=%v, want 1 GB", free, err)
	}
	r, err := Check(path, 15, nil, time.Time{})
	if err != nil || r.OK || r.FreeGB != 1 || !strings.Contains(r.Refusal(), "only 1.0 GB free") || !strings.Contains(r.Refusal(), "land.min_free_gb (15 GB)") {
		t.Fatalf("fake 1 GB against 15 GB minimum: result=%+v err=%v", r, err)
	}
	before := calls
	r, err = Check(path, 0, nil, time.Time{})
	if err != nil || !r.OK || r.Refusal() != "" || calls != before {
		t.Fatalf("disabled guard: result=%+v err=%v probe calls=%d, want %d", r, err, calls, before)
	}
}
