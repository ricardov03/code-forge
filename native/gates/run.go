package gates

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/ricardov03/code-forge/native/childreg"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gosafe"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/procguard"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
)

func merge(o *ledger.Object, more ledger.Object) {
	for _, f := range more {
		o.Set(f.Key, f.Value)
	}
}
func Masks(p Plan) []string {
	out := []string{}
	for _, name := range Order {
		if c := p.Commands[name]; c != nil {
			keys := []string{}
			for k := range c.Env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := c.Env[k]
				if len(utf16.Encode([]rune(v))) >= 8 {
					out = append(out, v)
				}
			}
		}
	}
	for _, c := range p.Custom {
		for _, v := range c.Command.Env {
			if len(utf16.Encode([]rune(v))) >= 8 {
				out = append(out, v)
			}
		}
	}
	return out
}
func Mask(s string, secrets []string) string {
	type span struct{ a, b int }
	ranges := []span{}
	for _, v := range secrets {
		for start := 0; start < len(s); {
			i := strings.Index(s[start:], v)
			if i < 0 {
				break
			}
			i += start
			ranges = append(ranges, span{i, i + len(v)})
			start = i + 1
		}
	}
	if len(ranges) == 0 {
		return s
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].a < ranges[j].a })
	out := ""
	cursor := 0
	a, b := ranges[0].a, ranges[0].b
	for _, r := range ranges[1:] {
		if r.a <= b {
			if r.b > b {
				b = r.b
			}
			continue
		}
		out += s[cursor:a] + "[REDACTED]"
		cursor = b
		a, b = r.a, r.b
	}
	return out + s[cursor:a] + "[REDACTED]" + s[b:]
}
func Redact(v any, secrets []string) any {
	switch v := v.(type) {
	case string:
		return Mask(v, secrets)
	case ledger.Object:
		o := ledger.Object{}
		for _, f := range v {
			k := Mask(f.Key, secrets)
			candidate := k
			for n := 2; hasKey(o, candidate); n++ {
				candidate = k + "#" + strconv.Itoa(n)
			}
			o.Set(candidate, Redact(f.Value, secrets))
		}
		return o
	case []any:
		a := []any{}
		for _, e := range v {
			a = append(a, Redact(e, secrets))
		}
		return a
	case []string:
		a := []string{}
		for _, s := range v {
			a = append(a, Mask(s, secrets))
		}
		return a
	}
	return v
}
func hasKey(o ledger.Object, k string) bool {
	for _, f := range o {
		if f.Key == k {
			return true
		}
	}
	return false
}

type planned struct {
	name   string
	c      *Command
	argv   []string
	scope  ledger.Object
	reason string
	// batches are a detected formatter's argv batches (B450).
	batches [][]string
}

func Scoped(p Plan) bool {
	for _, c := range p.Commands {
		if c != nil && (Has(c.Argv, "{test_files}") || Has(c.Argv, "{changed_files}")) {
			return true
		}
	}
	return false
}
func prepare(p Plan, s Scope) ([]planned, error) {
	out := []planned{}
	for _, name := range Order {
		c := p.Commands[name]
		item := planned{name: name, c: c}
		if c == nil || (p.Restricted && !Has(p.Names, name)) {
			if c != nil {
				item.reason = "not in gates.kinds." + p.Kind
			}
			item.c = nil
			out = append(out, item)
			continue
		}
		if c.Argv[0] == "{changed_files}" {
			return nil, fmt.Errorf("gates.%s: '{changed_files}' cannot be the command (argv[0])", name)
		}
		scoped := Has(c.Argv, "{test_files}") || Has(c.Argv, "{changed_files}")
		files := s.Files
		if s.Kind == "full" {
			files = []string{}
		}
		for _, f := range files {
			if strings.HasPrefix(f, "-") {
				return nil, fmt.Errorf("expandArgv: test path %q starts with \"-\"", f)
			}
		}
		runner := RunnerFiles(c.Argv, files)
		// Empty placeholders must not turn a scoped command into its full
		// invocation. Use only the already-resolved inputs, after filtering.
		if scoped && s.Kind != "full" &&
			(!Has(c.Argv, "{test_files}") || len(runner) == 0) &&
			(!Has(c.Argv, "{changed_files}") || len(s.Changed) == 0) {
			cs := s
			cs.Files = runner
			item.c, item.reason, item.scope = nil, "no_tests_selected", cs.Fields(true)
			out = append(out, item)
			continue
		}
		item.argv = []string{}
		for _, a := range c.Argv {
			switch a {
			case "{test_files}":
				item.argv = append(item.argv, runner...)
			case "{changed_files}":
				// B1387: a full scope keeps the changed files it carries (the
				// block delta of a plain run); with none the item is dropped
				// and the gate runs at full scope.
				for _, f := range s.Changed {
					if !SafeFile(f) {
						return nil, fmt.Errorf("expandArgv: unsafe changed path")
					}
				}
				item.argv = append(item.argv, s.Changed...)
			default:
				item.argv = append(item.argv, a)
			}
		}
		if len(item.argv) == 0 {
			quoted := []string{}
			for _, a := range c.Argv {
				quoted = append(quoted, "'"+a+"'")
			}
			return nil, fmt.Errorf("gates.%s: the argv is empty once %s is dropped for the full suite — put the test command before it", name, strings.Join(quoted, " and "))
		}
		if scoped {
			cs := s
			if s.Kind != "full" && Has(c.Argv, "{test_files}") {
				cs.Files = runner
			}
			item.scope = cs.Fields(true)
		}
		out = append(out, item)
	}
	return out, nil
}

// boundedBuffer enforces exec's independent 10 MiB stream limits.
type boundedBuffer struct {
	sync.Mutex
	b    bytes.Buffer
	kill func()
	over bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	n := len(p)
	room := 10*1024*1024 - b.b.Len()
	if n > room {
		b.b.Write(p[:room])
		b.over = true
		b.kill()
	} else {
		b.b.Write(p)
	}
	return n, nil
}
func (b *boundedBuffer) text() string {
	b.Lock()
	defer b.Unlock()
	return strings.ToValidUTF8(b.b.String(), "�")
}
func num(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
func trim(s string) string {
	return strings.TrimRight(s, "\t\n\v\f\r \u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000\ufeff")
}

var prompt = regexp.MustCompile(`(?i)(\?|\(y(/n)?\)|\[y/n\]|yes/no)\s*$`)

func tails(stdout, stderr string) string {
	out := []string{}
	for i, s := range []string{stdout, stderr} {
		s = trim(s)
		if s == "" {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
		if len(lines) > 10 {
			lines = lines[len(lines)-10:]
		}
		name := "stdout"
		if i == 1 {
			name = "stderr"
		}
		out = append(out, name+" tail:\n"+strings.Join(lines, "\n"))
	}
	return strings.Join(out, "\n")
}

// Run executes every built-in gate independently, reaping the process group on
// deadline and cancellation. No shell interprets configured argv.
func Run(ctx context.Context, p Plan, cwd, run string, timeout float64, s Scope) ([]any, bool, error) {
	if p.Light != nil {
		s = Scope{Kind: "related", Files: p.Light}
	}
	planned, e := prepare(p, s)
	if e != nil {
		return nil, false, e
	}
	// B450: a detected formatter checks the supported Git files, in batches.
	for i, item := range planned {
		if item.name != "format" || item.c == nil || item.c.Formatter == "" {
			continue
		}
		files, err := formatFiles(cwd, item.c.Formatter, s)
		if err != nil {
			return nil, false, err
		}
		if len(files) == 0 {
			planned[i].c, planned[i].reason = nil, "no_changes"
			continue
		}
		batches, err := formatBatches(item.argv, files, FormatArgvBudgetBytes)
		if err != nil {
			return nil, false, err
		}
		planned[i].batches = batches
		planned[i].argv = append(append([]string{}, item.argv...), files...)
	}
	// B418: lint, types and format run before the test gate, so a cheap red
	// gate stops a long suite from starting. Results keep the Order layout.
	slots := make([]any, len(planned))
	sequence := []int{}
	for i, item := range planned {
		if item.name != "test" {
			sequence = append(sequence, i)
		}
	}
	for i, item := range planned {
		if item.name == "test" {
			sequence = append(sequence, i)
		}
	}
	all := true
	redPre := []string{}
	for _, index := range sequence {
		item := planned[index]
		if ctx.Err() != nil {
			break
		}
		r := ledger.Object{{Key: "gate", Value: item.name}, {Key: "duration_ms", Value: 0}, {Key: "argv", Value: nil}, {Key: "skipped", Value: true}, {Key: "ok", Value: true}, {Key: "code", Value: nil}, {Key: "stdout", Value: ""}, {Key: "stderr", Value: ""}}
		if item.c == nil {
			merge(&r, item.scope)
			if item.reason != "" {
				r.Set("reason", item.reason)
			}
			if item.reason == "no_tests_selected" {
				message := "no tests selected for " + item.name + ": skipped"
				r.Set("message", message)
				r.Set("stdout", message+"\n")
			}
			slots[index] = r
			continue
		}
		c := item.c
		if item.name == "test" && p.ReuseTest {
			r = ledger.Object{{Key: "gate", Value: item.name}, {Key: "duration_ms", Value: int64(0)}, {Key: "argv", Value: item.argv}, {Key: "skipped", Value: false}, {Key: "ok", Value: true}, {Key: "code", Value: 0}, {Key: "stdout", Value: ""}, {Key: "stderr", Value: ""}, {Key: "scope", Value: "full"}, {Key: "reused", Value: true}, {Key: "reuse_reason", Value: p.ReuseReason}}
			if reason := item.scope.Get("reason"); reason != nil {
				r.Set("reason", reason)
			}
			slots[index] = r
			continue
		}
		if item.name == "test" && len(redPre) > 0 {
			r = ledger.Object{{Key: "gate", Value: item.name}, {Key: "duration_ms", Value: int64(0)}, {Key: "argv", Value: item.argv}, {Key: "skipped", Value: true}, {Key: "ok", Value: false}, {Key: "code", Value: nil}, {Key: "stdout", Value: ""}, {Key: "stderr", Value: ""}}
			r.Set("reason", "pre_gate_failed")
			r.Set("pre_gates_failed", redPre)
			r.Set("message", "test gate skipped: "+strings.Join(redPre, ", ")+" failed first")
			slots[index] = r
			all = false
			continue
		}
		commandEnv := p.CommandEnv(c.Env)
		if item.name == "test" && goTestCommand(item.argv) {
			vars := map[string]string{}
			for _, kv := range os.Environ() {
				k, v, _ := strings.Cut(kv, "=")
				vars[k] = v
			}
			for k, v := range commandEnv {
				vars[k] = v
			}
			env := []string{}
			for k, v := range vars {
				env = append(env, k+"="+v)
			}
			clean, cleanup, err := CleanTestEnv(env)
			if err != nil {
				return nil, false, err
			}
			defer cleanup()
			copy := *c
			copy.Env = map[string]string{}
			for _, kv := range clean {
				k, v, _ := strings.Cut(kv, "=")
				copy.Env[k] = v
			}
			c = &copy
			commandEnv = copy.Env
		}
		r = ledger.Object{{Key: "gate", Value: item.name}, {Key: "duration_ms", Value: int64(0)}, {Key: "argv", Value: item.argv}, {Key: "skipped", Value: false}}
		merge(&r, item.scope)
		started := time.Now()
		var outcome ledger.Object
		if item.batches != nil {
			outcome = runBatches(ctx, item.batches, c, commandEnv, cwd, run, timeout)
		} else {
			outcome = execute(ctx, item.argv, commandEnv, cwd, run, timeout, c.FailOnStdout)
		}
		merge(&r, outcome)
		if item.name == "test" && p.ReuseReason != "" {
			r.Set("reuse_reason", p.ReuseReason)
		}
		if len(item.c.Env) > 0 {
			keys := []string{}
			for k := range item.c.Env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			r.Set("env_keys", keys)
		}
		if item.name == "test" && r.Get("ok") != true && r.Get("code") != nil && outcome.Get("reason") == nil && p.Rerun && ctx.Err() == nil {
			failedCode := r.Get("code")
			files := failedTestFiles(fmt.Sprint(r.Get("stdout"))+"\n"+fmt.Sprint(r.Get("stderr")), cwd)
			reruns := [][]string{}
			for _, f := range files {
				a := failedFileArgv(c.Argv, f)
				if a == nil {
					reruns = nil
					break
				}
				reruns = append(reruns, a)
			}
			recovered := len(reruns) > 0
			for _, a := range reruns {
				if ctx.Err() != nil {
					recovered = false
					break
				}
				if execute(ctx, a, commandEnv, cwd, run, timeout, c.FailOnStdout).Get("ok") != true {
					recovered = false
				}
			}
			if recovered && ctx.Err() == nil {
				r.Set("ok", true)
				r.Set("code", 0)
				r.Set("flaky", files)
			}
			// B798: a go test gate reruns its failed test names instead.
			if r.Get("ok") != true && ctx.Err() == nil {
				output := fmt.Sprint(r.Get("stdout")) + "\n" + fmt.Sprint(r.Get("stderr"))
				names, pkgs := goFailedTests(output, GoFlakyMax)
				if a := goRerunCommand(item.argv, output, names, pkgs); names != nil && a != nil {
					load := FlakyLoad()
					if execute(ctx, a, goRerunEnv(commandEnv, load), cwd, run, timeout, c.FailOnStdout).Get("ok") == true && ctx.Err() == nil {
						tests := []any{}
						for _, name := range names {
							tests = append(tests, ledger.Object{{Key: "test", Value: name}, {Key: "packages", Value: pkgs}})
						}
						r.Set("ok", true)
						r.Set("code", 0)
						r.Set("flaky", names)
						r.Set("flaky_tests", tests)
						r.Set("flaky_load", math.Round(load*100)/100)
						r.Set("flaky_rerun", a)
					}
				}
			}
			// B1211: the block's own changed tests may not pass on a rerun.
			flakyOwnRed(&r, cwd, p.OwnBase, failedCode)
		}
		if item.name == "test" && r.Get("ok") == true && p.Repeat != nil && ctx.Err() == nil {
			skip := func(message string) {
				if p.Repeat.OnSkip != nil {
					p.Repeat.OnSkip(message)
				}
			}
			full := item.scope.Get("scope") == "full" && item.scope.Get("reason") == "runner-filter"
			if !Has(c.Argv, "{test_files}") {
				skip("repeat_new_tests: skipped (gates.test has no {test_files})")
			} else if full {
				skip("repeat_new_tests: skipped (no changed tests for this runner)")
			} else {
				changed, err := RepeatFiles(cwd, p.Repeat)
				if err != nil {
					return nil, false, err
				}
				if p.Light != nil {
					selected := []string{}
					for _, f := range changed {
						if Has(p.Light, f) {
							selected = append(selected, f)
						}
					}
					changed = selected
				}
				files := RunnerFiles(c.Argv, changed)
				if len(changed) > 0 && len(files) == 0 {
					skip("repeat_new_tests: skipped (no changed tests for this runner)")
				}
				if len(files) > 0 {
					repeats := ledger.Object{{Key: "n", Value: p.Repeat.N}, {Key: "files", Value: files}, {Key: "failed", Value: false}}
					r.Set("repeats", repeats)
					plan, e := prepare(Plan{Commands: map[string]*Command{"test": c}}, Scope{Kind: "related", Files: files})
					if e != nil {
						return nil, false, e
					}
					a := plan[0].argv
					for i := 0; i < p.Repeat.N && ctx.Err() == nil; i++ {
						repeated := execute(ctx, a, commandEnv, cwd, run, timeout, c.FailOnStdout)
						if repeated.Get("ok") != true && repeats.Get("failed") != true {
							repeats.Set("failed", true)
							r.Set("reason", "flaky-test")
							r.Set("argv", a)
							merge(&r, repeated)
						}
					}
					r.Set("repeats", repeats)
				}
			}
		}
		r.Set("duration_ms", int64(math.Round(float64(time.Since(started))/float64(time.Millisecond))))
		slots[index] = r
		if r.Get("ok") != true {
			all = false
			if item.name != "test" {
				redPre = append(redPre, item.name)
			}
		}
	}
	results := []any{}
	for _, r := range slots {
		if r != nil {
			results = append(results, r)
		}
	}
	for _, custom := range p.Custom {
		if ctx.Err() != nil {
			break
		}
		c := custom.Command
		if p.Restricted && !Has(p.Names, custom.Name) && !custom.Hard {
			results = append(results, ledger.Object{{Key: "gate", Value: custom.Name}, {Key: "duration_ms", Value: 0}, {Key: "custom", Value: true}, {Key: "argv", Value: nil}, {Key: "skipped", Value: true}, {Key: "ok", Value: true}, {Key: "code", Value: nil}, {Key: "stdout", Value: ""}, {Key: "stderr", Value: ""}, {Key: "reason", Value: "not in gates.kinds." + p.Kind}, {Key: "evidence", Value: []any{}}})
			continue
		}
		started := time.Now()
		outcome := execute(ctx, c.Argv, p.CommandEnv(c.Env), cwd, run, timeout, false)
		evidence, e := collectEvidence(cwd, custom.Evidence)
		if e != nil {
			return nil, false, e
		}
		r := ledger.Object{{Key: "gate", Value: custom.Name}, {Key: "custom", Value: true}, {Key: "argv", Value: c.Argv}, {Key: "skipped", Value: false}, {Key: "duration_ms", Value: int64(math.Round(float64(time.Since(started)) / float64(time.Millisecond)))}}
		merge(&r, outcome)
		if len(c.Env) > 0 {
			keys := []string{}
			for k := range c.Env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			r.Set("env_keys", keys)
		}
		merge(&r, evidence)
		results = append(results, r)
		if r.Get("ok") != true {
			all = false
		}
	}
	return results, all && ctx.Err() == nil, nil
}

// gateNice is the CPU priority (nice value) of every gate child.
const gateNice = 10

// gateNiceExecEnv tells a copy of this binary to act as the gate trampoline:
// set its own nice to gateNice, then exec the program named by the value.
// Setting the nice of a started child from the parent is not reliable: on
// macOS a setpriority that lands while the child's exec is still finishing
// returns success and is then lost, leaving the gate at nice 0 for its whole
// life (B420). The trampoline sets the value on itself before exec, so the
// gate's own code always starts at gateNice and every fork inherits it.
const gateNiceExecEnv = "CODE_FORGE_GATE_NICE_EXEC"

// afterGateStart runs in the parent once the gate child runs its own program.
// It is a test seam: a slow parent step here must not change the child's nice.
var afterGateStart = func(pid int) {}

func init() {
	if program, ok := os.LookupEnv(gateNiceExecEnv); ok {
		niceExec(program)
	}
}

// niceExec is the trampoline body. It never returns: it execs program with
// this process's argv (argv[0] included) and environment minus the marker,
// or writes the exec errno (4 bytes) to fd 3 and exits 127.
func niceExec(program string) {
	runtime.LockOSThread() // Linux keeps nice per thread; exec from this one
	// Raising one's own nice is always allowed. A parent already above
	// gateNice keeps its higher value: lowering fails and is ignored.
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, gateNice)
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, gateNiceExecEnv+"=") {
			env = append(env, kv)
		}
	}
	resetIgnoredSignals()
	syscall.CloseOnExec(3)
	// Unblock every signal, as libuv does in Node's spawn child: the
	// engine's own mask (a parent that blocked signals) must not reach the
	// gate (B721). A failure keeps the inherited mask, as before.
	_ = sigClearMask()
	err := syscall.Exec(program, os.Args, env)
	errno, ok := err.(syscall.Errno)
	if !ok {
		errno = syscall.EINVAL
	}
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(errno))
	_, _ = syscall.Write(3, b[:])
	os.Exit(127)
}

// resetIgnoredSignals gives the gate program the default action for every
// signal this trampoline inherited as ignored, as Node's spawn does (libuv
// resets signals 1-31 to SIG_DFL in the child). The Go runtime keeps an
// inherited SIG_IGN for SIGHUP and SIGINT, and exec keeps an ignored signal
// ignored, so a gates run started under nohup (SIGHUP ignored) or as a
// background job of a script (SIGINT ignored) gave its gate a shell that
// survived `kill -HUP $$` and exited 0 (B719). Catching the signal here
// replaces SIG_IGN with a handler, and exec turns every caught signal back
// to SIG_DFL. A signal caught before exec is dropped, as it would have been
// while ignored.
//
// signal.Ignored does not see an inherited SIG_IGN for the signals the Go
// runtime leaves alone at start (SIGTSTP, SIGTTIN, SIGTTOU), so a job-control
// shell's background job gave its gate those three ignored; the action is
// also read from the kernel (B721).
func resetIgnoredSignals() {
	caught := make(chan os.Signal, 1)
	for n := 1; n < 32; n++ {
		sig := syscall.Signal(n)
		if sig != syscall.SIGKILL && sig != syscall.SIGSTOP && (signal.Ignored(sig) || sigInheritedIgnored(n)) {
			signal.Notify(caught, sig)
		}
	}
}

// startAtNice starts cmd so that its program begins at gateNice. Through the
// trampoline, Start returns once the trampoline runs; the status pipe then
// reports an exec error (returned like a Start error, with the trampoline
// reaped) or closes on a successful exec. Without our own executable path it
// falls back to a post-start setpriority on the child's process group.
func startAtNice(cmd *exec.Cmd, program string) error {
	self, selfErr := os.Executable()
	if cmd.Err != nil || selfErr != nil {
		if e := cmd.Start(); e != nil {
			return e
		}
		_ = syscall.Setpriority(syscall.PRIO_PGRP, cmd.Process.Pid, gateNice)
		return nil
	}
	statusRead, statusWrite, err := os.Pipe()
	if err != nil {
		return err
	}
	defer statusRead.Close()
	cmd.Path = self
	cmd.Env = append(cmd.Env, gateNiceExecEnv+"="+program)
	cmd.ExtraFiles = []*os.File{statusWrite}
	err = cmd.Start()
	statusWrite.Close()
	if err != nil {
		return err
	}
	status, _ := io.ReadAll(statusRead)
	if len(status) == 4 {
		_ = cmd.Wait()
		return &os.PathError{Op: "fork/exec", Path: program, Err: syscall.Errno(binary.BigEndian.Uint32(status))}
	}
	return nil
}

// TimerMax is the largest timer delay in milliseconds (2^31-1).
const TimerMax = 2147483647

// TimerOverflow reports a gate timeout over TimerMax; gates run prints Node's
// TimeoutOverflowWarning.
var TimerOverflow = func(ms float64) {}

func execute(ctx context.Context, argv []string, env map[string]string, cwd, run string, timeout float64, failOnStdout bool) ledger.Object {
	program, resolveErr := resolveExecutable(cwd, &Command{Argv: argv, Env: env})
	// Always give exec.Command an absolute path. It must never search the
	// parent's PATH when the child's PATH did not resolve the executable.
	cmd := exec.Command(program, argv[1:]...)
	cmd.Err = resolveErr
	cmd.Args[0] = argv[0]
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	vars := map[string]string{}
	for _, s := range os.Environ() {
		k, v, _ := strings.Cut(s, "=")
		vars[k] = v
	}
	// Test commands receive a complete sanitized environment; do not merge
	// inherited Git overrides back into it (even an empty GIT_INDEX_FILE breaks git).
	if env["GIT_CONFIG_GLOBAL"] == os.DevNull && env["GIT_CONFIG_NOSYSTEM"] == "1" {
		for k := range vars {
			if strings.HasPrefix(k, "GIT_") {
				delete(vars, k)
			}
		}
	}
	vars["CI"] = "1"
	vars["npm_config_yes"] = "false"
	for k, v := range env {
		if env["GIT_CONFIG_GLOBAL"] == os.DevNull && env["GIT_CONFIG_NOSYSTEM"] == "1" && strings.HasPrefix(k, "GIT_") && k != "GIT_CONFIG_GLOBAL" && k != "GIT_CONFIG_NOSYSTEM" {
			continue
		}
		vars[k] = v
	}
	vars["CODE_FORGE_OWNER_PID"] = strconv.Itoa(os.Getpid())
	if start := filelock.ProcessStartTime(os.Getpid()); start != nil {
		vars["CODE_FORGE_OWNER_START_TIME"] = *start
	} else {
		delete(vars, "CODE_FORGE_OWNER_START_TIME")
	}
	if _, present := vars["CODE_FORGE_RUN_ID"]; !present {
		vars["CODE_FORGE_RUN_ID"] = run
	}
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	kill := func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	stdout, stderr := &boundedBuffer{kill: kill}, &boundedBuffer{kill: kill}
	// Keep pipe draining independent of Wait: the leader can exit while a
	// surviving group member still holds its inherited output descriptors.
	outRead, outWrite, outErr := os.Pipe()
	errRead, errWrite, errErr := os.Pipe()
	if outErr != nil || errErr != nil {
		if outRead != nil {
			outRead.Close()
			outWrite.Close()
		}
		if errRead != nil {
			errRead.Close()
			errWrite.Close()
		}
		return ledger.Object{{Key: "ok", Value: false}, {Key: "code", Value: nil}, {Key: "stdout", Value: ""}, {Key: "stderr", Value: "gate terminated: pipe error\n"}, {Key: "reason", Value: "spawn-error"}, {Key: "message", Value: "gate terminated: pipe error"}}
	}
	defer outRead.Close()
	defer errRead.Close()
	cmd.Stdout = outWrite
	cmd.Stderr = errWrite
	var drains sync.WaitGroup
	drains.Add(2)
	gosafe.Go("gate-stdout", func() { defer drains.Done(); _, _ = io.Copy(stdout, outRead) })
	gosafe.Go("gate-stderr", func() { defer drains.Done(); _, _ = io.Copy(stderr, errRead) })
	var code any
	reason, diagnostic, message := "", "", ""
	timed := false
	if e := startAtNice(cmd, program); e != nil {
		outWrite.Close()
		errWrite.Close()
		reason = "spawn-error"
		diagnostic = "gate terminated: spawn " + argv[0] + " " + spawnErrorCode(e)
	} else {
		// Gate commands (the full test suite above all) run at nice 10 so a
		// gate cannot starve the rest of the machine; startAtNice set it
		// before the gate's own code ran, and every fork inherits it.
		afterGateStart(cmd.Process.Pid)
		settled := childreg.Begin(nil, cmd.Process.Pid, argv[0]) // exec.mjs registerPid (B573)
		outWrite.Close()
		errWrite.Close()
		done := make(chan error, 1)
		gosafe.Go("gate-wait", func() { done <- cmd.Wait() })
		duration := time.Duration(timeout * float64(time.Millisecond))
		if timeout > float64(math.MaxInt64)/float64(time.Millisecond) {
			duration = time.Duration(math.MaxInt64)
		}
		// Node's setTimeout: a delay over 2^31-1 ms becomes 1 ms, with a
		// TimeoutOverflowWarning on every such timer (B450).
		if timeout > TimerMax {
			duration = time.Millisecond
			TimerOverflow(timeout)
		}
		if duration < time.Millisecond {
			duration = time.Millisecond
		}
		timer := time.NewTimer(duration)
		var err error
		select {
		case err = <-done:
		case <-timer.C:
			timed = true
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case err = <-done:
			case <-time.After(2 * time.Second):
				kill()
				err = <-done
			}
		case <-ctx.Done():
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case err = <-done:
			case <-time.After(2 * time.Second):
				kill()
				err = <-done
			}
		}
		timer.Stop()
		stopRemaining(cmd.Process.Pid)
		settled()
		if cmd.ProcessState.ExitCode() >= 0 {
			code = cmd.ProcessState.ExitCode()
		} else {
			sig := cmd.ProcessState.Sys().(syscall.WaitStatus).Signal()
			reason = signalName(sig)
			if reason == "" {
				reason = "terminated"
				diagnostic = "gate terminated: no exit status (no signal reported)"
			} else {
				diagnostic = "gate terminated: " + reason
			}
		}
		_ = err
	}
	// Node destroys both streams after timeout/cancellation and remaining-member
	// cleanup. An escaped descendant (or failed ps) must not hold this run open.
	// Allow queued bytes to drain, then close the read ends to unblock io.Copy.
	drained := make(chan struct{})
	gosafe.Go("gate-drained", func() { drains.Wait(); close(drained) })
	drainTimer := time.NewTimer(100 * time.Millisecond)
	select {
	case <-drained:
	case <-drainTimer.C:
		outRead.Close()
		errRead.Close()
		<-drained
	}
	drainTimer.Stop()
	out, errout := stdout.text(), stderr.text()
	if timed {
		reason = "timeout"
		diagnostic = "gate timeout after " + num(timeout/1000) + " seconds; raise gates.timeout_s (or --timeout-ms)"
		message = "TIMEOUT after " + num(timeout/1000) + " s (not a test failure); rerun with --timeout-ms " + num(timeout*2) + " or raise gates.timeout_s"
	} else if code == 0 {
		for _, s := range []string{out, errout} {
			lines := strings.Split(strings.ReplaceAll(trim(s), "\r\n", "\n"), "\n")
			if prompt.MatchString(lines[len(lines)-1]) {
				reason = "prompt"
				diagnostic = "gate ended on an interactive prompt; install the tool or make the command non-interactive"
			}
		}
	}
	if diagnostic != "" {
		if message == "" {
			message = diagnostic
		}
		if tail := tails(out, errout); tail != "" {
			message += "\n" + tail
		}
		if errout != "" && !strings.HasSuffix(errout, "\n") {
			errout += "\n"
		}
		errout += diagnostic + "\n"
	}
	r := ledger.Object{{Key: "ok", Value: code == 0 && reason == "" && ctx.Err() == nil && !stdout.over && !stderr.over && (!failOnStdout || strings.TrimSpace(out) == "")}, {Key: "code", Value: code}, {Key: "stdout", Value: out}, {Key: "stderr", Value: errout}}
	if timed {
		r.Set("timed_out", true)
	}
	if reason != "" {
		r.Set("reason", reason)
	}
	if diagnostic != "" {
		r.Set("message", message)
	}
	return r
}

// Executable resolves the child's PATH, rather than Go's parent-side LookPath.
// Its original spelling remains in the result argv and in the child's argv[0].
func Executable(cwd string, c *Command) string {
	p, e := resolveExecutable(cwd, c)
	if e != nil {
		return ""
	}
	st, e := os.Stat(p)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return ""
	}
	// Node/execvp runs unrecognized executable files through /bin/sh on
	// ENOEXEC; Go does not. Delegate these before taking the proof slot.
	f, e := os.Open(p)
	if e != nil {
		return ""
	}
	defer f.Close()
	header := make([]byte, 4)
	n, _ := f.Read(header)
	if n >= 2 && string(header[:2]) == "#!" {
		return p
	}
	if n == 4 {
		switch string(header) {
		case "\x7fELF", "\xfe\xed\xfa\xce", "\xce\xfa\xed\xfe", "\xfe\xed\xfa\xcf", "\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe", "\xbe\xba\xfe\xca", "\xca\xfe\xba\xbf", "\xbf\xba\xfe\xca":
			return p
		}
	}
	return ""
}

// NeedsShell reports a command that resolves to a regular executable file
// that is neither a #! script nor a known binary (B469). Node's spawn gives
// such a file to /bin/sh on Linux (execvp's ENOEXEC rule) and throws
// "spawn ENOEXEC" on macOS; Go's exec does neither, so gates run hands it
// over to Node before any write.
func NeedsShell(cwd string, c *Command) bool {
	if c == nil || len(c.Argv) == 0 || c.Argv[0] == "{test_files}" || c.Argv[0] == "{changed_files}" {
		return false
	}
	p, e := resolveExecutable(cwd, c)
	if e != nil {
		return false
	}
	st, e := os.Stat(p)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return false
	}
	f, e := os.Open(p)
	if e != nil {
		return false
	}
	f.Close()
	return Executable(cwd, c) == ""
}

func resolveExecutable(cwd string, c *Command) (string, error) {
	cwd, _ = filepath.Abs(cwd)
	name := c.Argv[0]
	if strings.ContainsRune(name, '/') {
		if !filepath.IsAbs(name) {
			name = filepath.Join(cwd, name)
		}
		return name, nil // let Start retain the real errno, including EACCES
	}
	paths, present := os.LookupEnv("PATH")
	if !present {
		paths = "/usr/bin:/bin"
	}
	if v, ok := c.Env["PATH"]; ok {
		paths = v
	}
	var denied bool
	for _, dir := range strings.Split(paths, string(os.PathListSeparator)) {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		p := filepath.Join(dir, name)
		st, e := os.Stat(p)
		if e == nil {
			if st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
				return p, nil
			}
			denied = true
		} else if errors.Is(e, syscall.EACCES) {
			denied = true
		} else if !errors.Is(e, syscall.ENOENT) && !errors.Is(e, syscall.ENOTDIR) {
			return p, e
		}
	}
	if denied {
		return "", syscall.EACCES
	}
	return "", exec.ErrNotFound
}

// These are libuv/Node's canonical names, never Go's human descriptions.
func signalName(sig syscall.Signal) string {
	names := map[syscall.Signal]string{
		syscall.SIGHUP: "SIGHUP", syscall.SIGINT: "SIGINT", syscall.SIGQUIT: "SIGQUIT",
		syscall.SIGILL: "SIGILL", syscall.SIGTRAP: "SIGTRAP", syscall.SIGABRT: "SIGABRT",
		syscall.SIGBUS: "SIGBUS", syscall.SIGFPE: "SIGFPE", syscall.SIGKILL: "SIGKILL",
		syscall.SIGUSR1: "SIGUSR1", syscall.SIGSEGV: "SIGSEGV", syscall.SIGUSR2: "SIGUSR2",
		syscall.SIGPIPE: "SIGPIPE", syscall.SIGALRM: "SIGALRM", syscall.SIGTERM: "SIGTERM",
		syscall.SIGCHLD: "SIGCHLD", syscall.SIGCONT: "SIGCONT", syscall.SIGSTOP: "SIGSTOP",
		syscall.SIGTSTP: "SIGTSTP", syscall.SIGTTIN: "SIGTTIN", syscall.SIGTTOU: "SIGTTOU",
		syscall.SIGURG: "SIGURG", syscall.SIGXCPU: "SIGXCPU", syscall.SIGXFSZ: "SIGXFSZ",
		syscall.SIGVTALRM: "SIGVTALRM", syscall.SIGPROF: "SIGPROF", syscall.SIGWINCH: "SIGWINCH",
		syscall.SIGIO: "SIGIO", syscall.SIGSYS: "SIGSYS",
	}
	if name := names[sig]; name != "" {
		return name
	}
	// Platform-only signals are not all defined in Go's syscall package on
	// both release targets. Their numbers are fixed by the respective ABIs.
	if runtime.GOOS == "darwin" {
		return map[syscall.Signal]string{7: "SIGEMT", 29: "SIGINFO"}[sig]
	}
	if runtime.GOOS == "linux" {
		return map[syscall.Signal]string{16: "SIGSTKFLT", 30: "SIGPWR"}[sig]
	}
	return ""
}

func spawnErrorCode(err error) string {
	if errors.Is(err, exec.ErrNotFound) {
		return "ENOENT"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		names := map[syscall.Errno]string{
			syscall.EACCES: "EACCES", syscall.ENOENT: "ENOENT", syscall.ENOTDIR: "ENOTDIR",
			syscall.ELOOP: "ELOOP", syscall.E2BIG: "E2BIG", syscall.ENAMETOOLONG: "ENAMETOOLONG",
			syscall.ENOMEM: "ENOMEM", syscall.EAGAIN: "EAGAIN", syscall.ETXTBSY: "ETXTBSY",
			syscall.EIO: "EIO", syscall.EMFILE: "EMFILE", syscall.ENFILE: "ENFILE",
			syscall.EPERM: "EPERM", syscall.EINVAL: "EINVAL", syscall.ENOEXEC: "ENOEXEC",
			syscall.EFAULT: "EFAULT", syscall.EISDIR: "EISDIR", syscall.EINTR: "EINTR", syscall.ENOSYS: "ENOSYS",
		}
		if name := names[errno]; name != "" {
			return name
		}
		return fmt.Sprintf("Unknown system error -%d", errno)
	}
	return err.Error()
}

// Like Node's groupMembers/stopMembers, signal surviving members only after
// checking the identity captured when the leader exited.
func stopRemaining(pgid int) {
	cmd := exec.Command("/bin/ps", "-A", "-o", "pid=,pgid=,lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	data, e := cmd.Output()
	if e != nil {
		return
	}
	members := map[int]string{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		group, _ := strconv.Atoi(f[1])
		if group == pgid && pid != pgid && pid != os.Getpid() {
			members[pid] = strings.Join(f[2:], " ")
		}
	}
	alive := func(pid int, start string) bool {
		cmd := exec.Command("/bin/ps", "-o", "state=,lstart=", "-p", strconv.Itoa(pid))
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		b, e := cmd.Output()
		f := strings.Fields(string(b))
		return e == nil && len(f) > 1 && !strings.HasPrefix(f[0], "Z") && strings.Join(f[1:], " ") == start
	}
	sent := map[int]string{}
	for pid, start := range members {
		if alive(pid, start) {
			_ = procguard.Kill(pid, syscall.SIGTERM)
			sent[pid] = start
		}
	}
	wait := func(deadline time.Time) {
		for len(sent) > 0 && time.Now().Before(deadline) {
			for pid, start := range sent {
				if !alive(pid, start) {
					delete(sent, pid)
				}
			}
			if len(sent) > 0 {
				time.Sleep(25 * time.Millisecond)
			}
		}
	}
	wait(time.Now().Add(2 * time.Second))
	for pid, start := range sent {
		if alive(pid, start) {
			_ = procguard.Kill(pid, syscall.SIGKILL)
		}
	}
	wait(time.Now().Add(2 * time.Second))
}

// SignalName is the Node name of a signal ("SIGTERM"), or "".
func SignalName(sig syscall.Signal) string { return signalName(sig) }

// StopRemaining stops the members a child's process group still holds after
// its leader exited, as Node's exec does.
func StopRemaining(pgid int) { stopRemaining(pgid) }
