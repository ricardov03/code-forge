package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/ledger"
)

// proofChildFault is the fault of `--flake N --child-fault <command>=<fault>`
// (B1391): what a busy machine does to a helper command, made on purpose. A
// stand-in for the command comes first in PATH of each test run, the same for
// the old and the new side. It does not depend on the speed of the machine.
type proofChildFault struct {
	command, fault, real string
	dir                  string // holds one folder per run
	runs                 int
	redStarts            int // lowest number of starts in a counted old failure
	greenStarts          int // lowest number of starts in a counted new pass
}

var proofFaultCommand = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)

// proofParseChildFault reads the flag; a non-empty string is the refusal.
func proofParseChildFault(value string) (*proofChildFault, string) {
	command, fault, _ := strings.Cut(value, "=")
	if !proofFaultCommand.MatchString(command) || !gatecheck.ChildFault(value) {
		return nil, "--child-fault needs <command>=fail or <command>=<delay> with a delay from 100ms to 5s"
	}
	if command == "go" {
		return nil, "--child-fault cannot be go: the proof itself runs go"
	}
	real, err := exec.LookPath(command)
	if err == nil {
		real, err = filepath.Abs(real)
	}
	if err != nil {
		return nil, "--child-fault: the command " + command + " is not in PATH"
	}
	return &proofChildFault{command: command, fault: fault, real: real}, ""
}

func (c *proofChildFault) fields() ledger.Object {
	if c == nil {
		return nil
	}
	return ledger.Object{{Key: "child_fault", Value: c.command + "=" + c.fault}, {Key: "fault_starts_red", Value: c.redStarts}, {Key: "fault_starts_green", Value: c.greenStarts}}
}

// env is the environment of one test run with a fresh stand-in, and a function
// that says how often the run started the command (at most the limit).
func (c *proofChildFault) env(base map[string]string) (map[string]string, func() int, error) {
	c.runs++
	run := filepath.Join(c.dir, strconv.Itoa(c.runs))
	bin, starts := filepath.Join(run, "bin"), filepath.Join(run, "starts")
	for _, dir := range []string{bin, starts} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
	}
	// "fail": the 1st, 3rd, 5th ... start gives no answer, so one retry works.
	act := `[ $((n % 2)) -eq 0 ] || exit 71`
	if c.fault != "fail" {
		delay, err := time.ParseDuration(c.fault)
		if err != nil {
			return nil, nil, err
		}
		act = fmt.Sprintf("/bin/sleep %.3f", delay.Seconds())
	}
	// mkdir gives each start its own number, also when two start at once. A
	// start past the limit, or after the proof removed the folder, is normal.
	script := fmt.Sprintf(`#!/bin/sh
starts=%s
real=%s
n=1
[ ! -d "$starts/%[3]d" ] || n=%[4]d
while [ "$n" -le %[3]d ] && [ -d "$starts" ]; do
 if /bin/mkdir "$starts/$n" 2>/dev/null; then
  %[5]s
  break
 fi
 n=$((n + 1))
done
exec "$real" "$@"
`, hookQuote(starts), hookQuote(c.real), gatecheck.ChildFaultLimit, gatecheck.ChildFaultLimit+1, act)
	if err := os.WriteFile(filepath.Join(bin, c.command), []byte(script), 0o700); err != nil {
		return nil, nil, err
	}
	env := maps.Clone(base)
	env["PATH"] = bin + string(os.PathListSeparator) + base["PATH"]
	return env, func() int {
		entries, _ := os.ReadDir(starts)
		return len(entries)
	}, nil
}

// lowest keeps the smallest number of starts of a side's counted runs.
// A run with no start is never counted (see proofFlake.red and green), so it
// does not come here: 0 always means that the side has no counted run yet.
func (c *proofChildFault) lowest(red bool, starts int) {
	if c == nil {
		return
	}
	side := &c.greenStarts
	if red {
		side = &c.redStarts
	}
	if *side == 0 || starts < *side {
		*side = starts
	}
}
