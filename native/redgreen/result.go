// Package redgreen shares Go proof classification and zero-value API stubs
// between cf-redgreen and code-forge proof red-green.
package redgreen

import (
	"bufio"
	"encoding/json"
	"strings"
)

// Result treats only terminal test failures as assertions. Build errors,
// process failures, missing/skipped tests and panics never supply evidence.
type Result struct {
	Outcomes map[string]string
	Invalid  string
	Output   string `json:"output,omitempty"`
}

func Read(stdout, stderr string, names []string, processError bool) Result {
	r := Result{Outcomes: map[string]string{}}
	var build, panicOutput strings.Builder
	panicking := false
	scanner := bufio.NewScanner(strings.NewReader(stdout))
	scanner.Buffer(make([]byte, 65536), 16<<20)
	for scanner.Scan() {
		var ev struct{ Action, Test, Output string }
		if json.Unmarshal(scanner.Bytes(), &ev) != nil {
			r.Invalid = "compile"
			appendOutput(&build, scanner.Text()+"\n")
			continue
		}
		if ev.Action == "build-output" {
			appendOutput(&build, ev.Output)
		}
		// A test may log a nested fixture's build failure; only package
		// events describe a build failure of the run being classified.
		if ev.Test == "" && (ev.Action == "build-fail" || strings.Contains(ev.Output, "[build failed]") || strings.Contains(ev.Output, "[setup failed]")) {
			r.Invalid = "compile"
		}
		if strings.HasPrefix(ev.Output, "panic:") || strings.HasPrefix(ev.Output, "fatal error:") {
			r.Invalid = "fatal"
			panicking = true
		}
		if panicking {
			appendOutput(&panicOutput, ev.Output)
		}
		if ev.Action == "pass" || ev.Action == "fail" || ev.Action == "skip" {
			r.Outcomes[ev.Test] = ev.Action
		}
	}
	if scanner.Err() != nil || processError {
		r.Invalid = "error"
	}
	if strings.TrimSpace(stderr) != "" && r.Invalid == "" {
		r.Invalid = "compile"
	}
	for _, n := range names {
		if r.Outcomes[n] != "pass" && r.Outcomes[n] != "fail" && r.Invalid == "" {
			r.Invalid = "error"
		}
	}
	if r.Invalid == "fatal" {
		r.Output = panicOutput.String()
	}
	if r.Invalid == "compile" {
		var output strings.Builder
		appendOutput(&output, stderr)
		appendOutput(&output, build.String())
		r.Output = output.String()
	}
	return r
}

// Bound evidence independently of the process capture limit: first 20 lines,
// at most 2 KiB. Decode Go JSON Output fields rather than signing protocol noise.
func appendOutput(out *strings.Builder, text string) {
	remaining := 2048 - out.Len()
	if remaining <= 0 {
		return
	}
	lines := strings.Count(out.String(), "\n")
	for len(text) > 0 && lines < 20 && remaining > 0 {
		line, rest, newline := strings.Cut(text, "\n")
		if newline {
			line += "\n"
		}
		if len(line) > remaining {
			line = line[:remaining]
		}
		out.WriteString(line)
		remaining -= len(line)
		if newline {
			lines++
		}
		text = rest
	}
}

// Verdict is common to both entry points, including the stub pass refusal.
func (r Result) Verdict(names []string, clean, stub bool) (verdict, kind string) {
	if r.Invalid != "" {
		return "RED_INVALID", r.Invalid
	}
	failed := false
	for _, n := range names {
		if stub && r.Outcomes[n] == "pass" {
			return "RED_INVALID", "test passes without the code"
		}
		failed = failed || r.Outcomes[n] == "fail"
	}
	if clean {
		if stub {
			return "RED_INVALID", "test passes without the code"
		}
		return "NOT_RED", "none"
	}
	if failed {
		if stub {
			return "RED", "stub"
		}
		return "RED", "assertion"
	}
	return "RED_INVALID", "error"
}
