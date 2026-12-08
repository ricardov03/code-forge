package cpuguard

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

func TestB1277ProcsFloor(t *testing.T) {
	t.Setenv("GOMAXPROCS", "")
	os.Unsetenv("GOMAXPROCS")
	old := numCPU
	defer func() { numCPU = old }()
	for _, c := range []struct{ cores, want int }{{1, 2}, {2, 2}, {3, 2}, {4, 2}, {10, 4}, {16, 4}} {
		t.Run(fmt.Sprint(c.cores), func(t *testing.T) {
			numCPU = func() int { return c.cores }
			if got := Limit(nil); got != c.want {
				t.Errorf("%d cores: cap=%d want %d", c.cores, got, c.want)
			}
			cfg := map[string]any{"runtime": map[string]any{"max_procs": float64(1)}}
			if got := Limit(cfg); got != 1 {
				t.Errorf("explicit max_procs 1: cap=%d", got)
			}
			cfg["runtime"].(map[string]any)["max_procs"] = float64(999)
			if got := Limit(cfg); got != c.cores {
				t.Errorf("explicit cap 999: got=%d want cores=%d", got, c.cores)
			}
		})
	}
	previous := runtime.GOMAXPROCS(3)
	defer runtime.GOMAXPROCS(previous)
	for _, value := range []string{"3", "", "invalid"} {
		t.Setenv("GOMAXPROCS", value)
		if got := Limit(map[string]any{"runtime": map[string]any{"max_procs": float64(1)}}); got != 3 {
			t.Errorf("env %q: cap=%d want 3", value, got)
		}
	}
}
