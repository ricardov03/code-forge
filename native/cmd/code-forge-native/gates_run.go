package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/proof"
	"github.com/ricardov03/code-forge/native/state"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

func gatesObj(v any) ledger.Object { o, _ := v.(ledger.Object); return o }

// Each public route is one process invocation. Keep the last complete stderr
// write, matching captureStderr, and publish logging only after preflight accepts.
var gatesLastMessage any

func gatesErrf(format string, args ...any) {
	s := fmt.Sprintf(format, args...)
	// captureStderr keeps the last write whose JavaScript trim is not empty;
	// buildEntry trims it with JavaScript's trim (U+FEFF yes, U+0085 no)
	// (B711; errorLogTrim is B699's JS trim, so buildEntry's trim is a no-op).
	if t := errorLogTrim(s); t != "" {
		gatesLastMessage = t
	}
	fmt.Fprint(safeStderr, s)
}
func gatesFinish(args []string, code int) {
	before := gatesBreadcrumb()
	if code != 0 {
		gatesFailure(args, code, gatesLastMessage, before)
	}
}

// gatesScrubber is createScrubber in src/util/error-log.mjs for this process:
// HOME, the real working directory (process.cwd()) and the project slug.
func gatesScrubber(slug string) (func(string) string, func() []any) {
	cwd, err := syscall.Getwd()
	if err != nil {
		cwd, _ = os.Getwd()
	}
	return errorLogScrubber(os.Getenv("HOME"), cwd, slug)
}

func gatesBreadcrumb() []any { return gatesBreadcrumbName("gates run") }

func gatesBreadcrumbName(name string) []any {
	if !reviewWaitLogging() || os.Getenv("HOME") == "" {
		return []any{}
	}
	dir := filepath.Join(os.Getenv("HOME"), ".code-forge", "logs")
	file := filepath.Join(dir, "breadcrumbs.json")
	before := []any{}
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &before)
	}
	next := []any{}
	for _, v := range before {
		if s, ok := v.(string); ok && reviewWaitCrumb.MatchString(s) {
			next = append(next, s)
		}
	}
	if len(next) > 5 {
		next = next[len(next)-5:]
	}
	previous := append([]any{}, next...)
	next = append(next, name)
	if len(next) > 5 {
		next = next[len(next)-5:]
	}
	if os.MkdirAll(dir, 0700) != nil {
		return previous
	}
	_ = os.Chmod(dir, 0700)
	tmp := file + ".tmp-" + strconv.Itoa(os.Getpid())
	defer os.Remove(tmp)
	data, _ := ledger.Stringify(next, false)
	if os.WriteFile(tmp, append(data, '\n'), 0600) == nil {
		_ = os.Rename(tmp, file)
	}
	return previous
}
func gatesFailure(args []string, code int, message any, before []any) {
	nativeVerbFailure("gates", "run", args, code, message, before)
}

// nativeVerbFailure is writeVerbFailure: it returns the logged entry's
// fingerprint for maybeHint (routerHint), "" when nothing was logged or the
// entry is a warning.
func nativeVerbFailure(verbName, subName string, args []string, code int, message any, before []any) string {
	// takeErrorKind runs on every exit, logged or not (B738): a kind left set
	// while the log is off would reach the next verb's entry.
	reported, crashStack := nativeTakeErrorKind()
	if !reviewWaitLogging() || os.Getenv("HOME") == "" {
		return ""
	}
	cleaned := []any{}
	slug := ""
	var loadedConfig map[string]any
	if cwd, err := os.Getwd(); err == nil {
		if loaded, err := config.LoadFile(filepath.Join(cwd, ".code-forge.yml")); err == nil {
			loadedConfig = loaded
			if project, ok := loadedConfig["project"].(map[string]any); ok {
				slug, _ = project["slug"].(string)
			}
		}
	}
	// buildEntry's clean is scrub(redact(s)): the process's registered secrets
	// (Node's redact.mjs set) are masked first, then the scrubber runs (B706).
	scrub, counts := gatesScrubber(slug)
	clean := func(s string) string { return scrub(errorLogRedact(s)) }
	if text, ok := message.(string); ok {
		text = clean(errorLogTrim(refusalStripNext(errorLogTrim(text)))) // B875: log the refusal, not its next line
		if len(text) > 2048 {
			end := 2048
			for !utf8.RuneStart(text[end]) {
				end--
			}
			text = text[:end]
		}
		message = text
	}
	flags := []any{}
	afterLong := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if m := reviewWaitLogFlag.FindStringSubmatch(arg); m != nil {
			flags = append(flags, clean("--"+m[1]))
			afterLong = m[2] == ""
			continue
		}
		if m := reviewWaitLogShort.FindStringSubmatch(arg); m != nil && !afterLong {
			flags = append(flags, clean("-"+m[1]))
		}
		afterLong = false
	}
	verb := clean(verbName)
	var stack any
	if text, ok := crashStack.(string); ok {
		stack = clean(text) // B568: a crash's stack, scrubbed like the message
	}
	cleaned = counts()
	kind := "error"
	if code == 2 {
		kind = "usage"
	}
	if reported != "" {
		kind = reported // takeErrorKind: a verb-reported kind wins (B27)
	}
	normalized, _ := message.(string)
	normalized = errorLogNormalize(normalized)
	fp := sha256.Sum256([]byte(verb + "\n" + subName + "\n" + kind + "\n" + normalized))
	var sub any
	if subName != "" {
		sub = subName
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	entry := ledger.Object{
		{Key: "ts", Value: time.Now().UTC().Format("2006-01-02T15:04:05.000Z")},
		{Key: "version", Value: version}, {Key: "node", Value: errorLogNode},
		{Key: "platform", Value: runtime.GOOS}, {Key: "arch", Value: arch},
		{Key: "verb", Value: verb}, {Key: "sub", Value: sub}, {Key: "flags", Value: flags},
		{Key: "exit", Value: code}, {Key: "kind", Value: kind}, {Key: "message", Value: message},
		{Key: "stack", Value: stack}, {Key: "cleaned", Value: cleaned},
		{Key: "fp", Value: fmt.Sprintf("%x", fp[:6])}, {Key: "before", Value: before},
	}
	data, err := ledger.Stringify(entry, false)
	if err != nil || !appendErrorLogLine(data) || kind == "warning" {
		return ""
	}
	return fmt.Sprintf("%x", fp[:6])
}

// nativeReportedKind is reportErrorKind in src/util/error-kind.mjs: the kind
// the error log takes when the verb then fails.
var nativeReportedKind string

// nativeCrashStack is the stack a crash row keeps (B568); nil for no crash.
var nativeCrashStack any

// nativeTakeErrorKind is takeErrorKind in src/util/error-kind.mjs (and
// clearErrorKind, which the router calls before a verb runs): it returns the
// reported kind and crash stack and clears both (B738).
func nativeTakeErrorKind() (string, any) {
	kind, stack := nativeReportedKind, nativeCrashStack
	nativeReportedKind, nativeCrashStack = "", nil
	return kind, stack
}

// appendErrorLogLine is appendLine in src/util/error-log.mjs: one line on
// ~/.code-forge/logs/errors.jsonl, cut to its newer half past 1 MB.
// It reports whether the line was written (Node's appendLine did not throw).
func appendErrorLogLine(data []byte) bool {
	file := filepath.Join(os.Getenv("HOME"), ".code-forge", "logs", "errors.jsonl")
	if os.MkdirAll(filepath.Dir(file), 0700) != nil {
		return false
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	_, err = f.Write(append(data, '\n'))
	_ = f.Close()
	if err != nil {
		return false
	}
	info, err := os.Stat(file)
	if err != nil {
		return false
	}
	if info.Size() <= 1024*1024 {
		return true
	}
	all, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	lines := []string{}
	for _, line := range strings.Split(string(all), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	used, start := int64(0), len(lines)
	for start > 0 {
		size := int64(len(lines[start-1]) + 1)
		if start < len(lines) && used+size > info.Size()/2 {
			break
		}
		used += size
		start--
	}
	tmp := file + ".tmp-" + strconv.Itoa(os.Getpid())
	defer os.Remove(tmp)
	if os.WriteFile(tmp, []byte(strings.Join(lines[start:], "\n")+"\n"), 0600) == nil {
		_ = os.Rename(tmp, file)
	}
	return true
}
func gatesAdd(o *ledger.Object, fields ledger.Object) {
	for _, f := range fields {
		o.Set(f.Key, f.Value)
	}
}
func gatesSay(o ledger.Object, secrets []string) {
	b, _ := ledger.Stringify(gates.Redact(o, secrets), false)
	fmt.Fprintln(safeStdout, gates.Mask(string(b), secrets))
}
func gatesError(e error) (int, bool) { gatesErrf("gates run: %s\n", e); return 1, true }
func gatesNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, e := n.Float64()
		return f, e == nil
	case float64:
		return n, true
	}
	return 0, false
}
func gatesNative(args []string, o gatesOptions) (int, bool) { return gatesNativeStep(args, o, nil) }

// gatesNativeStep runs gates run in Go. Every form runs here (B450): the bool
// is always true, and a case Go cannot serve is a clear error, never Node.
// gatesHandoverReason names why gatesNativeStep left a run to Node (B459).
var gatesHandoverReason = hGatesCustom

func gatesNativeStep(args []string, o gatesOptions, step *landStep) (int, bool) {
	stdout, stderr := step.writers()
	gatesErrf := func(format string, args ...any) {
		if step == nil {
			gatesErrf(format, args...)
			return
		}
		fmt.Fprintf(stderr, format, args...)
	}
	gatesError := func(e error) (int, bool) { gatesErrf("gates run: %s\n", e); return 1, true }
	// Node's TimeoutOverflowWarning, once per gate timer over 2^31-1 ms.
	gates.TimerOverflow = func(ms float64) {
		gatesErrf("(node:%d) TimeoutOverflowWarning: %s does not fit into a 32-bit signed integer.\nTimeout duration was set to 1.\n(Use `node --trace-warnings ...` to show where the warning was created)\n", os.Getpid(), gatesJSString(ms))
	}
	gatesSay := func(o ledger.Object, secrets []string) {
		if step == nil {
			// B715: Node's out is writeSafe(stdout, redactJSON(value)):
			// redactJSON with every registered secret (the gate env values
			// runGates registered among them), then safeStdout's one pass.
			b, _ := ledger.Stringify(gates.Redact(o, safeSecretList()), false)
			fmt.Fprintln(stdout, string(b))
			return
		}
		b, _ := ledger.Stringify(gates.Redact(o, secrets), false)
		fmt.Fprintln(stdout, gates.Mask(string(b), secrets))
	}
	if os.Getenv("CODE_FORGE_TMP_ROOT") == "" {
		here, _ := os.Getwd()
		routerConfig, _ := config.Load(here)
		tmp, _ := routerConfig["tmp"].(map[string]any)
		// B450: the launcher's applyTmpRoot, done here: a relative tmp.root
		// is resolved against the directory the config was loaded from.
		if root, ok := tmp["root"].(string); ok && root != "" {
			_ = os.Setenv("CODE_FORGE_TMP_ROOT", filepath.Join(here, root))
			if filepath.IsAbs(root) {
				_ = os.Setenv("CODE_FORGE_TMP_ROOT", filepath.Clean(root))
			}
		}
	}
	home := os.Getenv("HOME")
	var record ledger.Object
	var readErr error
	if o.run != "" {
		record, readErr = state.ReadRun(home, o.run)
	}
	if readErr != nil {
		var stateErr *state.Error
		if !errors.As(readErr, &stateErr) {
			return gatesError(fmt.Errorf("block %s of run %s: cannot read the run record: %s; fix the record or open a new run; no gate was run", o.block, o.run, readErr))
		}
	} else if o.run != "" {
		// Node still runs the gates of a record that names another run or
		// has no workspace path (B450 keeps these two Node hand-overs: the
		// gate slot and the proof rows of such a record are not ported).
		if record.Get("run_id") != o.run {
			gatesHandoverReason = hGatesRunIDMismatch
			return 0, false
		}
		if _, ok := record.Get("workspace").(string); !ok {
			gatesHandoverReason = hGatesRunNoWorkspace
			return 0, false
		}
	}
	block := gatesObj(gatesObj(record.Get("blocks")).Get(o.block))
	if record.Get("lane") != nil {
		if o.full || o.packages {
			return gatesError(fmt.Errorf("lane gates require changed tests by name; --full and --packages belong to the combine"))
		}
		o.changed = true
	}
	trivial := block.Get("kind") == "trivial"
	if trivial {
		if o.full || o.packages {
			return gatesError(fmt.Errorf("trivial gates require named tests; use the wave combine for full gates"))
		}
		o.changed = true
	}
	light := block.Get("kind") == "light"
	cwd := o.cwd
	main := cwd
	var tree *proof.Tree
	if readErr == nil && o.run != "" {
		workspace, _ := record.Get("workspace").(string)
		var e error
		tree, e = proof.BlockTree(workspace, block)
		if e != nil {
			return gatesError(fmt.Errorf("block %s of run %s: %s; no gate was run", o.block, o.run, strings.TrimSpace(e.Error())))
		}
		if tree != nil {
			for _, a := range args {
				if strings.HasPrefix(a, "--cwd=") {
					gatesErrf("gates run: block %s of run %s works in its worktree %s, not in %s — drop it (--cwd=<dir> is not read as --cwd); no gate was run\n", o.block, o.run, tree.Workspace, a)
					return 2, true
				}
			}
			if o.cwdGiven && proof.Real(cwd) != proof.Real(tree.Workspace) {
				gatesErrf("gates run: block %s of run %s works in its worktree %s, not in --cwd %s — drop --cwd (or give the worktree); no gate was run\n", o.block, o.run, tree.Workspace, cwd)
				return 2, true
			}
			cwd = tree.Workspace
			main = workspace
		}
	}
	// B408: a code-forge worktree runs its own native binary in the compat
	// tests; rebuild it first when native sources are newer or it is missing.
	nativeRebuilt := false
	if tree != nil && (step == nil || !step.preflight) {
		rebuilt, e := nativeRebuildIfStale(tree.Path)
		if e != nil {
			gatesErrf("gates run: block %s of run %s: %s; no gate was run\n", o.block, o.run, strings.ReplaceAll(e.Error(), "\n", " "))
			return 1, true
		}
		if rebuilt {
			nativeRebuilt = true
			gatesErrf("gates run: block %s of run %s: rebuilt the native binary (native sources were newer or it was missing)\n", o.block, o.run)
		}
	}
	loaded, _ := config.Load(main)
	if err := config.CheckInvariants(loaded); err != nil {
		gatesErrf("gates run: %s; no gate was run\n", err)
		return 2, true
	}
	configured, _ := loaded["gates"].(map[string]any)
	// Node's order (B450): gates.timeout_s first, then the custom, kind and
	// rerun_failed refusals joined by "; ", then a fixed gate Node cannot spawn.
	timeout := 300000.0
	if v, ok := configured["timeout_s"]; ok {
		n, number := gatesNumber(v)
		if !number || n < 30 || n > 7200 || n != float64(int(n)) {
			return gatesError(fmt.Errorf("gates.timeout_s must be an integer 30..7200"))
		}
		timeout = n * 1000
	}
	if configured != nil {
		messages := append(gates.CustomMessages(configured), gates.KindMessages(configured)...)
		if v, ok := configured["rerun_failed"]; ok {
			if n, is := gatesNumber(v); !is || (n != 0 && n != 1) {
				messages = append(messages, "gates.rerun_failed must be 0 or 1")
			}
		}
		if len(messages) > 0 {
			return gatesError(fmt.Errorf("%s", strings.Join(messages, "; ")))
		}
	}
	p, resolveErr := gates.ResolveErr(cwd, configured)
	if resolveErr != nil {
		return gatesError(resolveErr)
	}
	if e := gates.ResolveCustomErr(&p, configured); e != nil {
		return gatesError(e)
	}
	for _, warning := range gates.HardWarnings(configured) {
		fmt.Fprintln(stderr, warning)
	}
	if o.noTest {
		p.Commands = landBatchNoTest(p.Commands)
	}
	// B335: {test_classes} in a fixed gate's argv takes the block's own test
	// classes from gates.test_class_map; an empty filter drops the item.
	classRules, classErr := gates.ParseClassMap(configured["test_class_map"])
	if classErr != nil {
		return gatesError(classErr)
	}
	if _, e := gates.WithClasses(p, ""); e != nil {
		return gatesError(e)
	}
	if o.timeoutGiven {
		timeout = o.timeout
	}
	threshold := 10
	// Node's thresholdOf: a whole number >= 0; one past the int range counts
	// as no threshold at all.
	if n, ok := gatesNumber(configured["full_suite_threshold_files"]); ok && n >= 0 && n == math.Trunc(n) {
		threshold = math.MaxInt
		if n < float64(math.MaxInt) {
			threshold = int(n)
		}
	}
	if v, ok := configured["rerun_failed"]; ok {
		n, _ := gatesNumber(v)
		p.Rerun = n != 0
	}
	// B1211: the block's base commit names its own tests; one of them that
	// passes only on a rerun is red, not a WARN.
	if o.run != "" {
		p.OwnBase, _ = block.Get("base_sha").(string)
		if wt := gatesObj(block.Get("worktree")); wt.Get("base_sha") != nil {
			p.OwnBase, _ = wt.Get("base_sha").(string)
		}
	}
	kind, _ := gatesKind(block)
	// A kind list that is not an array, and a kind Node does not know, are
	// left alone as in Node; its non-string names never match a gate.
	if kinds, ok := configured["kinds"].(map[string]any); ok {
		if names, ok := kinds[kind].([]any); ok && !light && o.run != "" {
			p.Kind = kind
			p.Restricted = true
			p.Names = gates.Strings(names)
		}
	}
	if light {
		scope := gates.TestScope(block, nil, math.MaxInt)
		c := p.Commands["test"]
		if scope.Kind != "related" || c == nil || !gates.Has(c.Argv, "{test_files}") {
			return gatesError(fmt.Errorf("light-tests: block tests and a gates.test {test_files} item are required"))
		}
		p.Light = scope.Files
		o.changed = false
	}
	if v, exists := configured["repeat_new_tests"]; exists && o.run != "" {
		n, ok := gatesNumber(v)
		if !ok || n < 2 || n > 10 || n != math.Trunc(n) {
			return gatesError(fmt.Errorf("gates.repeat_new_tests must be an integer 2..10"))
		}
		base, _ := block.Get("base_sha").(string)
		if wt := gatesObj(block.Get("worktree")); wt.Get("base_sha") != nil {
			base, _ = wt.Get("base_sha").(string)
		}
		p.Repeat = &gates.Repeat{N: int(n), Base: base, Block: block, OnSkip: func(s string) { gatesErrf("%s\n", s) }, Stop: gatesImportGraphStop(cwd)}
		// B404: --changed appends the selection to a test command without
		// {test_files}, so repeat_new_tests applies to it as well.
		if c := p.Commands["test"]; c != nil && (!p.Restricted || gates.Has(p.Names, "test")) && (gates.Has(c.Argv, "{test_files}") || (o.changed && !o.full)) {
			if _, e := gates.RepeatFiles(cwd, p.Repeat); e != nil {
				return gatesError(fmt.Errorf("%s; no gate was run", e))
			}
		}
	}
	// B450: a command that cannot start (missing, not executable) is a red
	// gate with reason spawn-error from gates.Run. B469: an executable file
	// that is not a program (no #!, no binary header) starts through /bin/sh
	// in Node on Linux and throws ENOEXEC on macOS; keep it in Node.
	for name, command := range p.Commands {
		if command != nil && (!p.Restricted || gates.Has(p.Names, name)) && gates.NeedsShell(cwd, command) {
			return 0, false
		}
	}
	for _, c := range p.Custom {
		if (!p.Restricted || gates.Has(p.Names, c.Name) || c.Hard) && gates.NeedsShell(cwd, c.Command) {
			return 0, false
		}
	}
	var listed []string
	var listErr error
	if o.run != "" && (gates.Scoped(p) || o.changed) {
		listed, listErr = gates.List(cwd)
		if listErr != nil {
			return gatesError(fmt.Errorf("block %s of run %s: cannot list the files of %s: %s; no gate was run", o.block, o.run, cwd, strings.TrimSpace(listErr.Error())))
		}
	}
	// B399/B404: --changed never hands over to Node and never widens to the
	// full suite. A block with no Node product file keeps the go_only reason;
	// every other block gets its tests from the Go import graph
	// (gates_select.go). An explicit --full runs the full suite.
	goOnly := o.changed && o.run != "" && gatesGoOnly(block, p)
	selected := o.changed && !o.full && o.run != "" && listErr == nil && gatesSelectable(p)
	// B667: a whole-module `go test ./...` gate narrows to the changed Go
	// packages (gates.go_changed_packages, default true).
	goPackages := gpkMode(cwd, p, configured)
	namesModule := gatesNamesModule(cwd, p)
	namedMode := selected && (step == nil || record.Get("lane") != nil || trivial) && !o.packages && namesModule != ""
	if (record.Get("lane") != nil || trivial) && gatesSelectable(p) && (!namedMode || !laneNamedRunner(p)) {
		kind := "lane"
		if trivial {
			kind = "trivial"
		}
		return gatesError(fmt.Errorf("%s gates require changed tests by name; configure a Go test command in a Go module", kind))
	}
	if step != nil && step.preflight {
		return 0, true
	}
	secrets := gates.Masks(p)
	started := false
	// stepMask masks the gate env values in a land step's captured output;
	// a gates run verb writes through safeStderr, which masks them (and every
	// other registered secret) once, as Node's writeSafe (B715).
	stepMask := func(s string) string {
		if step == nil {
			return s
		}
		return gates.Mask(s, secrets)
	}
	failure := func(e error) (int, bool) {
		if started {
			return gatesError(fmt.Errorf("%s", stepMask(e.Error())))
		}
		return gatesError(e)
	}
	parent := context.Background()
	if step != nil && step.ctx != nil {
		parent = step.ctx
	}
	ctx, cancel := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if step == nil {
		gatesWarn(cwd)
	} else {
		gatesWarn(cwd, stderr)
	}
	var results []any
	all := false
	var files ledger.Object
	var changedScope *gates.Scope
	var namedSelection *gatesNamedSelection
	sharedTree := 0
	base := ""
	ranTree := ""
	slug := o.slug
	withSlot := func(fn func(ledger.Object, ledger.Object) error) (string, error) {
		if o.run == "" {
			return "", fn(nil, nil)
		}
		return proof.WithSlot(home, o.run, o.block, fn)
	}
	holder, e := withSlot(func(r, b ledger.Object) error {
		if !o.slugGiven {
			slug, _ = r.Get("project").(string)
		}
		scope := gates.Scope{Kind: "full", Reason: "no_tests"}
		var current ledger.Object
		treeStamp, fullStamp := "", ""
		var delta []string
		if o.run != "" && (gates.Scoped(p) || o.changed) {
			scope = gates.TestScope(b, listed, threshold)
			if listErr != nil {
				scope = gates.Scope{Kind: "full", Reason: "threshold"}
			} else {
				current = gates.Baseline(cwd, b, listed)
			}
			if o.changed {
				base = gates.MergeBase(cwd, b)
				if namedMode && base == "" {
					base, _ = b.Get("base_sha").(string)
				}
				if base != "" {
					var err error
					delta, err = gates.BaseDelta(cwd, base, b)
					if err != nil {
						return err
					}
					scope = gates.TestScopeCount(b, len(delta), threshold)
				}
				rows, e := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), slug)
				if e != nil {
					return e
				}
				var old map[string]any
				var previous map[string]any
				for _, value := range rows {
					row, ok := value.(map[string]any)
					if !ok {
						continue
					}
					if row["event"] == "gate.done" && row["run"] == o.run && row["block"] == o.block && row["all_ok"] == true {
						wt := gatesObj(b.Get("worktree")).Get("path")
						if row["worktree"] == wt {
							previous = row
							old, _ = row["files"].(map[string]any)
						}
					}
				}
				// Test pairing follows the current base; text-only eligibility must
				// still account for code changes since the last green run.
				textBaseline := old
				textRejected, forcedFull := false, false
				if base != "" && current != nil && previous["test_base"] != base {
					paths := append([]string{}, delta...)
					for _, file := range current {
						paths = append(paths, file.Key)
					}
					old = gates.BaseHashes(cwd, base, paths)
				}
				if previous == nil {
					textBaseline = old
				}
				// Malformed/foreign baselines require Node's full validation.
				if old != nil {
					if len(old) > 200 {
						old = nil
					}
					for f, v := range old {
						hash, ok := v.(string)
						entries, _ := b.Get("owned_files").([]any)
						kinds, _ := b.Get("owned_kinds").(ledger.Object)
						if !gates.SafeFile(f) || !owned.OwnsFile(entries, kinds, f) || !ok || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(hash) {
							old = nil
							break
						}
					}
					// A rejected baseline never qualifies for the text-only scope.
					if old == nil {
						textBaseline = nil
						textRejected = true
					}
				}
				candidates := []string{}
				for _, file := range listed {
					if _, e := os.Stat(filepath.Join(cwd, file)); e == nil {
						candidates = append(candidates, file)
					}
				}
				scope = gates.ChangedEmptyGraph(old, current, scope, candidates, threshold)
				if base != "" {
					scope.Report = "full"
					if len(scope.Files) > 0 {
						scope.Report = "related"
					}
					if previous == nil && scope.Reason == "" {
						scope.Reason = "no_baseline"
					}
					if current != nil {
						treeStamp = gates.TreeStamp(cwd)
						fullStamp = gatesFullStamp(treeStamp, p, configured, b)
					}
					oldBase, _ := previous["test_base"].(string)
					safeBase := gates.ReusableBaseMove(cwd, oldBase, base)
					forcedFull = oldBase != "" && oldBase != base && !safeBase
					if forcedFull {
						scope.Kind = "full"
						scope.Files = []string{}
						scope.Report, scope.Reason = "full", "no_baseline"
					}
					var prior map[string]any
					if results, ok := previous["results"].([]any); ok {
						for _, result := range results {
							if result, ok := result.(map[string]any); ok && result["gate"] == "test" {
								prior = result
							}
						}
					}
					p.ReuseTest = safeBase && fullStamp != "" && prior["full_stamp"] == fullStamp && prior["ok"] == true && prior["skipped"] != true && p.Repeat == nil && ctx.Err() == nil
					p.ReuseReason = "no_full_baseline"
					if p.ReuseTest {
						p.ReuseReason = "same_tree"
					} else if fullStamp == "" {
						p.ReuseReason = "no_stamp"
					} else if prior["full_stamp"] != nil {
						p.ReuseReason = "tree_changed"
					}
				}
				if textScope, ok := gates.TextOnlyScope(textBaseline, current, b, candidates); ok && !forcedFull && !textRejected && (previous == nil || textBaseline != nil) {
					scope = textScope
					p.ReuseTest = false
				}
				// Reuse eligibility does not widen execution: source base moves
				// above still require full scope, while missing evidence does not.
				changedScope = &scope
			}
		}
		// B1387/B1390: a plain full- or related-scope run with no changed
		// files gives {changed_files} the block delta (owned files changed
		// since the block base that still exist). An empty delta keeps the
		// existing scope and empty-selection behavior.
		if o.run != "" && !o.changed && !o.full && (scope.Kind == "full" || scope.Kind == "related") && len(scope.Changed) == 0 && gatesHasChangedFiles(p) {
			deltaBase := gates.MergeBase(cwd, b)
			if deltaBase == "" {
				deltaBase = p.OwnBase
			}
			if deltaBase != "" {
				found, err := gates.BaseDelta(cwd, deltaBase, b)
				if err != nil {
					gatesErrf("gates run: no block delta (%s); {changed_files} keeps its existing selection\n", strings.TrimSpace(err.Error()))
				}
				scope.Changed = []string{}
				for _, file := range found {
					if _, e := os.Stat(filepath.Join(cwd, file)); e == nil {
						scope.Changed = append(scope.Changed, file)
					}
				}
			}
		}
		// A text-only skip or a reused full run on the same tree costs less.
		if selected && (namedMode || (scope.Reason != "text_only" && !p.ReuseTest)) {
			changed := delta
			if base == "" {
				changed = gatesOwnedListed(b, listed)
			}
			if namedMode {
				var err error
				namedSelection, err = gatesNamesSelect(cwd, namesModule, o.block, b, listed, changed)
				if err != nil {
					return err
				}
				p.ReuseTest = false
			}
			if namedSelection != nil {
				scope = gates.Scope{Kind: "changed", Report: "changed", Reason: gatesNamesReason, Files: []string{}, Changed: changed, Dependents: []string{}}
				for _, pkg := range namedSelection.Packages {
					scope.Files = append(scope.Files, pkg.File)
				}
			} else if goPackages {
				// B667: a Go project tests only its changed packages and
				// (B723b) the packages that import them.
				var err error
				if scope, err = gpkScope(cwd, gpkGo(p), changed, base != ""); err != nil {
					return err
				}
			} else {
				scope = gatesChangedSelect(cwd, b, listed, changed, goOnly)
				scope.Files = gatesRunnerFiles(p.Commands["test"].Argv, scope.Files)
			}
			changedScope = &scope
		}
		if o.run == "" && o.scope != nil && gatesSelectable(p) {
			if goPackages && o.goScope != nil {
				scope = *o.goScope
			} else if goPackages && o.goChanged != nil {
				var err error
				if scope, err = gpkScope(cwd, gpkGo(p), o.goChanged, false); err != nil {
					return err
				}
			} else {
				scope = *o.scope
				scope.Files = gatesRunnerFiles(p.Commands["test"].Argv, scope.Files)
			}
		}
		if o.full {
			scope = gates.Scope{Kind: "full", Report: "full", Reason: "explicit", Files: []string{}, Changed: []string{}, Dependents: []string{}}
			p.ReuseTest = false
			changedScope = &scope
		}
		var err error
		started = true
		// B715: runGates registers every gate env value of 8+ UTF-16 units
		// (maskableEnvValues) with writeSafe before it plans a gate, so every
		// later line of the verb masks it, the repeat skip line among them.
		for _, value := range secrets {
			autopilotRegisterSecret(value)
		}
		runPlan := p
		// A B404 selection always runs scoped: a test command without
		// {test_files} takes the selected files appended. An empty selection
		// skips the test gate; it never runs the unscoped (full) command.
		if gatesSelectedReason(scope.Reason) {
			runPlan = gatesWithTestFiles(p)
		}
		goScoped := goPackages && gpkScoped(scope)
		if goScoped {
			runPlan = gpkPlan(p, scope)
		}
		emptySelection := gatesSelectedReason(scope.Reason) && len(scope.Files) == 0
		if scope.Reason == "text_only" || emptySelection {
			runPlan.Commands = make(map[string]*gates.Command, len(p.Commands))
			for name, command := range p.Commands {
				if name != "test" {
					runPlan.Commands[name] = command
				}
			}
		}
		classFiltered := false
		if gates.HasClasses(runPlan) {
			filter := ""
			if o.run != "" {
				filter = gates.BlockClassFilter(classRules, b)
			}
			classFiltered = filter != ""
			if runPlan, err = gates.WithClasses(runPlan, filter); err != nil {
				return err
			}
		}
		// B870: a block gate in the shared checkout whose test gate runs the
		// whole suite also tests the other open blocks' half-done edits.
		if step == nil && o.run != "" && tree == nil && !p.ReuseTest && !classFiltered && gatesRunsFullTest(runPlan, scope) {
			if n := gatesSharedOpen(r, o.block); n > 0 {
				sharedTree = n
				gatesErrf("gates run: full suite in a shared tree (%d other open blocks); for this block's tests use --changed, or proof.isolation: worktree\n", n)
			}
		}
		// Refuse incomplete selections or failed review publication before
		// acquiring a test slot or creating a RAM temp directory.
		if trivial {
			if namedSelection == nil {
				return fmt.Errorf("trivial requires a complete named-test selection")
			}
			if err := hardChecks(cwd, map[string]any{"gates": configured}, stderr); err != nil {
				return err
			}
			if err := trivialQueueReviews(cwd, main, o.run, o.block, b); err != nil {
				return err
			}
		}
		// B352: the machine-wide FIFO test queue; full scope waits for the
		// whole machine, changed scope shares slots that fit cores and memory.
		releaseSlot, err := gatesQueueSlot(ctx, runPlan, scope, cwd, o.run, o.block, stderr)
		if err != nil {
			return err
		}
		// B393: a block gate in its worktree records the clean Git tree it
		// ran on, so block land can skip a merge gate on that same tree.
		if tree != nil {
			ranTree = gatesCleanTree(cwd)
		}
		// B924: TMPDIR on the RAM disk (gates.ram_tmp), a fresh dir per run.
		ramEnv, ramDone := gatesRamTmpEnv(configured, o.run, o.block, stderr)
		runPlan.BaseEnv = ramEnv
		if namedSelection != nil {
			fmt.Fprintf(stderr, "gates run: %s: %s\n", namedSelection.fields().Get("tests_only"), strings.Join(namedSelection.Names, ", "))
			results, all, err = gatesNamesRun(ctx, runPlan, namedSelection, cwd, o.run, timeout, scope)
		} else {
			if namesModule != "" {
				runPlan = gatesNamesUnfiltered(runPlan)
			}
			results, all, err = gates.Run(ctx, runPlan, cwd, o.run, timeout, scope)
		}
		ramDone()
		releaseSlot()
		if err != nil {
			return err
		}
		if result, ok := designGateResult(cwd, b); result != nil {
			results = append(results, result)
			all = all && ok
		}
		if ranTree != "" && gatesCleanTree(cwd) != ranTree {
			ranTree = ""
		}
		if scope.Reason == "text_only" || emptySelection || goScoped {
			for i, result := range results {
				r := result.(ledger.Object)
				if r.Get("gate") == "test" {
					gatesAdd(&r, scope.Fields(true))
					if emptySelection || goScoped && len(scope.Files) == 0 {
						message := "no tests selected for test: skipped"
						r.Set("message", message)
						r.Set("stdout", message+"\n")
					}
					if goScoped {
						gpkFields(&r, scope)
					}
					results[i] = r
				}
			}
		}
		if all && current != nil {
			afterList, e := gates.List(cwd)
			if e == nil {
				after := gates.Baseline(cwd, b, afterList)
				a, _ := ledger.Stringify(current, false)
				z, _ := ledger.Stringify(after, false)
				if string(a) == string(z) {
					files = after
					if fullStamp != "" && p.Repeat == nil && treeStamp == gates.TreeStamp(cwd) && base == gates.MergeBase(cwd, b) {
						for i, result := range results {
							r := result.(ledger.Object)
							if r.Get("gate") == "test" && r.Get("ok") == true && r.Get("skipped") != true && r.Get("scope") == "full" && r.Get("flaky") == nil {
								r.Set("full_stamp", fullStamp)
								results[i] = r
							}
						}
					}
				}
			}
		}
		return nil
	})
	if e != nil {
		return failure(e)
	}
	if holder != "" {
		gatesSay(ledger.Object{{Key: "result", Value: "proof.busy"}, {Key: "holder", Value: holder}}, nil)
		return 1, true
	}
	cancelled := ctx.Err() != nil
	all = all && !cancelled
	duration := int64(0)
	var repeats, flaky any
	for _, v := range results {
		r := v.(ledger.Object)
		if repeats == nil && r.Get("repeats") != nil {
			repeats = r.Get("repeats")
		}
		if flaky == nil && r.Get("flaky") != nil {
			flaky = r.Get("flaky")
		}
		switch n := v.(ledger.Object).Get("duration_ms").(type) {
		case int:
			duration += int64(n)
		case int64:
			duration += n
		}
	}
	for _, v := range results {
		r := v.(ledger.Object)
		if !cancelled && r.Get("skipped") != true && r.Get("code") == nil {
			gatesErrf("%s\n", stepMask(fmt.Sprintf("%s: %s", r.Get("gate"), r.Get("message"))))
		}
	}
	if flaky != nil && !gates.Has(args, "--json") {
		gatesErrf("flaky: %s\n", strings.Join(flaky.([]string), ", "))
	}
	// Node's owner is {} with no --run: an unscoped run's rows name no run.
	owner := ledger.Object{}
	if o.run != "" {
		owner = ledger.Object{{Key: "run", Value: o.run}, {Key: "block", Value: o.block}}
	}
	if tree != nil && o.run != "" {
		owner.Set("worktree", tree.Path)
	}
	appendRow := func(row ledger.Object) error {
		if repeats != nil {
			return gatesSignedRow(home, o.run, slug, row)
		}
		_, e := ledger.AppendObject(filepath.Join(home, ".code-forge", "ledger"), slug, row, ledger.DefaultRotateAtBytes)
		return e
	}
	summaries := []any{}
	customs := []any{}
	evidence := ledger.Object{}
	var scoped ledger.Object
	for _, v := range results {
		r := v.(ledger.Object)
		summary := ledger.Object{}
		for _, k := range []string{"gate", "ok", "skipped", "duration_ms"} {
			summary.Set(k, r.Get(k))
		}
		if r.Get("flaky") != nil {
			summary.Set("flaky", r.Get("flaky"))
		}
		for _, key := range []string{"full_stamp", "reused", "reuse_reason", "tests_only", "test_names", "message"} {
			if value := r.Get(key); value != nil {
				summary.Set(key, value)
			}
		}
		if r.Get("reason") == "text_only" {
			summary.Set("reason", "text_only")
		}
		if r.Get("reason") == "pre_gate_failed" {
			summary.Set("reason", "pre_gate_failed")
			summary.Set("pre_gates_failed", r.Get("pre_gates_failed"))
		}
		if r.Get("custom") == true {
			items, _ := r.Get("evidence").([]any)
			entry := ledger.Object{{Key: "name", Value: r.Get("gate")}, {Key: "ok", Value: r.Get("ok")}, {Key: "evidence_count", Value: len(items)}}
			if r.Get("missing") != nil {
				entry.Set("missing", r.Get("missing"))
			}
			customs = append(customs, entry)
			evidence.Set(r.Get("gate").(string), items)
		}
		summaries = append(summaries, summary)
		if r.Get("scope") != nil && scoped == nil {
			scoped = gatesScopeOf(r)
		}
		if slug != "" && !cancelled && r.Get("skipped") != true && r.Get("ok") != true {
			row := owner.Clone()
			row.Set("event", "gate.red")
			row.Set("ts", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
			row.Set("gate", r.Get("gate"))
			row.Set("code", r.Get("code"))
			gatesAdd(&row, gatesScopeOf(r))
			row.Set("duration_ms", r.Get("duration_ms"))
			row.Set("total_duration_ms", duration)
			if r.Get("custom") == true {
				row.Set("custom", true)
			}
			if r.Get("reason") != nil {
				row.Set("reason", r.Get("reason"))
			}
			if r.Get("repeats") != nil {
				row.Set("repeats", r.Get("repeats"))
			}
			if e := appendRow(row); e != nil {
				return failure(e)
			}
			if e := ledgerCaptureReviewDrafts(cwd, filepath.Join(home, ".code-forge", "ledger"), slug, row); e != nil {
				gatesErrf("gates run: warning: reviewer drafts: %s\n", e)
			}
		}
	}
	if slug != "" {
		row := owner.Clone()
		event := "gate.done"
		if cancelled {
			event = "gate.cancelled"
		}
		row.Set("event", event)
		row.Set("stack", p.Stack)
		row.Set("all_ok", all)
		if cancelled {
			row.Set("cancelled", true)
		}
		row.Set("duration_ms", duration)
		row.Set("results", summaries)
		if namedSelection != nil {
			gatesAdd(&row, namedSelection.fields())
		}
		if base != "" {
			row.Set("test_base", base)
		}
		if ranTree != "" {
			row.Set("tree", ranTree)
		}
		if sharedTree > 0 {
			row.Set("shared_tree", sharedTree)
		}
		if p.ReuseTest && scoped != nil {
			gatesAdd(&row, scoped)
		} else if changedScope != nil {
			gatesAdd(&row, changedScope.Fields(true))
			if goPackages && gpkScoped(*changedScope) {
				gpkFields(&row, *changedScope)
			} else if gatesSelectedReason(changedScope.Reason) {
				row.Set("test_files", changedScope.Files)
			}
		} else {
			gatesAdd(&row, scoped)
		}
		if len(customs) > 0 {
			row.Set("custom", customs)
			row.Set("evidence", evidence)
		}
		if files != nil {
			row.Set("files", files)
		}
		if repeats != nil {
			row.Set("repeats", repeats)
		}
		if flaky != nil {
			row.Set("flaky", flaky)
		}
		if e := appendRow(row); e != nil {
			return failure(e)
		}
	}
	// B798: each Go test that passed only on its reruns: WARN, test.flaky
	// row, and a finding in the run's list.
	var flakyLimit []string
	if !cancelled {
		write := appendRow
		if slug == "" {
			write = func(ledger.Object) error { return nil }
		}
		if e := gatesFlakyGo(home, owner, results, write); e != nil {
			var limit *gatesFlakyLimit
			if !errors.As(e, &limit) {
				return failure(e)
			}
			// B958: too many flaky tests in the run turn the gate red.
			gatesErrf("%s\n", limit.Error())
			all = false
			flakyLimit = limit.tests
		}
	}
	if o.run != "" && !cancelled {
		gatesAfterRun(home, o.run, o.block, results, duration) // B950, B821
	}
	out := ledger.Object{{Key: "stack", Value: p.Stack}}
	if tree != nil {
		out.Set("worktree", tree.Path)
	}
	if nativeRebuilt {
		out.Set("native_rebuilt", true)
	}
	out.Set("results", results)
	out.Set("allOk", all)
	out.Set("duration_ms", duration)
	if cancelled {
		out.Set("cancelled", true)
	}
	if p.Restricted && len(p.Names) == 0 {
		out.Set("message", "0 gates for kind "+kind)
	}
	if repeats != nil {
		out.Set("repeats", repeats)
	}
	if flaky != nil {
		out.Set("flaky", flaky)
	}
	if flakyLimit != nil {
		out.Set("flaky_limit", flakyLimit)
	}
	gatesSay(out, secrets)
	if all {
		return 0, true
	}
	return 1, true
}
func gatesScopeOf(r ledger.Object) ledger.Object {
	s, _ := r.Get("scope").(string)
	o := ledger.Object{}
	if s == "" {
		return o
	}
	o.Set("scope", s)
	if s == "full" {
		o.Set("reason", r.Get("reason"))
	} else {
		o.Set("test_count", r.Get("test_count"))
		if s == "changed" && r.Get("reason") != nil {
			o.Set("reason", r.Get("reason"))
		}
	}
	return o
}
func gatesKind(b ledger.Object) (string, bool) {
	if s, ok := b.Get("kind").(string); ok && gates.Has([]string{"code", "docs", "contract"}, s) {
		return s, true
	}
	files := gates.Strings(b.Get("owned_files"))
	if len(files) == 0 {
		return "code", true
	}
	kind := "docs"
	for _, f := range files {
		lower := strings.ToLower(f)
		ext := filepath.Ext(lower)
		if gates.Has([]string{".md", ".mdx", ".markdown", ".rst", ".adoc"}, ext) {
			continue
		}
		contract := false
		for _, suffix := range []string{".schema.json", ".schema.yaml", ".schema.yml", ".proto", ".graphql", ".gql", ".avsc", ".openapi.json", ".openapi.yaml", ".openapi.yml"} {
			if strings.HasSuffix(lower, suffix) {
				contract = true
			}
		}
		if gates.Has([]string{".json", ".yaml", ".yml"}, ext) {
			for _, d := range strings.Split(filepath.Dir(lower), "/") {
				if gates.Has([]string{"schema", "schemas", "contract", "contracts"}, d) {
					contract = true
				}
			}
		}
		if !contract {
			return "code", true
		}
		kind = "contract"
	}
	return kind, true
}
func gatesEmptyTest(cwd, file string) bool {
	b, e := os.ReadFile(filepath.Join(cwd, file))
	if e != nil {
		return false
	}
	s := strings.TrimSpace(string(b))
	for s != "" {
		if strings.HasPrefix(s, "//") {
			end := strings.IndexByte(s, '\n')
			if end < 0 {
				return true
			}
			s = s[end+1:]
		} else if strings.HasPrefix(s, "/*") {
			end := strings.Index(s[2:], "*/")
			if end < 0 {
				return false
			}
			s = s[end+4:]
		} else {
			return false
		}
		s = strings.TrimSpace(s)
	}
	return true
}
func gatesWarn(cwd string, writers ...io.Writer) {
	warn := func(format string, args ...any) { gatesErrf(format, args...) }
	if len(writers) > 0 {
		warn = func(format string, args ...any) { fmt.Fprintf(writers[0], format, args...) }
	}
	dirs := []string{proof.Real(cwd)}
	if out, e := gitx.WithEnv(cwd, os.Environ(), "rev-parse", "--show-toplevel", "--git-common-dir"); e == nil {
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) > 0 {
			dirs = append(dirs, proof.Real(lines[0]))
		}
		if len(lines) > 1 {
			common := lines[1]
			if !filepath.IsAbs(common) {
				common = filepath.Join(cwd, common)
			}
			dirs = append(dirs, proof.Real(filepath.Dir(common)))
		}
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		b, e := os.ReadFile(filepath.Join(dir, "package.json"))
		if e != nil {
			continue
		}
		var pkg map[string]any
		if json.Unmarshal(b, &pkg) != nil {
			continue
		}
		deps := false
		for _, k := range []string{"dependencies", "devDependencies"} {
			d, _ := pkg[k].(map[string]any)
			if len(d) > 0 {
				deps = true
			}
		}
		if deps {
			if st, e := os.Stat(filepath.Join(dir, "node_modules")); e != nil || !st.IsDir() {
				warn("warn: %s has package.json but no node_modules; run npm ci there first\n", dir)
			}
		}
	}
}

// gatesJSString is JavaScript's String(n) for a finite number.
func gatesJSString(n float64) string {
	if math.Abs(n) < 1e21 {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	text := strconv.FormatFloat(n, 'e', -1, 64)
	mantissa, exp, _ := strings.Cut(text, "e")
	return mantissa + "e" + strings.TrimLeft(strings.Replace(exp, "+0", "+", 1), "0")
}

// gatesRunsFullTest reports that the plan's test gate runs and runs the whole
// suite (B870): no file list, no package list, not skipped.
func gatesRunsFullTest(p gates.Plan, scope gates.Scope) bool {
	if p.Commands["test"] == nil || len(p.Light) > 0 || (p.Restricted && !gates.Has(p.Names, "test")) {
		return false
	}
	kind := scope.Kind
	if scope.Report != "" {
		kind = scope.Report
	}
	return kind == "full"
}

// gatesSharedOpen counts the run's other open blocks that work in the shared
// checkout (no worktree of their own) (B870).
func gatesSharedOpen(record ledger.Object, block string) int {
	n := 0
	for _, field := range gatesObj(record.Get("blocks")) {
		entry, ok := field.Value.(ledger.Object)
		if !ok || field.Key == block || entry.Get("status") != "open" || entry.Get("worktree") != nil {
			continue
		}
		n++
	}
	return n
}

// gatesHasChangedFiles reports a fixed gate with a {changed_files} item (B1387).
func gatesHasChangedFiles(p gates.Plan) bool {
	for _, c := range p.Commands {
		if c != nil && gates.Has(c.Argv, "{changed_files}") {
			return true
		}
	}
	return false
}
