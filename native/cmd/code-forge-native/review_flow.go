package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/ricardov03/code-forge/native/blockopen"
	"github.com/ricardov03/code-forge/native/blockops"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/gosafe"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testslot"
)

// B553: the `review` run in Go (src/cli/review.mjs runReview from the config
// load on): config and --acceptance checks, the --run record, the temp root,
// then `run start` → `block open` → `review-file` per file → `review-file
// --wait` (at most 8 at once, one deadline) → summary → `block stop` → `run
// end` and the worker reap, every step a child of this same binary with a
// GIT_*-free env in its own process group, plus Node's SIGINT/SIGTERM rules.
// Cases Go does not judge like Node (an unusual YAML acceptance file, a run
// record or config error that is not Node's own refusal, a temp root that
// cannot be made) hand over before anything is written or printed.

const (
	rvfDefaultMaxS   = 900
	rvfMaxWaiters    = 8
	rvfDefaultClause = "Review for correctness, security and test quality; no intent was stated."
	rvfStepTimeout   = 120 * time.Second
	rvfKillGrace     = 2 * time.Second
)

// rvfNow is the clock of the waits' deadlines; a test seam. A deadline stays
// a time.Time (Add, Sub, Before), so it runs on Go's monotonic clock, which
// stops while a Mac sleeps (B1397); clock milliseconds would charge the sleep
// to --max.
var rvfNow = time.Now

// rvfSelf is the binary every step runs as a child (Node's process.execPath
// + bin/code-forge.mjs); a test seam.
var rvfSelf = func() (string, error) { return runWorkerBinary() }

var errRvfInterrupted = errors.New("interrupted")

type rvfInput struct {
	args             []string
	home, root, cwd  string
	base, baseFrom   string
	files            []string
	skipped          []reviewSkip
	json, keepRun    bool
	intent           *string
	acceptance       string // a --acceptance file, "" for the generated one
	runID            string
	reuse            bool
	maxS             float64
	tmp, self        string
	runEnded         bool // --run names an ended run: refuse after the skipped notes
	childEnv         []string
	blockIDGenerator func() string
	contextNotes     []string // B1221: context files read from the working tree
}

// rvfContextSources names, for each context file the base commit does not
// track, where the review reads it (B1221): the working tree, which a block
// worktree or snapshot lacks for git-ignored and untracked files. One note
// per file; a file that leads outside the repository is refused here, with
// its fix line, instead of once per reviewed file. Other problems (a
// missing file) stay with the review, which names them.
func rvfContextSources(root, base string, cfg map[string]any) (notes []string, why, fix string) {
	sources, err := contextpack.ReviewSources(root, cfg)
	if err != nil {
		return nil, "", ""
	}
	for _, s := range sources {
		if _, tracked := stagedTreeBlob(root, base, s.Rel); tracked {
			continue
		}
		_, problem := contextpack.WorkingTreeFile(root, s.Rel)
		if problem == contextpack.ProblemOutside {
			return nil, contextpack.SourceRefusal(s.Key, s.Rel, problem), contextpack.SourceFix(problem)
		}
		if problem != "" {
			continue
		}
		state := "is not tracked"
		if _, err := gitx.Run(root, "check-ignore", "-q", "--", s.Rel); err == nil {
			state = "is git-ignored"
		}
		notes = append(notes, "note: "+s.Rel+" "+state+"; read from the working tree")
	}
	return notes, "", ""
}

// rvfPrepare is everything runReview reads before its first write or child:
// the config, --acceptance, the --run record and the temp root. A nil plan
// hands over for the reason.
func rvfPrepare(args []string, parsed cliParsed, root, sha, from string, files []string, skipped []reviewSkip) (func(o *runOut) int, handoverReason) {
	usage := func(text string) (func(o *runOut) int, handoverReason) {
		return func(o *runOut) int { o.err("review: " + text + "\n"); return 2 }, 0
	}
	cfg, err := config.LoadUnchecked(root)
	if err != nil {
		var cfgErr *config.Error
		if !errors.As(err, &cfgErr) {
			return nil, hReviewConfig
		}
		if cfgErr.Kind == "not-found" {
			return usage("no .code-forge.yml at the repository root — run `code-forge init` first")
		}
		return usage(".code-forge.yml does not load (" + cfgErr.Kind + ") — run `code-forge validate`")
	}
	cwd, err := runRealCwd()
	if err != nil {
		return nil, hReviewGit
	}
	in := rvfInput{args: args, home: os.Getenv("HOME"), root: root, cwd: cwd, base: sha, baseFrom: from,
		files: files, skipped: skipped, json: parsed.booleans["json"], keepRun: parsed.booleans["keep-run"], maxS: rvfDefaultMaxS}
	notes, why, fix := rvfContextSources(root, sha, cfg)
	if why != "" {
		return func(o *runOut) int {
			o.err("review: " + why + "\n")
			if fix != "" {
				o.err("review: " + fix + "\n")
			}
			return 2
		}, 0
	}
	in.contextNotes = notes
	if text, ok := parsed.values["intent"]; ok {
		in.intent = &text
	}
	if max, ok := parsed.values["max"]; ok {
		n, _ := strconv.Atoi(strings.TrimSuffix(max, "s"))
		in.maxS = float64(n)
	}
	if file, ok := parsed.values["acceptance"]; ok {
		in.acceptance = runResolve(cwd, file)
		data, err := os.ReadFile(in.acceptance)
		if err != nil {
			return usage("--acceptance " + in.acceptance + ": not a readable YAML or JSON file")
		}
		value, err := blockopen.ParseAcceptance(data)
		if err != nil {
			if errors.Is(err, blockops.ErrHandover) {
				return nil, hReviewAcceptanceShape
			}
			return usage("--acceptance " + in.acceptance + ": not a readable YAML or JSON file")
		}
		if !rvfAcceptanceOK(value) {
			return usage("--acceptance " + in.acceptance + ": must be a non-empty list of {clause, tests: [test ids…]}")
		}
	}
	if id, ok := parsed.values["run"]; ok {
		in.runID = id
		record, err := state.ReadRun(in.home, id)
		var stateErr *state.Error
		switch {
		case err == nil:
			if record.Get("status") != "active" {
				in.runEnded = true
				return rvfEndedPlan(in), 0
			}
			in.reuse = true
		case errors.As(err, &stateErr) && stateErr.Code == "no-run":
		default:
			return nil, hReviewRunRecord
		}
	} else {
		in.runID = drunNewRunID()
	}
	self, err := rvfSelf()
	if err != nil {
		return nil, hReviewSelf
	}
	in.self = self
	var tmpRoot *string
	if tmp, ok := cfg["tmp"].(map[string]any); ok {
		if text, ok := tmp["root"].(string); ok {
			abs := runResolve(root, text)
			tmpRoot = &abs
		}
	}
	tmp, err := contextMakeRunRoot("review-"+in.runID, tmpRoot)
	if err != nil {
		return nil, hReviewTmpRoot
	}
	in.tmp = tmp
	in.childEnv = rvfChildEnv(args)
	return func(o *runOut) int { return rvfRun(in, o) }, 0
}

// rvfEndedPlan: the skipped notes, then Node's refusal of an ended --run.
func rvfEndedPlan(in rvfInput) func(o *runOut) int {
	return func(o *runOut) int {
		for _, s := range in.skipped {
			o.err("review: skipped " + s.file + " (" + s.reason + ")\n")
		}
		o.err("review: run " + in.runID + " has ended — give another --run or none\n")
		return 2
	}
}

// rvfAcceptanceOK is readAcceptance's shape check.
func rvfAcceptanceOK(value any) bool {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return false
	}
	for _, item := range list {
		c, _ := item.(ledger.Object)
		if text, ok := c.Get("clause").(string); !ok || text == "" {
			return false
		}
		tests, ok := c.Get("tests").([]any)
		if !ok || len(tests) == 0 {
			return false
		}
		for _, t := range tests {
			if text, ok := t.(string); !ok || text == "" {
				return false
			}
		}
	}
	return true
}

// rvfChildEnv is scrubbedEnv() plus exec.mjs's owner fields and run id.
func rvfChildEnv(args []string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	set := func(key, value string) {
		for i, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				env[i] = key + "=" + value
				return
			}
		}
		env = append(env, key+"="+value)
	}
	unset := func(key string) {
		out := env[:0]
		for _, kv := range env {
			if !strings.HasPrefix(kv, key+"=") {
				out = append(out, kv)
			}
		}
		env = out
	}
	set("CODE_FORGE_OWNER_PID", strconv.Itoa(os.Getpid()))
	// This survives run start's ordinary detached-worker owner scrub.
	if os.Getenv("CODE_FORGE_REVIEW_OWNER_PID") == "" {
		set("CODE_FORGE_REVIEW_OWNER_PID", strconv.Itoa(os.Getpid()))
		if token, _ := testslot.ProcessStart(os.Getpid()); token != "" {
			set("CODE_FORGE_REVIEW_OWNER_TOKEN", token)
		}
		if start := filelock.ProcessStartTime(os.Getpid()); start != nil {
			set("CODE_FORGE_REVIEW_OWNER_START_TIME", *start)
		}
	}
	if start := filelock.ProcessStartTime(os.Getpid()); start != nil {
		set("CODE_FORGE_OWNER_START_TIME", *start)
	} else {
		unset("CODE_FORGE_OWNER_START_TIME")
	}
	if _, has := os.LookupEnv("CODE_FORGE_RUN_ID"); !has {
		// process.argv's `--run <id>` (or `--run=<id>`) of this review
		var runID *string
		at := -1
		for i, a := range args {
			if a == "--run" {
				at = i
				break
			}
		}
		if at >= 0 {
			if at+1 < len(args) {
				runID = &args[at+1]
			}
		} else {
			for _, a := range args {
				if strings.HasPrefix(a, "--run=") {
					v := strings.TrimPrefix(a, "--run=")
					runID = &v
					break
				}
			}
		}
		if runID != nil && *runID != "" {
			set("CODE_FORGE_RUN_ID", *runID)
		}
	}
	return env
}

// rvfBlockID is `R-<UTC yyyymmdd-hhmmss>-<4 hex>`.
func rvfBlockID() string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return "R-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

type rvfResult struct {
	code     *int
	signal   string
	stdout   string
	stderr   string
	timedOut bool
}

// exitText is `${code ?? signal}`.
func (r rvfResult) exitText() string {
	if r.code != nil {
		return strconv.Itoa(*r.code)
	}
	if r.signal != "" {
		return r.signal
	}
	return "null"
}

var rvfSignalNames = map[syscall.Signal]string{
	syscall.SIGHUP: "SIGHUP", syscall.SIGINT: "SIGINT", syscall.SIGQUIT: "SIGQUIT", syscall.SIGILL: "SIGILL",
	syscall.SIGTRAP: "SIGTRAP", syscall.SIGABRT: "SIGABRT", syscall.SIGBUS: "SIGBUS", syscall.SIGFPE: "SIGFPE",
	syscall.SIGKILL: "SIGKILL", syscall.SIGUSR1: "SIGUSR1", syscall.SIGSEGV: "SIGSEGV", syscall.SIGUSR2: "SIGUSR2",
	syscall.SIGPIPE: "SIGPIPE", syscall.SIGALRM: "SIGALRM", syscall.SIGTERM: "SIGTERM",
}

func rvfSignalName(sig syscall.Signal) string {
	if name, ok := rvfSignalNames[sig]; ok {
		return name
	}
	return "SIG" + strconv.Itoa(int(sig))
}

type rvfFlow struct {
	in        rvfInput
	o         *runOut
	outMu     sync.Mutex
	mu        sync.Mutex
	live      map[int]bool
	abort     chan struct{}
	abortSig  string
	signals   int
	inCleanup bool
	started   bool
	blockOpen bool
	blockID   string
}

func (f *rvfFlow) note(s string) {
	f.outMu.Lock()
	defer f.outMu.Unlock()
	f.o.err("review: " + s + "\n")
}

// errQuiet writes s on stderr without making it the error log's message
// (B876: the provider's stderr lines and the next step; the log keeps the
// "unavailable" line). The caller holds outMu.
func (f *rvfFlow) errQuiet(s string) {
	if f.o.redact != nil {
		s = f.o.redact(s)
	}
	fmt.Fprint(safeStderr, s)
}

func (f *rvfFlow) aborted() bool {
	select {
	case <-f.abort:
		return true
	default:
		return false
	}
}

// exec is exec.mjs for one `code-forge` child: argv only, its own process
// group, stdin /dev/null, a pid-registry entry in this run root while it
// lives, SIGTERM to the group on timeout and SIGKILL 2 s later.
func (f *rvfFlow) exec(args []string, timeout time.Duration, env ...string) rvfResult {
	cmd := exec.Command(f.in.self, args...)
	cmd.Dir = f.in.root
	cmd.Env = append(slices.Clone(f.in.childEnv), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		return rvfResult{}
	}
	pid := cmd.Process.Pid
	f.mu.Lock()
	f.live[pid] = true
	f.mu.Unlock()
	registry := filepath.Join(f.in.tmp, "pids")
	registered := session.RegisterPid(registry, pid, f.in.self) == nil
	done := make(chan struct{})
	gosafe.Go("review-step-wait", func() { _ = cmd.Wait(); close(done) })
	timedOut := false
	timer := time.NewTimer(timeout)
	select {
	case <-done:
		timer.Stop()
	case <-timer.C:
		timedOut = true
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(rvfKillGrace):
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			<-done
		}
	}
	f.mu.Lock()
	delete(f.live, pid)
	f.mu.Unlock()
	if registered {
		_ = os.Remove(filepath.Join(registry, strconv.Itoa(pid)+".json"))
	}
	res := rvfResult{stdout: strings.ToValidUTF8(stdout.String(), "�"), stderr: strings.ToValidUTF8(stderr.String(), "�"), timedOut: timedOut}
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		res.signal = rvfSignalName(ws.Signal())
	} else {
		code := cmd.ProcessState.ExitCode()
		res.code = &code
	}
	return res
}

// rvfBatchFiles caps the paths of one batch child, far below any argv limit.
const rvfBatchFiles = 200

// enqueueBatch queues the files in one review-file child per rvfBatchFiles
// paths (B1233) instead of one child per file. It answers each file's stdout
// as the serial child would print it, with the queue root of its ticket; a
// file it does not answer (an older binary, a cut-short child) is left to the
// serial child.
func (f *rvfFlow) enqueueBatch(files []string, runID string) (map[string]reviewBatchLine, error) {
	answers := map[string]reviewBatchLine{}
	if len(files) < 2 {
		return answers, nil
	}
	for start := 0; start < len(files); start += rvfBatchFiles {
		chunk := files[start:min(start+rvfBatchFiles, len(files))]
		if len(chunk) < 2 {
			break
		}
		args := append(append([]string{"review-file"}, chunk...), "--block", f.blockID, "--run", runID)
		res, err := f.cf(args, rvfStepTimeout+time.Duration(len(chunk))*time.Second, reviewBatchEnv+"="+f.blockID)
		if err != nil {
			return nil, err
		}
		want := map[string]bool{}
		for _, file := range chunk {
			want[file] = true
		}
		for _, line := range strings.Split(res.stdout, "\n") {
			var got reviewBatchLine
			if json.Unmarshal([]byte(line), &got) != nil || !want[got.File] {
				continue
			}
			answers[got.File] = got
		}
	}
	return answers, nil
}

// cf runs one flow step, cut short by the first signal.
func (f *rvfFlow) cf(args []string, timeout time.Duration, env ...string) (rvfResult, error) {
	if f.aborted() {
		return rvfResult{}, errRvfInterrupted
	}
	ch := make(chan rvfResult, 1)
	gosafe.Go("review-step", func() { ch <- f.exec(args, timeout, env...) })
	select {
	case res := <-ch:
		if f.aborted() {
			return rvfResult{}, errRvfInterrupted
		}
		return res, nil
	case <-f.abort:
		return rvfResult{}, errRvfInterrupted
	}
}

type rvfStepError struct{ message string }

func (e *rvfStepError) Error() string { return e.message }

// must is review.mjs must(): a nonzero exit fails the flow.
func rvfMust(res rvfResult, what string) error {
	if res.code != nil && *res.code == 0 {
		return nil
	}
	text := res.stderr
	if text == "" {
		text = res.stdout
	}
	lines := strings.Split(runJSTrim(text), "\n")
	return &rvfStepError{what + " exited " + res.exitText() + ": " + lines[len(lines)-1]}
}

// rvfLastJSON is lastJSON: the last line of the trimmed text as JSON, or nil.
func rvfLastJSON(text string) any {
	lines := strings.Split(runJSTrim(text), "\n")
	v, err := ledger.DecodeValue([]byte(lines[len(lines)-1]))
	if err != nil {
		return nil
	}
	return v
}

// rvfQueueExclusion accepts the structured exclusion dialect and the exact
// single-file enqueue message (also carried inside a batch's stdout).
// Other missing-ticket answers remain refusals.
func rvfQueueExclusion(file, stdout string, answer any) (string, bool) {
	if status, _ := rvfGet(answer, "status"); status == "excluded" {
		if reason, ok := rvfGet(answer, "reason"); ok && runTruthy(reason) {
			return runJSString(reason), true
		}
		if rule, ok := rvfGet(answer, "rule"); ok && runTruthy(rule) {
			return "review.exclude " + runJSString(rule), true
		}
		return "excluded", true
	}
	if answer == nil {
		text := strings.TrimSpace(stdout)
		const prefix = "not reviewed (review.exclude "
		suffix := "): " + file
		if strings.HasPrefix(text, prefix) && strings.HasSuffix(text, suffix) {
			rule := strings.TrimSuffix(strings.TrimPrefix(text, prefix), suffix)
			if rule != "" && !strings.ContainsAny(rule, "\r\n") {
				return "review.exclude " + rule, true
			}
		}
	}
	return "", false
}

// rvfGet is `v?.[key]`: the value and whether the property exists.
func rvfGet(v any, key string) (any, bool) {
	o, ok := v.(ledger.Object)
	if !ok {
		return nil, false
	}
	for _, field := range o {
		if field.Key == key {
			return field.Value, true
		}
	}
	return nil, false
}

// rvfCoalesce is `a ?? b ?? …` over properties (nil = null or absent).
func rvfCoalesce(v any, keys []string, fallback any) any {
	for _, key := range keys {
		if value, _ := rvfGet(v, key); value != nil {
			return value
		}
	}
	return fallback
}

// rvfTemplate is `${value}` for a property read.
func rvfTemplate(v any, present bool) string {
	if !present {
		return "undefined"
	}
	return runJSString(v)
}

type rvfOutcome struct {
	file, result string
	reason       *string
	findings     []any
	size         bool
	tokensIn     any // float64 or nil
	budget       any
	section      *string
	// B876: why a provider gave no answer (stderr lines or the exit detail)
	why []string
	// B1380: git-ignored files the reviewer read as context only
	// ("path sha256:<12 hex>")
	ignored []string
}

func (o rvfOutcome) object() ledger.Object {
	var reason any
	if o.reason != nil {
		reason = *o.reason
	}
	findings := o.findings
	if findings == nil {
		findings = []any{}
	}
	obj := ledger.Object{{Key: "file", Value: o.file}, {Key: "result", Value: o.result}, {Key: "reason", Value: reason}, {Key: "findings", Value: findings}}
	if o.size {
		obj = append(obj, ledger.Field{Key: "tokens_in", Value: o.tokensIn}, ledger.Field{Key: "budget", Value: o.budget})
		if o.section != nil {
			obj = append(obj, ledger.Field{Key: "section", Value: *o.section})
		}
	}
	if len(o.ignored) > 0 {
		list := make([]any, 0, len(o.ignored))
		for _, f := range o.ignored {
			list = append(list, f)
		}
		obj = append(obj, ledger.Field{Key: "ignored_context", Value: list})
	}
	return obj
}

// rvfIgnoredNote starts the note for each git-ignored file a review read
// as context (B1380); the pre-push hook repeats lines that hold it.
const rvfIgnoredNote = "note: read git-ignored context file "

// rvfIgnoredContext lists the git-ignored files the review's sessions read as
// context only (B1380: needs_file_ignored), once each, in order.
func rvfIgnoredContext(waited any) []string {
	r, _ := rvfGet(waited, "result")
	sessions, _ := rvfGet(r, "sessions")
	list, _ := sessions.([]any)
	var out []string
	seen := map[string]bool{}
	for _, s := range list {
		files, _ := rvfGet(s, "needs_file_ignored")
		names, _ := files.([]any)
		for _, n := range names {
			if text, ok := n.(string); ok && text != "" && !seen[text] {
				seen[text] = true
				out = append(out, text)
			}
		}
	}
	return out
}

// rvfClassify is classify(file, waited), with the git-ignored context files
// the review read (B1380).
func rvfClassify(file string, waited any) rvfOutcome {
	o := rvfClassifyResult(file, waited)
	o.ignored = rvfIgnoredContext(waited)
	return o
}

func rvfClassifyResult(file string, waited any) rvfOutcome {
	findings := []any{}
	if list, ok := rvfCoalesce(waited, []string{"fix_list"}, nil).([]any); ok {
		findings = list
	}
	out := func(result string, reason *string) rvfOutcome {
		return rvfOutcome{file: file, result: result, reason: reason, findings: findings}
	}
	str := func(s string) *string { return &s }
	if !runTruthy(waited) {
		return out("unavailable", str("no answer"))
	}
	status, _ := rvfGet(waited, "status")
	if status == "pending" {
		return out("stopped", str("timeout"))
	}
	if status != "done" {
		return out("unavailable", str(runJSString(rvfCoalesce(waited, []string{"reason", "status"}, "no answer"))))
	}
	r, _ := rvfGet(waited, "result")
	if _, isObject := r.(ledger.Object); !runTruthy(r) || !isObject {
		if _, isArray := r.([]any); !isArray {
			return out("unavailable", str("unreadable result"))
		}
	}
	if approved, _ := rvfGet(r, "approved"); approved == true {
		return out("approved", nil)
	}
	rStatus, _ := rvfGet(r, "status")
	if rStatus == "no_change" {
		return out("unchanged", nil)
	}
	fin := func(key string) any {
		v, _ := rvfGet(r, key)
		if n, ok := v.(float64); ok && !math.IsInf(n, 0) && !math.IsNaN(n) {
			return n
		}
		return nil
	}
	withSize := func(o rvfOutcome) rvfOutcome {
		o.size, o.tokensIn, o.budget = true, fin("tokens_in"), fin("budget")
		if section, ok := rvfCoalesce(r, []string{"section"}, nil).(string); ok {
			o.section = &section
		}
		return o
	}
	if rStatus == "stopped" {
		o := out("stopped", str(runJSString(rvfCoalesce(r, []string{"stopped"}, "stopped"))))
		if stopped, _ := rvfGet(r, "stopped"); stopped == "split_required" {
			o = withSize(o)
		}
		return o
	}
	if rStatus == "split_required" {
		return withSize(out("stopped", str("split_required")))
	}
	if rStatus == "reviewed" && len(findings) > 0 {
		return out("findings", nil)
	}
	reason := runJSString(rvfCoalesce(r, []string{"reason", "status"}, "not approved"))
	// B1196: a context file the reviewer could not read names its path.
	if message, _ := rvfGet(r, "message"); reason == "context-unreadable" {
		if text, _ := message.(string); text != "" {
			reason += " (" + text + ")"
		}
	}
	o := out("unavailable", str(reason))
	o.why = rvfProviderWhy(r)
	return o
}

// rvfProviderWhy is the provider's side of an unavailable review (B876):
// the stderr lines of the last session that ended on an exit or a timeout,
// or its detail and that the CLI printed nothing.
func rvfProviderWhy(r any) []string {
	sessions, _ := rvfGet(r, "sessions")
	list, _ := sessions.([]any)
	for i := len(list) - 1; i >= 0; i-- {
		reason, _ := rvfGet(list[i], "reason")
		if reason != "exit" && reason != "timeout" {
			continue
		}
		tail, _ := rvfGet(list[i], "stderr_tail")
		if text, _ := tail.(string); text != "" {
			var why []string
			for _, line := range strings.Split(text, "\n") {
				why = append(why, "provider stderr: "+line)
			}
			return why
		}
		detail, _ := rvfGet(list[i], "detail")
		if text, _ := detail.(string); text != "" {
			return []string{text + "; the provider CLI printed nothing on stderr"}
		}
		return nil
	}
	return nil
}

func rvfPlural(n int, word string) string {
	if n == 1 {
		return strconv.Itoa(n) + " " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// rvfLabel is label(o).
func rvfLabel(o rvfOutcome) string {
	if o.result == "findings" {
		return rvfPlural(len(o.findings), "finding")
	}
	reason := "null"
	if o.reason != nil {
		reason = *o.reason
	}
	_, tokensOK := o.tokensIn.(float64)
	_, budgetOK := o.budget.(float64)
	if o.result == "stopped" && reason == "split_required" && tokensOK && budgetOK {
		section := ""
		if o.section != nil && *o.section != "" {
			section = "; section " + reviewQuote(*o.section)
		}
		return o.result + ": " + reason + " (~" + runNumber(o.tokensIn) + " tokens, budget " + runNumber(o.budget) + section + ")"
	}
	if o.result == "stopped" || o.result == "unavailable" {
		return o.result + ": " + reason
	}
	return o.result
}

type rvfTotals struct{ files, approved, unchanged, withFindings, findings, stopped, unavailable int }

func rvfCount(outcomes []rvfOutcome) rvfTotals {
	t := rvfTotals{files: len(outcomes)}
	for _, o := range outcomes {
		switch o.result {
		case "approved":
			t.approved++
		case "unchanged":
			t.unchanged++
		case "findings":
			t.withFindings++
			t.findings += len(o.findings)
		case "stopped":
			t.stopped++
		case "unavailable":
			t.unavailable++
		}
	}
	return t
}

func (t rvfTotals) object() ledger.Object {
	return ledger.Object{{Key: "files", Value: t.files}, {Key: "approved", Value: t.approved}, {Key: "unchanged", Value: t.unchanged},
		{Key: "with_findings", Value: t.withFindings}, {Key: "findings", Value: t.findings}, {Key: "stopped", Value: t.stopped}, {Key: "unavailable", Value: t.unavailable}}
}

// rvfVerdict is the review's ok (B970): true only when every file was
// approved by a review of this run. A file the worker answered no_change
// ("unchanged") had no reviewer session, so it was not reviewed and makes
// ok false; notReviewed names those files.
func rvfVerdict(outcomes []rvfOutcome) (bool, []string) {
	ok := true
	notReviewed := []string{}
	for _, o := range outcomes {
		if o.result != "approved" {
			ok = false
		}
		if o.result == "unchanged" {
			notReviewed = append(notReviewed, o.file)
		}
	}
	return ok, notReviewed
}

func rvfUTF16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// rvfSortJS is Array.prototype.sort(): UTF-16 code unit order.
func rvfSortJS(list []string) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := utf16.Encode([]rune(list[i])), utf16.Encode([]rune(list[j]))
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return len(a) < len(b)
	})
}

// rvfRenderText is renderText(outcomes).
func rvfRenderText(outcomes []rvfOutcome) string {
	width := 0
	for _, o := range outcomes {
		if n := rvfUTF16Len(o.file); n > width {
			width = n
		}
	}
	lines := []string{}
	for _, o := range outcomes {
		lines = append(lines, o.file+strings.Repeat(" ", width-rvfUTF16Len(o.file))+"  "+rvfLabel(o))
	}
	for _, o := range outcomes {
		if o.result == "approved" || o.result == "unchanged" || len(o.findings) == 0 {
			continue
		}
		lines = append(lines, "", "fix list: "+o.file)
		for _, item := range o.findings {
			field := func(key string) string { v, ok := rvfGet(item, key); return rvfTemplate(v, ok) }
			lines = append(lines, "  "+field("id")+" · "+field("severity")+" · lines "+field("lines"), "    claim: "+field("claim"), "    fix:   "+field("fix"))
		}
	}
	t := rvfCount(outcomes)
	unchanged := ""
	if t.unchanged > 0 {
		unchanged = " · " + strconv.Itoa(t.unchanged) + " unchanged"
	}
	files := "file"
	if t.files != 1 {
		files = "files"
	}
	lines = append(lines, "", "totals: "+strconv.Itoa(t.files)+" "+files+" · "+strconv.Itoa(t.approved)+" approved · "+strconv.Itoa(t.withFindings)+
		" with findings ("+rvfPlural(t.findings, "finding")+") · "+strconv.Itoa(t.stopped)+" stopped · "+strconv.Itoa(t.unavailable)+" unavailable"+unchanged)
	return strings.Join(lines, "\n") + "\n"
}

// rvfRun is runReview from the run on: the flow, its cleanup and the signals.
func rvfRun(in rvfInput, o *runOut) int {
	f := &rvfFlow{in: in, o: o, live: map[int]bool{}, abort: make(chan struct{})}
	for _, s := range in.skipped {
		f.note("skipped " + s.file + " (" + s.reason + ")")
	}
	for _, n := range in.contextNotes {
		f.note(n)
	}
	gen := in.blockIDGenerator
	if gen == nil {
		gen = rvfBlockID
	}
	f.blockID = gen()

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	stopSignals := make(chan struct{})
	signalsDone := make(chan struct{})
	gosafe.Go("review-signals", func() {
		defer close(signalsDone)
		for {
			select {
			case <-stopSignals:
				return
			case s := <-sigs:
				f.onSignal(s.(syscall.Signal))
			}
		}
	})

	code := 1
	if err := f.flow(&code); err != nil {
		if errors.Is(err, errRvfInterrupted) {
			f.mu.Lock()
			name := f.abortSig
			f.mu.Unlock()
			f.note("interrupted by " + name + "; stopping the review")
		} else {
			f.note("failed: " + err.Error())
		}
		code = 1
	}
	f.cleanup()
	signal.Stop(sigs)
	close(stopSignals)
	<-signalsDone
	if err := os.RemoveAll(in.tmp); err != nil {
		f.note("temp root not removed: " + contextpack.NodeError(err))
	}
	return code
}

// onSignal is review.mjs onSignal plus exec.mjs's forwarding of the signal
// to every live child group.
func (f *rvfFlow) onSignal(sig syscall.Signal) {
	f.mu.Lock()
	groups := []int{}
	for pid := range f.live {
		groups = append(groups, pid)
	}
	f.mu.Unlock()
	for _, pid := range groups {
		_ = syscall.Kill(-pid, sig)
	}
	name := rvfSignalName(sig)
	if sig == syscall.SIGHUP {
		// exec.mjs re-raises a signal no other listener handles
		if len(groups) > 0 {
			signal.Reset(syscall.SIGHUP)
			_ = syscall.Kill(os.Getpid(), syscall.SIGHUP)
		}
		return
	}
	f.mu.Lock()
	f.signals++
	n, inCleanup := f.signals, f.inCleanup
	f.mu.Unlock()
	if n == 1 {
		if inCleanup {
			f.note(name + " during cleanup: finishing it (a second " + name + " exits at once)")
			return
		}
		for _, pid := range groups {
			if syscall.Kill(-pid, syscall.SIGTERM) != nil {
				_ = syscall.Kill(pid, syscall.SIGTERM)
			}
		}
		f.mu.Lock()
		f.abortSig = name
		f.mu.Unlock()
		close(f.abort)
	} else if n == 2 {
		go f.hardExit(name)
	}
}

// hardExit is the second signal: a quick block stop, run end and reap, then exit 1.
func (f *rvfFlow) hardExit(name string) {
	f.note("second " + name + ": ending the run and exiting now")
	f.mu.Lock()
	blockOpen, started := f.blockOpen, f.started
	f.mu.Unlock()
	if blockOpen {
		f.exec([]string{"block", "stop", f.blockID, "--run", f.in.runID, "--reason", "review only: interrupted"}, 10*time.Second)
	}
	if started && !f.in.keepRun {
		f.exec([]string{"run", "end", "--run", f.in.runID}, 10*time.Second)
		rvfReapWorkers(f.in.home, f.in.root, f.in.runID)
	}
	_ = os.RemoveAll(f.in.tmp)
	os.Exit(1)
}

func (f *rvfFlow) flow(code *int) error {
	in := f.in
	acceptance := in.acceptance
	if acceptance == "" {
		clause := rvfDefaultClause
		if in.intent != nil {
			clause = *in.intent
		}
		acceptance = filepath.Join(in.tmp, "acceptance.json")
		data, _ := ledger.Stringify([]any{ledger.Object{{Key: "clause", Value: clause}, {Key: "tests", Value: []any{"review-only"}}}}, false)
		if err := os.WriteFile(acceptance, data, 0o600); err != nil {
			return errors.New(contextpack.NodeError(err))
		}
	}
	reused := ""
	if in.reuse {
		reused = " (reused)"
	}
	files := rvfPlural(len(in.files), "file")
	f.note("base " + in.base[:12] + " (" + in.baseFrom + ") · " + files + " · run " + in.runID + reused)
	if !in.reuse {
		f.mu.Lock()
		f.started = true
		f.mu.Unlock()
		res, err := f.startRun()
		if err != nil {
			return err
		}
		if err := rvfMust(res, "run start"); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.blockOpen = true
	f.mu.Unlock()
	// B1222: a review-only block never gets a proof.isolation worktree; the
	// reviewer reads the content under review (the working tree, or the
	// staged snapshot) and no worktree or forge branch is left behind.
	res, err := f.cf(append([]string{"block", "open", f.blockID, "--run", in.runID, "--level", "L2", "--base", in.base, "--acceptance", acceptance, "--owned"}, in.files...), rvfStepTimeout, reviewOnlyBlockEnv+"="+f.blockID)
	if err != nil {
		return err
	}
	if err := rvfMust(res, "block open"); err != nil {
		return err
	}
	type queued struct {
		file   string
		ticket string
		has    bool
		answer any
		root   string // the queue root the batch wrote the ticket under, or ""
	}
	queue := []queued{}
	batched, err := f.enqueueBatch(in.files, in.runID)
	if err != nil {
		return err
	}
	for _, file := range in.files {
		line, ok := batched[file]
		stdout, root, exitCode := line.Stdout, line.Root, line.Code
		if !ok {
			// Not answered by the batch: the serial child, as before.
			res, err := f.cf([]string{"review-file", file, "--block", f.blockID, "--run", in.runID}, rvfStepTimeout)
			if err != nil {
				return err
			}
			stdout = res.stdout
			exitCode = -1
			if res.code != nil {
				exitCode = *res.code
			}
		}
		answer := rvfLastJSON(stdout)
		ticket, has := rvfCoalesce(answer, []string{"ticket"}, nil).(string)
		if !has && exitCode == 0 {
			if reason, excluded := rvfQueueExclusion(file, stdout, answer); excluded {
				in.skipped = append(in.skipped, reviewSkip{file: file, reason: reason})
				f.note("skipped " + file + " (" + reason + ")")
				continue
			}
		}
		queue = append(queue, queued{file, ticket, has, answer, root})
	}
	start := rvfNow()
	deadline := start.Add(rvfLimit(in.maxS))
	outcomes := make([]rvfOutcome, len(queue))
	errs := make([]error, len(queue))
	finish := func(i int, o rvfOutcome) {
		outcomes[i] = o
		f.outMu.Lock()
		defer f.outMu.Unlock()
		f.o.err("review: " + o.file + "  " + rvfLabel(o) + "\n")
		for _, read := range o.ignored {
			f.o.err("review: " + o.file + "  " + rvfIgnoredNote + read + " (context.readable_ignored; context only, not reviewed)\n")
		}
		for _, line := range o.why {
			f.errQuiet("review: " + o.file + "  " + line + "\n")
		}
	}
	for i, q := range queue {
		if !q.has {
			finish(i, rvfClassify(q.file, ledger.Object{
				{Key: "status", Value: rvfCoalesce(q.answer, []string{"status"}, "refused")},
				{Key: "reason", Value: rvfCoalesce(q.answer, []string{"reason", "status"}, "not queued")},
			}))
		}
	}
	// B1233 fix 1: the tickets the batch queued are waited for here, in this
	// process, not by one `review-file --wait` child each. A ticket this wait
	// cannot settle the way the child would (no batch root, a result it does
	// not read, a worker that is down) goes to its child, as before.
	waits := []rvfTicketWait{}
	for i, q := range queue {
		if q.has && q.root != "" {
			waits = append(waits, rvfTicketWait{index: i, file: q.file, ticket: q.ticket, root: q.root})
		}
	}
	rest, err := f.waitInProcess(waits, deadline, finish)
	if err != nil {
		f.noteSleep(start)
		return err
	}
	toChild := map[int]bool{}
	for _, i := range rest {
		toChild[i] = true
	}
	inProcess := map[int]bool{}
	for _, w := range waits {
		inProcess[w.index] = !toChild[w.index]
	}
	slots := make(chan struct{}, rvfMaxWaiters)
	var wg sync.WaitGroup
	for i, q := range queue {
		if !q.has || inProcess[i] {
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		gosafe.Go("review-wait", func() {
			defer wg.Done()
			defer func() { <-slots }()
			left := deadline.Sub(rvfNow())
			if left <= 0 {
				finish(i, rvfClassify(q.file, ledger.Object{{Key: "status", Value: "pending"}}))
				return
			}
			secs := int64((left + time.Second - 1) / time.Second)
			res, err := f.cf([]string{"review-file", "--wait", q.ticket, "--max", strconv.FormatInt(secs, 10) + "s"}, left+60*time.Second)
			if err != nil {
				errs[i] = err
				return
			}
			finish(i, rvfClassify(q.file, rvfLastJSON(res.stdout)))
		})
	}
	wg.Wait()
	f.noteSleep(start)
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	allOK, notReviewed := rvfVerdict(outcomes)
	if len(notReviewed) > 0 {
		f.note("not reviewed: no change against the base, so no reviewer read " + strings.Join(notReviewed, ", ") + "; ok is false")
	}
	*code = 1
	if allOK {
		*code = 0
	}
	f.outMu.Lock()
	defer f.outMu.Unlock()
	if in.json {
		list := []any{}
		for _, o := range outcomes {
			list = append(list, o.object())
		}
		skipped := []any{}
		for _, s := range in.skipped {
			skipped = append(skipped, ledger.Object{{Key: "file", Value: s.file}, {Key: "reason", Value: s.reason}})
		}
		doc := ledger.Object{{Key: "ok", Value: allOK}, {Key: "base", Value: in.base}, {Key: "base_from", Value: in.baseFrom},
			{Key: "run", Value: in.runID}, {Key: "block", Value: f.blockID}, {Key: "files", Value: list},
			{Key: "skipped", Value: skipped}, {Key: "totals", Value: rvfCount(outcomes).object()}}
		text, _ := ledger.Stringify(doc, false)
		f.o.out(string(text) + "\n")
	} else {
		f.o.out(rvfRenderText(outcomes))
	}
	for _, o := range outcomes {
		if len(o.why) > 0 {
			f.errQuiet(refusalNext(providerExitNext))
			break
		}
	}
	return nil
}

// rvfLimit is --max as a duration; reviewMaxRe keeps it under 1,000,000 s.
func rvfLimit(maxS float64) time.Duration { return time.Duration(maxS * float64(time.Second)) }

// noteSleep names, at the end of a wait that began at start, a sleep of more
// than a minute: the wall time that passed less the awake time (B1397). A
// wall clock set ahead by hand looks the same; one set back prints nothing.
// The error log keeps the review's own message.
func (f *rvfFlow) noteSleep(start time.Time) {
	now := rvfNow()
	slept := now.Round(0).Sub(start.Round(0)) - now.Sub(start)
	if slept > time.Minute {
		f.outMu.Lock()
		defer f.outMu.Unlock()
		f.errQuiet(fmt.Sprintf("review: this computer slept %.0f s during this review (or its clock was set ahead); sleep does not count against --max\n", slept.Seconds()))
	}
}

// rvfTicketWait is one queued ticket the flow waits for in process.
type rvfTicketWait struct {
	index              int
	file, ticket, root string
}

// rvfWaitPause is the in-process wait's poll interval, the child's 200 ms.
var rvfWaitPause = 200 * time.Millisecond

// waitInProcess is `review-file --wait` for every ticket at once, inside
// this process (B1233 fix 1): each round reads the done markers, then checks
// the worker once for all tickets. A settled ticket gets the exact object the
// child prints, through the same JSON round trip, so rvfClassify and the
// result JSON are unchanged. It returns the tickets left to a child: a result
// or worker file the child would hand over, or a worker that is down twice
// in a row (the child heals it once or reports worker_down).
func (f *rvfFlow) waitInProcess(waits []rvfTicketWait, deadline time.Time, finish func(int, rvfOutcome)) ([]int, error) {
	if len(waits) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gosafe.Go("review-wait-abort", func() {
		select {
		case <-f.abort:
			cancel()
		case <-ctx.Done():
		}
	})
	settle := func(w rvfTicketWait, out ledger.Object) bool {
		data, err := ledger.Stringify(out, false)
		if err != nil {
			return false
		}
		finish(w.index, rvfClassify(w.file, rvfLastJSON(string(data))))
		return true
	}
	rest := []int{}
	if !rvfNow().Before(deadline) {
		// Past the deadline before any wait: what the flow reported before.
		for _, w := range waits {
			finish(w.index, rvfClassify(w.file, ledger.Object{{Key: "status", Value: "pending"}}))
		}
		return rest, nil
	}
	byRoot := map[string][]rvfTicketWait{}
	roots := []string{}
	for _, w := range waits {
		if _, seen := byRoot[w.root]; !seen {
			roots = append(roots, w.root)
		}
		byRoot[w.root] = append(byRoot[w.root], w)
	}
	for _, root := range roots {
		pending := byRoot[root]
		down := 0
		for len(pending) > 0 {
			if f.aborted() {
				return nil, errRvfInterrupted
			}
			next := []rvfTicketWait{}
			for _, w := range pending {
				marker := filepath.Join(root, ".code-forge", "queue", w.ticket+".done")
				if _, err := os.Stat(marker); err != nil {
					next = append(next, w)
					continue
				}
				result, matched := reviewWaitResult(root, marker)
				out := ledger.Object{{Key: "ticket", Value: w.ticket}, {Key: "status", Value: "done"}, {Key: "result", Value: result}}
				if !matched || !reviewWaitSummary(&out, result) || !settle(w, out) {
					rest = append(rest, w.index)
				}
			}
			pending = next
			if len(pending) == 0 {
				break
			}
			live, matched := reviewWaitLive(ctx, root, deadline)
			if f.aborted() {
				return nil, errRvfInterrupted
			}
			if live {
				down = 0
			} else {
				down++
			}
			if !matched || down >= 2 {
				for _, w := range pending {
					rest = append(rest, w.index)
				}
				break
			}
			if !rvfNow().Before(deadline) && down == 0 {
				for _, w := range pending {
					if !settle(w, ledger.Object{{Key: "ticket", Value: w.ticket}, {Key: "status", Value: "pending"}, {Key: "reason", Value: "wait_timeout"}}) {
						rest = append(rest, w.index)
					}
				}
				break
			}
			pause := rvfWaitPause
			if left := deadline.Sub(rvfNow()); down == 0 && left < pause {
				pause = max(0, left)
			}
			timer := time.NewTimer(pause)
			select {
			case <-f.abort:
				timer.Stop()
				return nil, errRvfInterrupted
			case <-timer.C:
			}
		}
	}
	return rest, nil
}

// B997: a repository has one live worker, serving one run, so a second
// `review` started while another one runs had its `run start` refused
// ("run <r> still has a live worker ... nothing was recorded") and failed.
// startRun queues instead: while the live worker belongs to another
// review-made run (r-<date>-<time>-<hex>, which ends with its review), it
// waits and starts again, up to the --max deadline. A worker of any other
// run (a lane's run that stays up) refuses at once, as before.
//
// B1225: the other worker can also register after the check that records
// nothing. The launch then fails with this run already on disk (its record and
// signed rows), so the same start would refuse for ever: the next tries start
// the worker of this run with --reattach, which has its own words for the wait.
var (
	rvfBusyRunRe   = regexp.MustCompile(`run (r-[0-9]{8}-[0-9]{6}-[0-9a-f]+) still has a live worker \(pid ([0-9]+)\)`)
	rvfBusyAgainRe = regexp.MustCompile(`the live worker serves run r-[0-9]{8}-[0-9]{6}-[0-9a-f]+\s|review\.workers limit [0-9]+ reached`)
	rvfQueuePoll   = 500 * time.Millisecond
	rvfQueueSleep  = time.Sleep
)

func (f *rvfFlow) startRun() (rvfResult, error) {
	start := rvfNow()
	deadline := start.Add(rvfLimit(f.in.maxS))
	defer f.noteSleep(start)
	args := []string{"run", "start", "--cwd", f.in.root, "--run", f.in.runID}
	reattach, noted := false, false
	var refused rvfResult // the last refusal that names the run and its worker
	for {
		res, err := f.cf(args, rvfStepTimeout)
		if err != nil || res.code == nil || *res.code == 0 {
			return res, err
		}
		busy := rvfBusyRunRe.FindStringSubmatch(res.stderr)
		if busy != nil && busy[1] != f.in.runID {
			refused = res
			if !reattach && !strings.Contains(res.stderr, "nothing was recorded") {
				reattach = true
				args = []string{"run", "start", "--reattach", "--run", f.in.runID}
			}
		} else if !reattach || !rvfBusyAgainRe.MatchString(res.stderr) {
			return res, err
		}
		if !rvfNow().Before(deadline) || f.aborted() {
			return refused, nil
		}
		if !noted {
			noted = true
			f.note("waiting for review run " + busy[1] + " to end: its worker (pid " + busy[2] + ") is this repository's one live worker")
		}
		rvfQueueSleep(rvfQueuePoll)
	}
}

// cleanup is runReview's finally: block stop, run end and the worker reap,
// each step independent; the review's exit code stays its own.
func (f *rvfFlow) cleanup() {
	f.mu.Lock()
	f.inCleanup = true
	blockOpen, started := f.blockOpen, f.started
	f.mu.Unlock()
	step := func(args []string) rvfResult {
		res := f.exec(args, 60*time.Second)
		f.mu.Lock()
		signals := f.signals
		f.mu.Unlock()
		if res.code == nil && res.signal != "" && !res.timedOut && signals > 0 {
			return f.exec(args, 60*time.Second)
		}
		return res
	}
	in := f.in
	if blockOpen {
		stopped := step([]string{"block", "stop", f.blockID, "--run", in.runID, "--reason", "review only: never closed, no proof"})
		if stopped.code == nil || *stopped.code != 0 {
			f.note("block stop exited " + stopped.exitText())
		}
	}
	if started && !in.keepRun {
		ended := step([]string{"run", "end", "--run", in.runID})
		if ended.code == nil || *ended.code != 0 {
			f.note("run end exited " + ended.exitText() + ": " + runJSTrim(ended.stderr))
		}
		rvfReapWorkers(in.home, in.root, in.runID)
	} else if started {
		f.note("run " + in.runID + " kept (--keep-run): reuse it with --run " + in.runID + "; end it with `code-forge run end --run " + in.runID + "`")
	}
}

type rvfWorker struct {
	pid  int
	same func() (bool, string)
}

// rvfReapWorkers is reapWorkers: this run's worker (the pin in the run
// record, the queue's announcement) gets SIGTERM, 5 s, then SIGKILL to its
// group, each only while rwlMaySignal allows it.
func rvfReapWorkers(home, root, runID string) int {
	found := []rvfWorker{}
	if record, err := state.ReadRun(home, runID); err == nil {
		pin, _ := record.Get("worker").(ledger.Object)
		if pid, ok := pin.Get("pid").(float64); ok && pid == math.Trunc(pid) && pid > 1 && pid <= math.MaxInt32 {
			found = append(found, rvfWorker{int(pid), func() (bool, string) {
				return rwlMaySignal(pid, pin.Get("start_token"), pin.Get("started_at"), runID)
			}})
		}
	}
	if w, ok := runLiveWorker(root, 0, false); ok && w != nil && w.Get("run") == runID {
		pid, _ := w.Get("pid").(float64)
		dup := false
		for _, x := range found {
			if float64(x.pid) == pid {
				dup = true
			}
		}
		if !dup && pid > 1 && pid == math.Trunc(pid) && pid <= math.MaxInt32 {
			found = append(found, rvfWorker{int(pid), func() (bool, string) {
				return rwlMaySignal(pid, w.Get("start_token"), w.Get("start_time"), runID)
			}})
		}
	}
	killed := 0
	for _, w := range found {
		if !runAlive(float64(w.pid)) {
			continue
		}
		if ours, left := w.same(); !ours {
			if left != "" {
				fmt.Fprintln(safeStderr, "review: "+left)
			}
			continue
		}
		if procguard.Kill(w.pid, syscall.SIGTERM) != nil {
			continue
		}
		until := time.Now().Add(5 * time.Second)
		for runAlive(float64(w.pid)) && time.Now().Before(until) {
			time.Sleep(100 * time.Millisecond)
		}
		if ours, _ := w.same(); ours && runAlive(float64(w.pid)) {
			if procguard.Kill(-w.pid, syscall.SIGKILL) != nil {
				_ = procguard.Kill(w.pid, syscall.SIGKILL)
			}
			killed++
		}
	}
	return killed
}
