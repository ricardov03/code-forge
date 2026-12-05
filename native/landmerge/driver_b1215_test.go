package landmerge

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// B1215: a driver that answers its run probe slower than 2 s (as a working
// binary does under full-suite machine load) still counts as running, and a
// driver that never answers still fails the probe at the limit.
func TestB1215UnionDriverProbeLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name, "code-forge")
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	slow := write("slow", "#!/bin/sh\nsleep 2.5\nexit 0\n")
	if !unionDriverRuns(slow) {
		t.Fatalf("a working driver that answered in 2.5 s was judged broken (limit %s)", unionDriverProbeLimit)
	}

	hung := write("hung", "#!/bin/sh\nexec sleep 600\n")
	old := unionDriverProbeLimit
	unionDriverProbeLimit = 300 * time.Millisecond
	t.Cleanup(func() { unionDriverProbeLimit = old })
	start := time.Now()
	if unionDriverRuns(hung) {
		t.Fatal("a driver that never answers was judged running")
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Fatalf("hung driver probe took %s; the limit did not stop it", took)
	}
}
