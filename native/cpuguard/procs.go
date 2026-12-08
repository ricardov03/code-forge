// Package cpuguard bounds the native process's CPU use without changing child environments.
package cpuguard

import (
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
)

var numCPU = runtime.NumCPU

// Limit returns the effective process cap. An explicitly set GOMAXPROCS is
// owned by the Go runtime; even an empty or invalid value is left untouched.
func Limit(cfg map[string]any) int {
	if _, set := os.LookupEnv("GOMAXPROCS"); set {
		return runtime.GOMAXPROCS(0)
	}
	cores := numCPU()
	r, _ := cfg["runtime"].(map[string]any)
	if n, ok := r["max_procs"].(float64); ok && n >= 1 && !math.IsInf(n, 0) && n == math.Trunc(n) {
		if n >= float64(cores) {
			return cores
		}
		return int(n)
	}
	return max(2, min(4, cores/2))
}

// Apply sets the cap at startup and when a command reads its configuration.
func Apply(cfg map[string]any) {
	if _, set := os.LookupEnv("GOMAXPROCS"); !set {
		runtime.GOMAXPROCS(Limit(cfg))
	}
}

// Background lowers only this process's priority. Failure never stops work.
func Background(log io.Writer) {
	if err := background(); err != nil {
		fmt.Fprintf(log, "cpu guard: background priority: %v\n", err)
	}
}

// Lower reduces CPU priority without Darwin background I/O throttling.
func Lower(log io.Writer) {
	if err := lower(); err != nil {
		fmt.Fprintf(log, "cpu guard: lower priority: %v\n", err)
	}
}
