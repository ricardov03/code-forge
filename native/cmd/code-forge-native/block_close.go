package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/daemonclient"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/humancheck"
	"github.com/ricardov03/code-forge/native/jsonx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/runstatus"
	"github.com/ricardov03/code-forge/native/sensitivepaths"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testslot"
	"github.com/ricardov03/code-forge/native/ticket"
)

func init() { blockSubs["close"] = runBlockClose }

// ready stays with Node: a preview collects fatal and nonfatal blockers together,
// whereas a real close stops immediately on a failed pin or tampered gate row.
func runBlockClose(args []string) int {
	// B622: --dry-run previews the close in Go and never hands over.
	if rest, dry, message := dryRunArgs(args); message != "" {
		fmt.Fprintln(safeStderr, "block close:", message)
		return 2
	} else if dry {
		// B744: Node's close has no --dry-run; with --decide (a Node close
		// flag) Go prints Node's parse error and logs it as Node does.
		if flags, _, message := closeFlags(rest); message == "" && flags["decide"] == true {
			before := gatesBreadcrumbName("block close")
			text := `block close: unknown flag "--dry-run"`
			fmt.Fprintln(safeStderr, text)
			nativeVerbFailure("block", "close", args, 2, text, before)
			return 2
		}
		return closeDryRun(rest)
	}
	return closeWithFlags(args)
}

// Preflight returns its reason to the caller, which records only the final
// whole-command handover. Shared land preflights keep their existing sentinel.
func blockCloseStepWithReason(args []string, step *landStep, handover *handoverReason, endHook ...*func()) int {
	return blockCloseHumanStep(args, step, handover, false, endHook...)
}

func blockCloseHumanStep(args []string, step *landStep, handover *handoverReason, confirmed bool, endHook ...*func()) int {
	return blockCloseReviewedStep(args, step, handover, confirmed, nil, endHook...)
}

func blockCloseReviewedStep(args []string, step *landStep, handover *handoverReason, confirmed bool, waited closeReviewWait, endHook ...*func()) int {
	stdout, stderr := step.writers()

	original := append([]string{"close"}, args...)
	var expiryOnFailure func()
	fallback := func(reason handoverReason) int {
		if waited != nil {
			fmt.Fprintln(stderr, "block close: review_pending: state changed while waiting for reviews; close again")
			return 1
		}
		if handover != nil {
			*handover = reason
		}
		if confirmed || step != nil {
			return landHandover
		}
		return blockHandover(original, reason)
	}
	fail := func(err error) int {
		if step != nil && step.dry != nil {
			// B622: a dry run reports a refusal as a blocker; usage stays exit 2.
			if code, ok := step.dry.refusal(err, stderr); ok {
				return code
			}
		}
		// B451: a filesystem error prints in Node's errno form; the caller logs it.
		// Node runs the expiry check before every close, so any refusal follows it.
		if expiryOnFailure != nil {
			expiryOnFailure()
		}
		var se *state.Error
		if !errors.As(err, &se) {
			fmt.Fprintln(stderr, "block close:", blockIOMessage(err))
			return 1
		}
		fmt.Fprintln(stderr, "block close:", err)
		if se.Code == "usage" {
			return 2
		}
		return 1
	}
	usage := func(text string) int { return fail(&state.Error{Code: "usage", Message: text}) }
	for _, arg := range args {
		// Node prints the verb usage for an exact --help or -h anywhere in args.
		if arg == "--help" || arg == "-h" {
			fmt.Fprint(stdout, blockVerbUsage("close", "<id> --run <r> [--landed <sha>] [--worker-pid <pid>] [--transcript <file>] [--report <file>] [--no-require-reviews] [--remove-worktree] [--auto-claim] [--decide] [--dry-run]"))
			return 0
		}
	}
	flags, pos, message := closeFlags(args)
	if message != "" {
		return usage(message)
	}
	run := blockString(flags["run"])
	if len(pos) == 0 || pos[0] == "" || run == "" {
		return usage("a block id and --run are required")
	}
	id := pos[0]
	landed := blockString(flags["landed"])
	if landed != "" {
		if len(pos) != 1 {
			return usage("--landed needs exactly one block id")
		}
		for _, name := range []string{"auto-claim", "decide", "no-require-reviews", "remove-worktree"} {
			if flags[name] == true {
				return usage("--landed cannot be combined with --" + name)
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fallback(hCloseHome)
	}
	record, err := state.ReadRun(home, run)
	if err != nil {
		return fail(err)
	}
	deciding := flags["decide"] == true
	// B390: an active grant lets a non-TTY --decide stand in for the owner.
	var decideGrant ledger.Object
	if deciding {
		reason, ok := flags["reason"].(string)
		if len(pos) != 1 || !ok || humanTrim(reason) == "" || strings.ContainsFunc(reason, func(r rune) bool { return r < 32 || r == 127 }) {
			return usage("--decide needs one block id and a nonblank --reason without control characters")
		}
		if flags["no-require-reviews"] == true {
			return usage("--decide cannot skip reviews")
		}
		active, nodeActive := false, false
		if grant := blockObject(record.Get("autopilot")); grant != nil {
			s, err := autopilot.GrantState(grant, time.Now())
			if err != nil {
				// B684: a grant Go cannot read is judged as Node's grantState
				// judges it (status, then until); it never stands in for the owner.
				known := false
				if s, known = closeNodeGrantState(grant, time.Now()); !known {
					return fallback(hCloseDecide)
				}
				nodeActive = s == "active"
			} else if active = s == "active" && record.Get("status") == "active"; active {
				decideGrant = grant
			}
		}
		if !humanTTY() && !active {
			return humanNoTTY(stderr, "close")
		}
		if (active || nodeActive) && humanTTY() {
			// The owner at a terminal is not the autopilot; keep their decide
			// apart from the grant as before.
			return fail(&state.Error{Code: "autopilot-active", Message: "block close --decide is refused while an autopilot grant is active"})
		}
	}
	autoDecide := decideGrant != nil
	refuseAuto := func(why string) int {
		fmt.Fprintln(stderr, autopilotDecideRefusal(why))
		return 1
	}
	if step != nil && step.preflight && step.record != nil {
		record = step.record
	}
	// This is the hand-over boundary. Everything through preflight is read-only;
	// it must finish before a transcript warning or a stopped-block row is signed.
	if !closeGrantEndSafe(record) || !blockStorageSafe(home, run, record) {
		return fallback(blockStateHandoverReason(record, "close", hCloseStateStorage))
	}
	cfg, ok := blockSnapshot(record)
	if !ok {
		return fallback(hCloseConfig)
	}
	requireHuman := blockMap(cfg["close"])["require_human"] == true
	if autoDecide && requireHuman {
		grant, _ := autopilot.ReadNode(record, time.Now())
		if why := autopilot.RoutineRefusal(grant); why != "" {
			return refuseAuto("close.require_human is set and the grant does not allow close:routine (" + why + ")")
		}
	}
	// B684: Node's expiry check runs before every close, --no-require-reviews too.
	if !deciding && !requireHuman && (step == nil || !step.preflight) {
		expiryOnFailure = func() { closeGrantExpiry(home, run, stderr) }
	}
	var routineGrant ledger.Object
	// B684: the owner's --no-require-reviews lifts the per-file review checks
	// and wins over review.external (Node: external = reviewsWaived ? null : ...).
	waived := flags["no-require-reviews"] == true
	external := ""
	if !waived {
		external = closeExternalReviewer(cfg)
	}
	entry := blockObject(blockObject(record.Get("blocks")).Get(id))
	if entry == nil {
		return fail(&state.Error{Code: "unknown_block", Message: fmt.Sprintf("block %s is not in run %s", id, run)})
	}
	if entry.Get("status") != "open" {
		return fail(&state.Error{Code: "no-block", Message: fmt.Sprintf("block %s is not open in run %s", id, run)})
	}
	if flags["remove-worktree"] == true && entry.Get("worktree") == nil {
		return usage(fmt.Sprintf("block %s has no worktree (proof.isolation is not worktree); --remove-worktree does not apply", id))
	}
	// B697: any human_checks shape closes as Node's closeBlock judges it (a
	// nonblank string or array awaits; numbers, booleans and objects close).
	// B714: an object with its own length key awaits when Node's
	// `.length > 0` holds, then fails Node's output loop (not iterable). Only
	// a length V8 cannot turn into a primitive keeps the hand-over. The B632
	// deferral needs an array of text.
	plainChecks := true
	if checks := entry.Get("human_checks"); checks != nil {
		if !blockclose.ObjectLengthKnown(checks) {
			return fallback(hCloseHumanChecksShape)
		}
		values, ok := checks.([]any)
		plainChecks = ok
		for _, value := range values {
			if _, ok := value.(string); !ok {
				plainChecks = false
			}
		}
	}
	workspace := blockString(record.Get("workspace"))
	mainTop, err := gitx.RepoTop(workspace)
	if err != nil {
		return fallback(hCloseRepo)
	}
	top, base, inTree := mainTop, blockString(entry.Get("base_sha")), false
	if landed != "" {
		var cleanup func()
		top, base, cleanup, err = closeLandedTree(mainTop, workspace, id, landed, entry)
		if err != nil {
			return fail(err)
		}
		defer cleanup()
	} else if wt := entry.Get("worktree"); wt != nil {
		tree := blockObject(wt)
		p, branch, sha := blockString(tree.Get("path")), blockString(tree.Get("branch")), blockString(tree.Get("base_sha"))
		// B470: Node's blockTree refusals (worktree-*) run in Go with its text.
		refuse := func(code, message string) int {
			return fail(&state.Error{Code: code, Message: fmt.Sprintf("block %s: %s, so its work cannot be measured; nothing was recorded", id, message)})
		}
		if !filepath.IsAbs(p) || branch == "" || !regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`).MatchString(sha) || strings.ContainsFunc(p+branch, func(r rune) bool { return r < 32 || r == 127 }) {
			return refuse("worktree-malformed", "malformed worktree record (it needs an absolute path, a branch and a base_sha)")
		}
		real, e := filepath.EvalSymlinks(p)
		if e != nil {
			// realpathSync's every failure is the missing tree in Node.
			return fail(&state.Error{Code: "worktree-missing", Message: fmt.Sprintf("block %s: its worktree %s is gone (removed or moved), so its work cannot be measured — restore it on branch %s (git worktree prune, then git worktree add %s %s) and close again; nothing was recorded", id, p, branch, p, branch)})
		}
		st, e := os.Stat(real)
		if e != nil {
			return fail(e)
		}
		if !st.IsDir() {
			return refuse("worktree-not-dir", fmt.Sprintf("the worktree %s is not a directory", p))
		}
		head, known := closeTreeHead(real)
		if !known {
			return fallback(hCloseWorktreeBranch)
		}
		if head != "refs/heads/"+branch {
			now := "its HEAD is detached, or it is not a git worktree"
			if head != "" {
				now = "it is on " + strings.TrimPrefix(head, "refs/heads/")
			}
			return refuse("worktree-branch-mismatch", fmt.Sprintf("the worktree %s is not on its branch %s (%s)", p, branch, now))
		}
		common, e := gitx.Run(real, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if e != nil {
			return fallback(hCloseWorktreeCommonDir)
		}
		mainCommon, e := gitx.Run(workspace, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if e != nil {
			return fallback(hCloseWorktreeIdentity)
		}
		if statusReal(strings.TrimSpace(common)) != statusReal(strings.TrimSpace(mainCommon)) {
			return refuse("worktree-foreign", fmt.Sprintf("the worktree %s belongs to another repository", p))
		}
		prefix := gatecheck.Prefix(mainTop, workspace)
		if prefix == ".." || strings.HasPrefix(prefix, "..") || filepath.IsAbs(prefix) {
			return refuse("worktree-workspace-missing", fmt.Sprintf("the run's workspace %s is not inside its repository, so it has no place in the worktree %s", workspace, p))
		}
		if st, e := os.Stat(filepath.Join(real, prefix)); prefix != "" && (e != nil || !st.IsDir()) {
			return refuse("worktree-workspace-missing", fmt.Sprintf("the worktree %s has no %s directory (the run's workspace)", p, filepath.FromSlash(prefix)))
		}
		top, base, inTree = real, sha, true
	}
	if step == nil || step.dry == nil {
		if err := hardChecks(filepath.Join(top, gatecheck.Prefix(mainTop, workspace)), cfg, stderr); err != nil {
			return fail(err)
		}
	}
	if !deciding && requireHuman && flags["no-require-reviews"] != true {
		grant, _ := autopilot.ReadNode(record, time.Now())
		active := false
		if grant.Grant != nil {
			s, _ := autopilot.GrantStateNode(grant.Grant, time.Now())
			active = s == "active"
		}
		if active {
			if why := autopilot.RoutineRefusal(grant); why != "" {
				return fail(&state.Error{Code: "close-not-routine", Message: "close-not-routine: " + why})
			}
			routineGrant = grant.Grant
		} else if step != nil && step.dry != nil {
			// B622: the dry run never asks; the owner's confirmation is a blocker.
			step.dry.ownerConfirm = true
		} else {
			if !humanTTY() {
				return humanNoTTY(stderr, "close")
			}
			if !confirmed && (step == nil || !step.preflight) {
				if code := humanConfirm(stderr, "close", id, fmt.Sprintf("Close block %s of run %s? Only the owner may say yes.", id, run)); code != 0 {
					return code
				}
				code := blockCloseHumanStep(args, step, handover, true, endHook...)
				if code == landHandover {
					fmt.Fprintln(stderr, "block close: state changed after human confirmation")
					return 1
				}
				return code
			}
		}
	}
	if waived && !confirmed && (step == nil || !step.preflight) {
		return closeNoReviews(args, step, handover, requireHuman, home, run, id, stderr, fallback, fail, usage, endHook...)
	}
	// Node reads the ledger before any run-ended write refusal (B470).
	ledgerDir := filepath.Join(home, ".code-forge/ledger")
	var rows []gatecheck.Row
	var all []ledger.Row

	// B717: Node restarts changed stopped findings before closeBlock's run
	// lock (requeueStoppedFiles, then a --wait-block join), then reads the
	// rows again.
	requeue := landed == "" && !waived && external == "" && !deciding && routineGrant == nil && waited == nil
	for {
		var err error
		all, err = ledger.ReadAllRows(ledgerDir, blockString(record.Get("project")))
		if err != nil {
			message, ok := closeLedgerReadMessage(err, ledgerDir)
			if !ok {
				return fallback(hCloseLedgerRead)
			}
			return fail(errors.New(message))
		}
		rows = []gatecheck.Row{}
		for _, v := range all {
			if v == nil {
				// Node's rows.filter(row => row.run === runId) on a null row.
				return fail(errors.New("Cannot read properties of null (reading 'run')"))
			}
			r, ok := v.(map[string]any)
			if !ok {
				// A number, string or array row has no run; Node's filter drops it.
				continue
			}
			if r["run"] == run {
				rows = append(rows, r)
			}
		}
		if !requeue {
			break
		}
		requeue = false
		cwd := workspace
		if inTree {
			cwd = filepath.Join(top, gatecheck.Prefix(mainTop, workspace))
		}
		joined, code, handed, err := closeRequeue(step, home, run, id, mainTop, top, cwd, rows, stderr)
		switch {
		case handed && errors.Is(err, errRequeueExclusion):
			// the gate's own exclusion check would hand this close over too
			return fallback(hCloseExcludedFile)
		case handed:
			return fallback(hCloseRequeue)
		case err != nil:
			return fail(err)
		case code != 0:
			return code
		case !joined:
		default:
			continue
		}
		break
	}
	if record.Get("status") != "active" {
		return fail(&state.Error{Code: "run-ended", Message: "run " + run + " has ended"})
	}
	// B590: the close reads object, array and unquotable late and cap
	// values as Node does (gatecheck prints them in their JavaScript form);
	// a fix line Node cannot build is Node's own thrown error below.
	key, err := blockclose.ReadKey(home, run)
	if err != nil {
		return fail(err)
	}
	// B498: Node's --auto-claim claims after the ledger, run-ended and key
	// reads; every refusal from here on comes after its claims.
	if step != nil && step.preflight {
		step.pastClaim = true
	}
	transcript, transcriptFile, missing, err := closeTranscriptAt(record, entry, id, blockString(flags["transcript"]))
	if err != nil {
		// B466: Node's readFile error ends the close (exit 1, no state written).
		return fail(errors.New(closeTranscriptReadMessage(err)))
	}
	hits, supported := gatecheck.TranscriptIn(transcript, sensitivepaths.Extra(cfg), filepath.Join(top, gatecheck.Prefix(mainTop, workspace)))
	if !supported {
		return fallback(hCloseTranscriptFormat)
	}
	highPaths, err := closeHighPaths(workspace, base)
	if refusal, isRefusal := closeConfigRefusal(err); isRefusal {
		// B781: a config close cannot read is a refusal that names the key.
		return fail(refusal)
	} else if err != nil {
		return fallback(hCloseHighPaths)
	}
	prefix := gatecheck.Prefix(mainTop, workspace)
	changed, err := gitx.ChangedFiles(top, base)
	if err != nil {
		return fallback(hCloseChangedFiles)
	}
	record, changed = blockclose.AccountedRecord(home, run, top, base, record, changed)
	files, reviewed, err := gatecheck.FileSet(top, base, prefix, id, entry, rows, changed)
	if err != nil {
		return fallback(hCloseFileSet)
	}
	qdir := filepath.Join(mainTop, ".code-forge/queue")
	for _, f := range files {
		p := ticket.Parts{Run: run, Block: id, File: f.File, ContentHash: f.Hash}
		if inTree {
			p.Tree = &top
		}
		if rev, ok := entry.Get("acceptance_revision").(string); ok {
			p.AcceptanceRevision = &rev
		}
		// toolLines prints "no ticket" for any other error, as Node does,
		// a TypeError of reviewIdentity's sort included (B720). Only an
		// attempt order Go cannot prove (localeCompare of text outside the
		// measured collation) hands over.
		if _, e := queue.Identity(qdir, p); errors.Is(e, queue.ErrUnsupported) && !errors.Is(e, queue.ErrScript) {
			return fallback(hCloseQueueIdentity)
		}
	}
	var live *float64
	if text, has := flags["worker-pid"].(string); has {
		if !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(text) {
			return usage("--worker-pid must be a positive integer")
		}
		n, e := strconv.ParseFloat(text, 64)
		if e != nil || n < 1 || n > 9007199254740991 {
			return usage("--worker-pid must be a positive integer")
		}
		live = &n
	}
	// Verify all read-only report and test prerequisites before the first write.
	var reportData []byte
	var reportErr error
	if report, has := flags["report"].(string); has {
		reportData, reportErr = os.ReadFile(report)
	}
	// B744: a report that holds secret-shaped text or the run key closes here
	// as in Node: the coder.tests command row is masked like Node's redact().
	reportText := string(reportData)
	checks, closeRows := []closeCheck{}, []ledger.Object{}
	if blockers := gatecheck.Design(filepath.Join(top, gatecheck.Prefix(mainTop, workspace)), entry); len(blockers) > 0 {
		checks = append(checks, closeCheck{"design-check", blockers})
	}
	// B493: Node's B64b hook check runs first: a coder transcript that runs the
	// on_block_end hook's command refuses the close and leaves no row.
	if check, ok := closeHookCheck(cfg, transcript); !ok {
		return fallback(hReadyHookCommand)
	} else if check.Reason != "" {
		checks = append(checks, check)
	}
	if external != "" {
		closeRows = append(closeRows, ledger.Object{{Key: "event", Value: "gate.reviews_waived"}, {Key: "block", Value: id}, {Key: "by", Value: "config"}, {Key: "reviewer", Value: external}})
	}
	if blockMap(cfg["context"])["require_coder_tests"] == true {
		command, reason, supported := closeCoderTests(flags["report"], id, reportData, reportErr)
		if !supported {
			return fallback(hCloseCoderTests)
		}
		if reason != "" {
			checks = append(checks, closeCheck{reason, []gatecheck.Blocker{{Code: "coder_report_failed", Detail: reason}}})
		} else {
			closeRows = append(closeRows, ledger.Object{{Key: "event", Value: "coder.tests"}, {Key: "block", Value: id}, {Key: "command", Value: autopilotRedact(command)}, {Key: "exit", Value: 0}})
		}
	}
	// Node's acknowledgement check runs after coder-tests and before the test gate.
	var ackDecision *humanDecision
	acked, ackKnown := gatecheck.AgentWaiversAcked(blockMap(blockMap(cfg["review"])["agent_waivers"])["require_ack"] == true, run, id, rows, key)
	if !ackKnown {
		// B493: only a signed digest that matches an order Go cannot prove is left.
		return fallback(hCloseAckDigestOrder)
	}
	if !acked {
		if autoDecide && !confirmed {
			return refuseAuto("agent waivers are not acknowledged; the owner acknowledges them")
		}
		if deciding && !confirmed {
			// B684: the owner's --decide acknowledges them (Node's ack action).
			decision, ok := closeAckDecision(id, rows, key, closeClaimOf(mainTop, run, id, rows, key))
			if !ok {
				return fallback(hCloseDecide)
			}
			ackDecision = &decision
		} else {
			checks = append(checks, closeCheck{"agent-waivers-not-acked", []gatecheck.Blocker{{Code: "agent-waivers-not-acked", Detail: "agent-waivers-not-acked"}}})
		}
	}
	// Node keeps a waived close's diagnostics ahead of its test gate: the test
	// gate then runs after the reviews and the report.
	var testCheck *closeCheck
	var ciReceipt ledger.Object
	if blockMap(cfg["gates"])["test"] != nil || closeOwnsGoTests(entry, files) {
		check, supported := closeTestGate(top, base, run, id, entry, rows, files)
		if !supported {
			return fallback(hCloseTestGate)
		}
		if check.Reason != "" {
			var why string
			ciReceipt, why = closeCITestGate(home, top, run, id, cfg, stderr)
			if ciReceipt != nil {
				check = closeCheck{}
				closeRows = append(closeRows, ciReceipt)
				rows = append(rows, ciReceipt.Map())
			} else if why != "" {
				check.Reason += "; CI: " + why
				check.Blockers = []gatecheck.Blocker{{Code: "no_green_gates", Detail: check.Reason}}
			}
		}
		if waived {
			testCheck = &check
		} else {
			checks = append(checks, check)
		}
	}
	// B451: Node checks a light block's size after the test gate, before reviews.
	if entry.Get("kind") == "light" || entry.Get("kind") == "trivial" {
		limit, ok := lightLimits(top, base, prefix, entry, changed, cfg)
		if !ok {
			return fallback(hCloseLight)
		}
		if len(limit) > 0 {
			checks = append(checks, closeCheck{"light-limits " + strings.TrimSuffix(limit[0].Detail, " exceed light block limits"), limit})
		}
	}
	if signal := trivialSignals(run, id, entry, rows, key); len(signal) > 0 {
		checks = append(checks, closeCheck{"trivial-escalation", signal})
	}
	// B587: Node's loadGate exclusions and their npm lock-file safety check.
	kept, excluded, lockBlockers, rulesOK, lockOK := closeExclusions(cfg, top, files)
	if !rulesOK {
		return fallback(hCloseExcludedFile)
	}
	if !lockOK {
		return fallback(hCloseLockfileFormat)
	}
	unowned, scopeWarnings, scopeChecked := gatecheck.Scope(top, prefix, id, run, blockObject(record.Get("blocks")), changed, rows, key, inTree)
	noChanges := !waived && len(files) == 0 && !slices.ContainsFunc(gatecheck.ReviewedWork(top, rows, id), func(file string) bool { return gatecheck.Owns(prefix, entry, file) })
	if autoDecide && !confirmed && (!scopeChecked || len(scopeWarnings) > 0 || len(reviewed) > 0 && !slices.ContainsFunc(changed, func(file string) bool { return gatecheck.Owns(prefix, entry, file) })) {
		return refuseAuto("the block's scope has warnings or reviewed work without changes; the owner decides it")
	}
	gateInput := gatecheck.Input{Run: run, Block: id, Files: kept, ProofFiles: files, Rows: rows, Key: key, HighPaths: highPaths, Unowned: unowned, NoChanges: noChanges, Hits: hits, Transcript: transcript, ResultFiles: gatecheck.LoadResultFiles(mainTop, run, id, rows, key), Ordered: closeOrderedRows(ledgerDir, blockString(record.Get("project")), all)}
	if external != "" || waived {
		// Node judges an external reviewer's or a waived close with no review
		// files; the files still prove the block changed something.
		gateInput.Files, gateInput.ProofFiles = []gatecheck.File{}, files
	}
	gate := gatecheck.EvaluateTree(top, base, gateInput)
	if gate.Unknown {
		return fallback(hCloseGatesFormat)
	}
	var decisions []humanDecision
	var decidePrecheck error
	if deciding && !confirmed {
		var supported bool
		if autoDecide {
			var why string
			decisions, rows, why, supported = autopilotDecisions(run, id, blockString(flags["reason"]), transcript, decideGrant, gate, rows, key, time.Now())
			if supported && why != "" {
				return refuseAuto(why)
			}
		} else {
			decisions, rows, decidePrecheck, supported = closeHumanDecisions(closeDecideInput{run: run, id: id, reason: blockString(flags["reason"]), prefix: prefix,
				entry: entry, gate: gate, rows: rows, key: key, claimOf: closeClaimOf(mainTop, run, id, rows, key), ack: ackDecision, transcript: transcript, transcriptFile: transcriptFile})
		}
		if !supported {
			return fallback(hCloseDecide)
		}
		gateInput.Rows = rows
		gate = gatecheck.EvaluateTree(top, base, gateInput)
		if gate.Unknown {
			return fallback(hCloseGatesFormat)
		}
	}
	if waited != nil {
		gate.Blockers = waited.blockers(gate.Blockers)
	}
	gateReason := closeLockReason(lockBlockers, gatecheck.Reason(gate.Blockers))
	gateIndex := len(checks)
	checks = append(checks, closeCheck{gateReason, append(append([]gatecheck.Blocker{}, lockBlockers...), gate.Blockers...)})
	if external == "" && !waived {
		// B630: a file approved only by a substitute review
		if check := substCloseCheck(record, run, id, rows, key, kept, gate, time.Now()); check.Reason != "" {
			checks = append(checks, check)
		}
	}
	lines, lineWarnings := closeReviewedLines(run, id, top, qdir, entry, kept, gate.Waived, inTree, external == "" && !waived && len(gate.Blockers) == 0 && len(lockBlockers) == 0)
	if _, has := flags["report"].(string); has && external == "" && !waived {
		if reportErr != nil {
			reason := "coder report FAILED: --report cannot be read"
			checks = append(checks, closeCheck{reason, []gatecheck.Blocker{{Code: "coder_report_failed", Detail: reason}}})
		} else {
			check, warnings := closeReport(reportText, run, id, qdir, kept, lines, rows, key)
			checks = append(checks, check)
			lineWarnings = append(lineWarnings, warnings...)
		}
	}
	if testCheck != nil {
		checks = append(checks, *testCheck)
	}
	excludedRows := closeExcludedRows(id, excluded)
	closeRows = append(closeRows, excludedRows...)
	for _, w := range gate.Waived {
		r := ledger.Object{{Key: "event", Value: "gate.review_waived_all"}, {Key: "block", Value: id}}
		for _, f := range w.Object(false) {
			r.Set(f.Key, f.Value)
		}
		closeRows = append(closeRows, r)
	}
	routineIndex := len(checks)
	if routineGrant != nil {
		problem := closeRoutineProblem(external, run, id, rows, key, kept, gate, hits)
		if problem != "" {
			checks = append(checks, closeCheck{problem, []gatecheck.Blocker{{Code: "close-not-routine", Detail: problem}}})
		}
	}
	// B590: Node prints these warnings each time it loads the gate (loadGate),
	// unless an earlier check of that closeBlock pass already failed.
	loadWarnings := func() {
		if len(reviewed) > 0 && !slices.ContainsFunc(changed, func(file string) bool { return gatecheck.Owns(prefix, entry, file) }) {
			where, likely := "the workspace", "committed before block open or done in another worktree"
			if inTree {
				where = "the worktree " + blockString(blockObject(entry.Get("worktree")).Get("path"))
				likely = "done outside the block's worktree (in the main checkout or another tree)"
			}
			fmt.Fprintf(stderr, "WARN block %s: no owned file differs from the block base in %s, but %d owned file(s) have review rows — the work was likely %s; they are checked at their content in %s\n", id, where, len(reviewed), likely, where)
		}
		if !scopeChecked {
			fmt.Fprintf(stderr, "WARN block %s: opened before code-forge recorded the tree at block open; unowned changes were not checked\n", id)
		}
		for _, w := range scopeWarnings {
			fmt.Fprint(stderr, w)
		}
	}
	event, reason := blockclose.Pin(record, live, statusStart)
	if err := closeQueuePins(home, run, id, record, rows, &event, &reason, mainTop); err != nil {
		// B718/B720: Node's closeBlock throws readTicket's WorkerError, the
		// raw scandir error, a claim file's read or JSON.parse error or a
		// pin TypeError here. With --decide its preview throws it after the
		// decide's own gate load (warnings) and waivePrecheck. A preflight
		// (land, --auto-claim, the human close) fails the same way: its
		// caller goes on as Node's does and the real close throws again.
		if deciding && !confirmed && (step == nil || !step.preflight) && !autoDecide {
			loadWarnings()
			if decidePrecheck != nil {
				return fail(decidePrecheck)
			}
		}
		var te *queue.TicketError
		if errors.As(err, &te) {
			err = &state.Error{Code: te.Code, Message: te.Message}
		}
		return fail(err)
	}
	reason = wexitDownDetail(rows, run, event, reason)
	if event == "" {
		if why := blockclose.Tamper(run, id, rows, key); why != "" {
			event, reason = "ledger.tamper", why
		}
	}
	if deciding && !confirmed {
		// Decision dialects not yet understood must hand over before asking or
		// signing. The existing B282 code describes that boundary.
		if step == nil || !step.preflight {
			if !autoDecide {
				// B684: Node's decide loads the gate (its warnings), then its
				// preview loads it again unless an earlier check failed.
				loadWarnings()
				if decidePrecheck != nil {
					// B697: Node's waivePrecheck throws before its preview.
					return fail(decidePrecheck)
				}
				failed := event != ""
				for _, check := range checks[:gateIndex] {
					failed = failed || check.Reason != ""
				}
				if !failed {
					loadWarnings()
				}
			}
			print := io.Writer(safeStdout)
			if flags["json"] == true {
				print = safeStderr
			}
			for i, decision := range decisions {
				fmt.Fprintf(print, "%d. %s\n", i+1, decision.label)
			}
			why := ""
			for _, check := range checks {
				if why == "" {
					why = check.Reason
				}
			}
			orphans, _ := record.Get("orphans").([]any)
			if why == "" && len(orphans) > 0 {
				names := []string{}
				for _, v := range orphans {
					names = append(names, blockString(v))
				}
				why = "orphans: " + strings.Join(names, ", ")
			}
			if event != "" {
				why = reason
			}
			if why != "" {
				fmt.Fprintln(stderr, "cannot decide here: "+why)
				return 1
			}
			if autoDecide {
				// The grant must still be active when the rows are signed.
				now, err := state.ReadRun(home, run)
				if err != nil {
					return fail(err)
				}
				g := blockObject(now.Get("autopilot"))
				if g == nil || blockString(g.Get("grant_id")) != blockString(decideGrant.Get("grant_id")) {
					return refuseAuto("the autopilot grant changed")
				}
				if s, err := autopilot.GrantState(g, time.Now()); err != nil || s != "active" {
					return refuseAuto("the autopilot grant is no longer active")
				}
			} else if code := humanConfirm(stderr, "close", id, fmt.Sprintf("Apply these decisions and close block %s of run %s? Only the owner may say yes.", id, run)); code != 0 {
				return code
			}
			for _, decision := range decisions {
				if _, err := state.WriteSigned(home, run, decision.row); err != nil {
					fmt.Fprintln(stderr, "block close:", blockIOMessage(err))
					return 1
				}
			}
			code := blockCloseHumanStep(args, step, handover, true, endHook...)
			if code == landHandover {
				if autoDecide {
					fmt.Fprintln(stderr, "block close: state changed after the autopilot decision was recorded")
					return 1
				}
				fmt.Fprintln(stderr, "block close: state changed after human confirmation")
				return 1
			}
			return code
		}
	}
	audit, auditOK := closeAuditOf(id, rows, key, gate.Accepted, flags["json"] == true, gateInput.Ordered)
	if !auditOK {
		return fallback(hCloseGatesFormat)
	}
	// No deferred read may hand over past here. From the first append onward an
	// error is reported directly, never retried through Node.
	if step != nil && step.preflight {
		if step.dry != nil {
			step.dry.collect(run, id, event, reason, checks, record, rows, key)
		}
		return 0
	}
	if landed == "" && waited == nil && external == "" && !waived && event == "" {
		prerequisites := true
		for _, check := range checks[:gateIndex] {
			prerequisites = prerequisites && check.Reason == ""
		}
		if prerequisites {
			print := stdout
			if flags["json"] == true {
				print = stderr
			}
			waited = closeWaitReviews(run, id, top, qdir, kept, changed, gate.Blockers, cfg, inTree, print)
			if len(waited) > 0 {
				// Re-measure everything, including hashes, signatures, worker pins,
				// report, human requirements and grant rules after the single wait.
				// Queue publication is a write: this pass must never hand over.
				return blockCloseReviewedStep(args, step, handover, confirmed, waited, endHook...)
			}
		}
	}
	if !deciding && !requireHuman {
		closeGrantExpiry(home, run, stderr)
	}
	if step == nil {
		blockBreadcrumb("close")
	}
	publishError := func(err error) int { fmt.Fprintln(stderr, "block close:", blockIOMessage(err)); return 1 }
	var result blockclose.Result
	if routineGrant != nil {
		preview := blockclose.Result{Status: "open", Blockers: []gatecheck.Blocker{}}
		// B590: Node's dry-run preview loads the gate for the review check and
		// again for the routine-policy check (its last check); each load warns
		// only while no earlier check of the preview has failed.
		failed := event != ""
		for i, check := range checks[:routineIndex] {
			if i == gateIndex && !failed {
				loadWarnings()
			}
			failed = failed || check.Reason != ""
		}
		if !failed {
			loadWarnings()
		}
		// B590: Node's closeBlock dry run joins every failure with "; " (the
		// pin, then the tamper check, then each failed check, then orphans) and
		// keeps every blocker; it stops nothing.
		failures := []string{}
		if event != "" {
			failures = append(failures, reason)
			preview.Blockers = append(preview.Blockers, gatecheck.Blocker{Code: event, Detail: reason})
			if event != "ledger.tamper" {
				if why := blockclose.Tamper(run, id, rows, key); why != "" {
					failures = append(failures, why)
					preview.Blockers = append(preview.Blockers, gatecheck.Blocker{Code: "ledger.tamper", Detail: why})
				}
			}
		}
		for _, check := range checks {
			if check.Reason != "" {
				failures = append(failures, check.Reason)
			}
			preview.Blockers = append(preview.Blockers, check.Blockers...)
		}
		orphans, _ := record.Get("orphans").([]any)
		names := []string{}
		for _, v := range orphans {
			file := blockString(v)
			names = append(names, file)
			preview.Blockers = append(preview.Blockers, gatecheck.Blocker{Code: "unowned_change", File: file, Detail: "orphan in run registry: " + file})
		}
		if len(names) > 0 {
			failures = append(failures, "orphans: "+strings.Join(names, ", "))
		}
		preview.Reason = strings.Join(failures, "; ")
		if preview.Reason != "" {
			if closeLandThrows(preview.Blockers, stderr) {
				return 1
			}
			wexitUnsupportedNote(preview.Blockers, rows, run, id)
			blockers := closeBlockersJSON(preview.Blockers, id, run, flags, entry)
			if flags["json"] == true {
				out := ledger.Object{{Key: "block", Value: id}, {Key: "ok", Value: false}, {Key: "reason", Value: preview.Reason}, {Key: "blockers", Value: blockers}}
				data, _ := ledger.Stringify(out, false)
				fmt.Fprintln(stdout, string(data))
			} else {
				for _, value := range blockers {
					o := value.(ledger.Object)
					fmt.Fprintf(stdout, "%s %s %s\n  fix: %s\n", o.Get("code"), closeDash(o.Get("file")), o.Get("detail"), o.Get("fix"))
				}
			}
			fmt.Fprintf(stderr, "close-not-routine: %s\n", preview.Reason)
			return 1
		}
		// Node replaces preview rows, then the real close re-runs coderTests.
		// Our checks are already measured, so retain that row after the grant row.
		audit := []ledger.Object{{{Key: "event", Value: "autopilot.close"}, {Key: "block", Value: id}, {Key: "grant", Value: routineGrant.Get("grant_id")}}}
		for _, row := range closeRows {
			if row.Get("event") == "coder.tests" || row.Get("event") == "gate.done" && row.Get("source") == "ci" {
				audit = append(audit, row)
			}
		}
		closeRows = append(audit, excludedRows...)
	}
	var deferredRow ledger.Object // B632: the deferral's decision row
	if event != "" {
		result, err = blockclose.Stop(home, run, id, event, reason)
		if err != nil {
			return publishError(err)
		}
	} else {
		collectOnly := false
		// The review load is after coder-tests and the configured test gate.
		for _, check := range checks[:gateIndex] {
			if check.Reason != "" {
				collectOnly = true
			}
		}
		if missing && !collectOnly {
			_, err = state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "gate.transcript_missing"}, {Key: "block", Value: id}})
			if err != nil {
				return publishError(err)
			}
			fmt.Fprintf(stderr, "WARN block %s: no coder transcript found (--transcript, run record, .code-forge/runs/%s/%s.log); the transcript grep did not run\n", id, run, id)
		}
		if waived && !collectOnly {
			// B684: Node's loadGate signs the owner's waiver before the close,
			// so a later refused check leaves it behind.
			if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "gate.reviews_waived"}, {Key: "block", Value: id}, {Key: "by", Value: "human"}}); err != nil {
				return publishError(err)
			}
		}
		if !collectOnly {
			loadWarnings()
			if routineGrant != nil {
				// B590: the real pass's routine-policy check loads the gate
				// again (loadGate({readOnly: true})) after the passed review.
				loadWarnings()
			}
		}
		result = blockclose.Result{Status: "open", Blockers: []gatecheck.Blocker{}}
		for _, check := range checks {
			if check.Reason != "" && result.Reason == "" {
				result.Reason = check.Reason
			}
			result.Blockers = append(result.Blockers, check.Blockers...)
		}
		orphans, _ := record.Get("orphans").([]any)
		names := []string{}
		for _, v := range orphans {
			file := blockString(v)
			names = append(names, file)
			result.Blockers = append(result.Blockers, gatecheck.Blocker{Code: "unowned_change", File: file, Detail: "orphan in run registry: " + file})
		}
		if len(names) > 0 && result.Reason == "" {
			result.Reason = "orphans: " + strings.Join(names, ", ")
		}
		if result.Reason == "" {
			if ciReceipt != nil {
				if why := closeCIIdentity(top, blockString(ciReceipt.Get("sha"))); why != "" {
					return fail(fmt.Errorf("no_green_gates: %s", why))
				}
			}
			var deferral blockclose.Deferral
			if plainChecks {
				deferral = closeDeferral(home, run, id, &deferredRow)
			}
			if landed != "" {
				closeRows = append(closeRows, ledger.Object{{Key: "event", Value: "block.close_landed"}, {Key: "block", Value: id}, {Key: "landed_sha", Value: landed}})
			}
			result, err = blockclose.CloseDeferring(home, run, id, closeRows, deferral)
			if err != nil {
				return publishError(err)
			}
		}
	}
	jsonFlag := flags["json"] == true
	if closeLandThrows(result.Blockers, stderr) {
		return 1
	}
	wexitUnsupportedNote(result.Blockers, rows, run, id)
	blockers := closeBlockersJSON(result.Blockers, id, run, flags, entry)
	if !result.OK && !jsonFlag {
		for _, b := range blockers {
			o := b.(ledger.Object)
			fmt.Fprintf(stdout, "%s %s %s\n  fix: %s\n", o.Get("code"), closeDash(o.Get("file")), o.Get("detail"), o.Get("fix"))
		}
	}
	doneFile := ""
	var preExisting []string // B1210: pre-existing review findings, now in the backlog
	ended := result.Status == "closed" || result.Status == "stopped" || result.Status == humancheck.DeferredStatus
	if ended {
		if landed != "" {
			entry.Set("landed_sha", landed)
			blocks := blockObject(record.Get("blocks"))
			blocks.Set(id, entry)
			record.Set("blocks", blocks)
		}
		doneFile = closeWriteDone(home, run, id, record, result, lines, rows, key, stderr)
		apfFoundReport(stderr, home, run, id, reportText) // B821: the coder's FOUND lines
		preExisting = closePreExisting(stderr, home, run, id, rows, key)
		if result.Status == "closed" {
			closeFoundWaste(stderr, home, run, id, rows)
		}
		if len(endHook) > 0 {
			// The flags caller flushes its buffered output before invoking this.
			*endHook[0] = func() { blockRunEndHook(home, run, id, result.Status, doneFile, record, safeStderr) }
		} else {
			defer blockRunEndHook(home, run, id, result.Status, doneFile, record, stderr)
		}
	}
	if result.OK {
		closeWarnMovedBase(workspace, entry, id, run, stderr)
		for _, w := range lineWarnings {
			fmt.Fprint(stderr, w)
		}
		if !jsonFlag {
			for _, proof := range closeRedBaseProofs(run, id, rows, key) {
				p := proof.(ledger.Object)
				fmt.Fprintf(stdout, "proof %s mechanism %s red_base %s\n", p.Get("test"), p.Get("mechanism"), p.Get("red_base"))
			}
			for _, line := range preExisting {
				fmt.Fprint(stdout, line)
			}
			for _, r := range closeRefutations(run, id, rows, key, top) {
				fmt.Fprintf(stdout, "refuted %s %s (%s; advisory)\n", r.Get("file"), r.Get("finding"), r.Get("severity"))
			}
			for _, v := range lines {
				l := v.(ledger.Object)
				fmt.Fprintf(stdout, "reviewed %s ticket %s\n", l.Get("file"), l.Get("ticket"))
			}
			for _, f := range excluded {
				fmt.Fprintf(stdout, "not reviewed (review.exclude %s): %s\n", f.Rule, f.File)
			}
			for _, w := range gate.Waived {
				parts := []string{}
				if len(w.Findings) > 0 {
					parts = append(parts, strings.Join(w.Findings, ", ")+"; by "+fmt.Sprint(w.By))
				}
				if len(w.Answered) > 0 {
					parts = append(parts, "answered "+strings.Join(w.Answered, ", "))
				}
				fmt.Fprintf(stdout, "block %s: %s reviewed_by_waiver (%s)\n", id, w.File, strings.Join(parts, "; "))
			}
			for _, line := range audit.text {
				fmt.Fprint(stdout, line)
			}
		}
	}
	if result.Status == "awaiting_human_check" {
		if _, object := entry.Get("human_checks").(ledger.Object); object {
			// B714: Node's `for (const check of entry.human_checks)` runs under
			// --json too and throws on an object; the rows are already written.
			fmt.Fprintln(stderr, "block close: entry.human_checks is not iterable")
			return 1
		}
		if !jsonFlag {
			for _, v := range closeHumanCheckItems(entry.Get("human_checks")) {
				fmt.Fprintf(stdout, "block %s awaiting human check: %s\n", id, v)
			}
			fmt.Fprintf(stdout, "next: code-forge block human-pass %s --run %s --note \"<device check note>\" [--proof <dir-or-file>]\n", id, run)
		}
	} else if result.Status == humancheck.DeferredStatus {
		if !jsonFlag {
			closeDeferredText(stdout, run, id, deferredRow)
		}
	} else {
		text := fmt.Sprintf("block %s %s", id, result.Status)
		if result.Event != "" {
			text += " (" + result.Event + ")"
		}
		if result.Reason != "" {
			text += ": " + result.Reason
		}
		text += "\n"
		if !result.OK {
			fmt.Fprint(stderr, text)
		} else if !jsonFlag {
			fmt.Fprint(stdout, text)
		}
	}
	if result.OK && (result.Status == "closed" || result.Status == humancheck.DeferredStatus) {
		// B1223: a closed block's proof export is not read again; it goes
		// unless proof.export.keep_after_close is true.
		line, warn := closeRemoveExport(home, workspace, id)
		if line != "" && !jsonFlag {
			fmt.Fprint(stdout, line)
		}
		fmt.Fprint(stderr, warn)
	}
	var removedTree ledger.Object
	if result.OK && result.Status != "awaiting_human_check" && flags["remove-worktree"] == true {
		tree := blockObject(entry.Get("worktree"))
		why := blockclose.RemoveWorktree(workspace, blockString(tree.Get("path")))
		row := ledger.Object{{Key: "event", Value: "worktree.removed"}, {Key: "block", Value: id}, {Key: "path", Value: tree.Get("path")}}
		if why == "" {
			row.Set("branch", tree.Get("branch"))
		} else {
			row.Set("event", "worktree.remove_failed")
			row.Set("reason", why)
		}
		if _, err := state.WriteSigned(home, run, row); err != nil {
			return publishError(err)
		}
		if why != "" {
			fmt.Fprintf(stderr, "block %s worktree NOT removed: %s — the block stays closed; the tree stays at %s (commit or clean it, then git worktree remove it)\n", id, why, tree.Get("path"))
			return 1
		}
		if !jsonFlag {
			fmt.Fprintf(stdout, "block %s worktree removed: %s (branch %s kept)\n", id, tree.Get("path"), tree.Get("branch"))
		}
		removedTree = ledger.Object{{Key: "removed", Value: true}, {Key: "path", Value: tree.Get("path")}, {Key: "branch", Value: tree.Get("branch")}}
	}
	if jsonFlag {
		var why any
		if result.Reason != "" {
			why = result.Reason
		}
		out := ledger.Object{{Key: "block", Value: id}}
		if !result.OK {
			out.Set("ok", false)
			out.Set("reason", why)
			if result.Status != "stopped" || len(blockers) > 0 {
				out.Set("blockers", blockers)
			}
		} else {
			out.Set("event", result.Status)
			out.Set("status", result.Status)
			out.Set("reason", why)
			var event any
			if result.Event != "" {
				event = result.Event
			}
			out.Set("close_event", event)
			if proofs := closeRedBaseProofs(run, id, rows, key); len(proofs) > 0 {
				out.Set("proofs", proofs)
			}
			if result.Status == "awaiting_human_check" {
				out.Set("human_checks", entry.Get("human_checks"))
				out.Set("next_command", fmt.Sprintf("code-forge block human-pass %s --run %s --note \"<device check note>\"", id, run))
			}
			if result.Status == humancheck.DeferredStatus {
				out.Set("decision_id", deferredRow.Get("decision_id"))
				out.Set("deferred_human_checks", closeDeferredChecks(run, id, deferredRow))
			}
			if ended {
				blockDoneJSON(&out, record, doneFile)
			}
			if len(gate.Waived) > 0 {
				ws := []any{}
				for _, w := range gate.Waived {
					ws = append(ws, w.Object(true))
				}
				out.Set("reviewed_by_waiver", ws)
			}
			if refs := closeRefutations(run, id, rows, key, top); len(refs) > 0 {
				out.Set("refutations", refs)
			}
			if len(lines) > 0 {
				out.Set("reviewed", lines)
			}
			for _, item := range audit.json {
				out.Set(item[0].(string), item[1])
			}
			if removedTree != nil {
				out.Set("worktree", removedTree)
			}
		}
		if !result.OK && ended {
			blockDoneJSON(&out, record, doneFile)
		}
		data, _ := ledger.Stringify(out, false)
		fmt.Fprintln(stdout, string(data))
	}
	if result.OK {
		return 0
	}
	return 1
}

type closeCheck struct {
	Reason   string
	Blockers []gatecheck.Blocker
}

// Node's routineCloseProblem runs after the ordinary review gate. Its policy
// never promotes a waived/answered file to an approved file.
func closeRoutineProblem(external, run, id string, rows []gatecheck.Row, key []byte, files []gatecheck.File, gate gatecheck.Result, hits []gatecheck.Blocker) string {
	if external != "" {
		return "external reviews"
	}
	problems := []string{}
	waiver, rule, green := false, false, false
	for _, row := range rows {
		if row["run"] != run || row["block"] != id {
			continue
		}
		event := blockString(row["event"])
		waiver = waiver || strings.Contains(event, "waiv")
		rule = rule || event == "rule_break" || event == "rule_break.accepted"
		green = green || event == "gate.done" && row["all_ok"] == true && gatecheck.Verified(row, key)
	}
	if waiver {
		problems = append(problems, "waiver rows for block")
	}
	if rule {
		problems = append(problems, "rule_break or accepted hit for block")
	}
	for _, hit := range hits {
		problems = append(problems, "rule_break "+hit.Detail)
	}
	if !green {
		problems = append(problems, "no signed green gate row")
	}
	for _, b := range gate.Blockers {
		if b.Code == "rule_break" && slices.ContainsFunc(hits, func(h gatecheck.Blocker) bool { return h.Detail == b.Detail }) {
			continue
		}
		problem := b.Code
		if b.File != "" {
			problem += " " + b.File
		}
		problems = append(problems, problem)
	}
	if len(gate.Waived) > 0 {
		problems = append(problems, "reviewed_by_waiver or answered-only file")
	}
	if len(files) == 0 {
		problems = append(problems, "no approved changed files")
	}
	return strings.Join(problems, "; ")
}

func closeTranscript(record, entry ledger.Object, id, given string) (string, bool, error) {
	text, _, missing, err := closeTranscriptAt(record, entry, id, given)
	return text, missing, err
}

// closeTranscriptAt is findTranscript with the file it read (Node's
// transcriptFile: the given path as typed, else the resolved candidate).
func closeTranscriptAt(record, entry ledger.Object, id, given string) (string, string, bool, error) {
	// B583: Node reads the transcript with readFile(file, 'utf8'): each
	// maximal invalid UTF-8 subpart is one U+FFFD (the WHATWG decoder).
	if given != "" {
		data, err := os.ReadFile(given)
		return jsDecode(data), given, false, err
	}
	workspace, run := blockString(record.Get("workspace")), blockString(record.Get("run_id"))
	paths := []string{}
	if p := blockString(entry.Get("transcript")); p != "" {
		if !filepath.IsAbs(p) {
			p = filepath.Join(workspace, p)
		}
		// path.resolve normalizes an absolute path as well.
		paths = append(paths, filepath.Clean(p))
	}
	paths = append(paths, filepath.Join(workspace, ".code-forge/runs", run, id+".log"))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err == nil {
			return jsDecode(data), p, false, nil
		}
		if !os.IsNotExist(err) {
			return "", "", false, err
		}
	}
	return "", "", true, nil
}

// closeTranscriptReadMessage is Node's readFile error text: errno, reason and
// syscall, with the path only on open (a read of a directory has no path).
func closeTranscriptReadMessage(err error) string {
	message := blockIOMessage(err)
	var pathErr *os.PathError
	if errors.As(err, &pathErr) && pathErr.Op == "read" {
		message = strings.TrimSuffix(message, " '"+pathErr.Path+"'")
	}
	return message
}

func closeTextSafe(text string) bool {
	// Node redacts commands in coder.tests and done-file reasons. Delegate before
	// publication if a report can require the secret scrubber's larger vocabulary.
	return !regexp.MustCompile(`sk-|xai-|xox[baprs]-|gh[opsu]_|github_pat_|AKIA|AIza|eyJ`).MatchString(text)
}

func closeHighPaths(workspace, base string) ([]any, error) {
	return gatecheck.HighPaths(workspace, base, version)
}

// closeConfigRefusal turns HighPaths' config refusal into close's
// config_invalid refusal (B781); any other error is not one.
func closeConfigRefusal(err error) (*state.Error, bool) {
	var refusal *gatecheck.ConfigRefusal
	if !errors.As(err, &refusal) {
		return nil, false
	}
	return &state.Error{Code: "config_invalid", Message: refusal.Message}, true
}

func closeExcluded(cfg map[string]any, file string) bool {
	patterns := []string{"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb", "composer.lock", "Cargo.lock", "Gemfile.lock", "poetry.lock", "uv.lock", "go.sum", "Package.resolved", "Podfile.lock", "pubspec.lock", "mix.lock", "flake.lock"}
	if values, ok := blockMap(cfg["review"])["exclude"].([]any); ok {
		patterns = []string{}
		for _, v := range values {
			patterns = append(patterns, blockString(v))
		}
	}
	for _, p := range patterns {
		if p == file || p == "**/"+filepath.Base(file) || p == filepath.Base(file) {
			return true
		}
	}
	// Any configured complex pattern stays with Node, even if this file might not match.
	return len(patterns) > 0 && blockMap(cfg["review"])["exclude"] != nil
}

// closeQueuePins is closeBlock's pin check over the counted rows and the
// queued tickets' claims (src/state/block.mjs). err is what Node throws there:
// readTicket's WorkerError, a read or JSON.parse error of a claim file, or a
// TypeError of the run record's worker pins (B720).
func closeQueuePins(home, run, id string, record ledger.Object, rows []gatecheck.Row, event, reason *string, top string) error {
	if err := cqpCheckWorkerPinThrow(record); err != nil {
		return err
	}
	var pins []any
	pinsIsText := false
	if workers, has := cqpGet(record, "workers"); has && workers != nil {
		switch x := workers.(type) {
		case []any:
			pins = x
		case string:
			pinsIsText = true
			pins = cqpChars(x)
		default:
			return errors.New("pins is not iterable")
		}
	} else if w := record.Get("worker"); cqpTruthy(w) {
		pins = []any{w}
	}
	reviewPins := slices.Clone(pins)
	if history, has := cqpGet(record, "worker_history"); has && history != nil {
		switch x := history.(type) {
		case []any:
			reviewPins = append(reviewPins, x...)
		case string:
			reviewPins = append(reviewPins, cqpChars(x)...)
		default:
			return errors.New("(record.worker_history ?? []) is not iterable")
		}
	}
	for _, r := range rows {
		worker, has := r["worker"]
		if r["block"] != id || r["event"] != "review.result" || gatecheck.NeverReviewed(r) || !has {
			continue
		}
		pid, started := cqpOptional(worker, "pid"), cqpOptional(worker, "started_at")
		named := false
		for _, p := range reviewPins {
			got, err := cqpProp(p, "pid")
			if err != nil {
				return err
			}
			if cqpStrictEq(got, pid) {
				at, _ := cqpProp(p, "started_at")
				if cqpSameStart(at, started) {
					named = true
					break
				}
			}
		}
		if !named {
			*event, *reason = "worker.replaced", "a counted review result does not name a pinned worker"
			break
		}
	}
	if *event != "" {
		return nil
	}
	dir := filepath.Join(top, ".code-forge/queue")
	names, err := queue.TicketNames(dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		ticket := strings.TrimSuffix(name, ".json")
		queued, err := queue.ReadTicket(dir, ticket)
		if err != nil {
			return err
		}
		if queued["run"] != run || queued["block"] != id {
			continue
		}
		sum := sha256.Sum256([]byte("ticket\x00" + run + "\x00" + ticket))
		data, e := os.ReadFile(filepath.Join(home, ".code-forge/locks", hex.EncodeToString(sum[:])+".lock"))
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			return errors.New(blockIOMessage(e))
		}
		text := jsonx.DecodeUTF8(data)
		if message, bad := review.JSONParseMessage(text); bad {
			return errors.New(message)
		}
		claim, e := jsonx.Parse(text)
		if e != nil {
			return e
		}
		if pinsIsText {
			return errors.New("pins.find is not a function")
		}
		var owner any
		for _, p := range pins {
			pid, err := cqpProp(p, "pid")
			if err != nil {
				return err
			}
			claimPid, err := cqpProp(claim, "pid")
			if err != nil {
				return err
			}
			if !cqpStrictEq(pid, claimPid) {
				continue
			}
			at, _ := cqpProp(p, "started_at")
			start, _ := cqpProp(claim, "start")
			if cqpSameStart(at, start) {
				owner = p
				break
			}
		}
		if !cqpTruthy(owner) {
			continue
		}
		if _, why := blockclose.Pin(ledger.Object{{Key: "worker", Value: owner}}, nil, statusStart); why != "" {
			pid, _ := cqpProp(owner, "pid")
			*event, *reason = "worker.down", fmt.Sprintf("dead pinned worker pid %s holds ticket %s", cqpString(pid), ticket)
			return nil
		}
	}
	return nil
}

// cqpUndefined is a property JavaScript reads as undefined.
type cqpUndefined struct{}

// cqpGet is a run record property and whether the record has it.
func cqpGet(o ledger.Object, key string) (any, bool) {
	for _, f := range o {
		if f.Key == key {
			return f.Value, true
		}
	}
	return cqpUndefined{}, false
}

// cqpProp is v[key] for a JSON value: undefined when v has no such own
// property, the TypeError when v is null or undefined.
func cqpProp(v any, key string) (any, error) {
	switch x := v.(type) {
	case cqpUndefined:
		return nil, fmt.Errorf("Cannot read properties of undefined (reading '%s')", key)
	case nil:
		return nil, fmt.Errorf("Cannot read properties of null (reading '%s')", key)
	case ledger.Object:
		val, _ := cqpGet(x, key)
		return val, nil
	case map[string]any:
		if val, has := x[key]; has {
			return val, nil
		}
	}
	return cqpUndefined{}, nil
}

// cqpOptional is v?.[key].
func cqpOptional(v any, key string) any {
	val, err := cqpProp(v, key)
	if err != nil {
		return cqpUndefined{}
	}
	return val
}

// cqpSameStart compares the start texts of two records: equal, or apart by a
// time zone (B1313: a pin written in a shell of another zone).
func cqpSameStart(a, b any) bool {
	x, isText := a.(string)
	y, alsoText := b.(string)
	return cqpStrictEq(a, b) || isText && alsoText && testslot.SameStartText(x, y)
}

// cqpStrictEq is ===; two parsed objects or arrays are never the same object.
func cqpStrictEq(a, b any) bool {
	switch x := a.(type) {
	case cqpUndefined:
		_, ok := b.(cqpUndefined)
		return ok
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	}
	return false
}

// cqpTruthy is JavaScript's Boolean(v) for a JSON value.
func cqpTruthy(v any) bool {
	switch x := v.(type) {
	case cqpUndefined, nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	}
	return true
}

// cqpString is String(v) for a primitive (the pid in the dead worker reason
// equals the claim's, so it is never an object).
func cqpString(v any) string {
	switch x := v.(type) {
	case cqpUndefined:
		return "undefined"
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return jsonx.Number(x)
	case string:
		return x
	}
	return "[object Object]"
}

// cqpChars is [...s]: one string per code point (a lone surrogate alone).
func cqpChars(s string) []any {
	out := []any{}
	units := jsonx.Units(s)
	for i := 0; i < len(units); i++ {
		n := 1
		if units[i] >= 0xD800 && units[i] < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
			n = 2
		}
		out = append(out, string(utf16.Decode(units[i:i+n])))
		i += n - 1
	}
	return out
}

// cqpCheckWorkerPinThrow is the TypeError checkWorkerPin throws before its
// result: record.workers?.length > 1 on a value with no .some (a string, or
// an object whose length reads above 1), or an array whose null entry comes
// before any entry with an invalid pid (pins.some reads null.pid).
func cqpCheckWorkerPinThrow(record ledger.Object) error {
	workers, _ := cqpGet(record, "workers")
	switch x := workers.(type) {
	case []any:
		if len(x) <= 1 {
			return nil
		}
		for _, p := range x {
			pid, err := cqpProp(p, "pid")
			if err != nil {
				return err
			}
			n, ok := pid.(float64)
			if !ok || n != math.Trunc(n) || math.IsInf(n, 0) || n <= 1 {
				return nil
			}
		}
	case string:
		if len(jsonx.Units(x)) > 1 {
			return errors.New("pins.some is not a function")
		}
	case ledger.Object:
		length, has := cqpGet(x, "length")
		if !has {
			return nil
		}
		n, err := cqpNumber(length)
		if err != nil {
			return err
		}
		if n > 1 {
			return errors.New("pins.some is not a function")
		}
	}
	return nil
}

// cqpNumber is Number(v) for a JSON value: an object or array through its
// string form, an object with its own toString key throws.
func cqpNumber(v any) (float64, error) {
	switch x := v.(type) {
	case cqpUndefined:
		return math.NaN(), nil
	case nil, bool, float64, string:
		return apJSNumber(x), nil
	}
	s, err := cqpObjectString(v)
	if err != nil {
		return 0, err
	}
	return apJSNumber(s), nil
}

func cqpObjectString(v any) (string, error) {
	switch x := v.(type) {
	case ledger.Object:
		if _, own := cqpGet(x, "toString"); own {
			return "", errors.New("Cannot convert object to primitive value")
		}
		return "[object Object]", nil
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			switch y := e.(type) {
			case nil:
			case ledger.Object, []any:
				s, err := cqpObjectString(y)
				if err != nil {
					return "", err
				}
				parts[i] = s
			default:
				parts[i] = cqpString(y)
			}
		}
		return strings.Join(parts, ","), nil
	}
	return cqpString(v), nil
}

func closeReviewedLines(run, id, top, qdir string, entry ledger.Object, files []gatecheck.File, waived []gatecheck.Waived, inTree, passed bool) ([]any, []string) {
	lines, warnings := []any{}, []string{}
	if !passed {
		return lines, warnings
	}
	for _, f := range files {
		p := ticket.Parts{Run: run, Block: id, File: f.File, ContentHash: f.Hash}
		if inTree {
			p.Tree = &top
		}
		if rev, ok := entry.Get("acceptance_revision").(string); ok {
			p.AcceptanceRevision = &rev
		}
		hash, err := gitx.ContentHash(top, f.File)
		identity, e := queue.Identity(qdir, p)
		if err != nil || hash != f.Hash || e != nil {
			warnings = append(warnings, "WARN no ticket for "+f.File+"\n")
			continue
		}
		via := "approved"
		for _, w := range waived {
			if w.File == f.File && w.Hash == f.Hash {
				via = "waiver"
				if w.By == nil {
					via = "answered"
				}
			}
		}
		lines = append(lines, ledger.Object{{Key: "file", Value: f.File}, {Key: "ticket", Value: identity}, {Key: "via", Value: via}})
	}
	return lines, warnings
}

var closeHandLine = regexp.MustCompile(`^(?:(?:[-*]|[0-9]{1,9}\.)\s+)?reviewed\s+(\S+)\s+ticket\s+([0-9a-fA-F]{24})$`)

func closeReport(text, run, id, qdir string, files []gatecheck.File, lines []any, rows []gatecheck.Row, key []byte) (closeCheck, []string) {
	tickets := map[string]string{}
	order := []string{}
	current := map[string]string{}
	for _, f := range files {
		current[f.File] = f.Hash
	}
	for _, v := range lines {
		l := v.(ledger.Object)
		file := blockString(l.Get("file"))
		tickets[file] = blockString(l.Get("ticket"))
		order = append(order, file)
	}
	for _, r := range rows {
		file := blockString(r["file"])
		hash, has := current[file]
		if r["event"] == "review.result" && r["run"] == run && r["block"] == id && r["status"] == "reviewed" && r["approved"] == true && has && r["content_hash"] == hash && regexp.MustCompile(`^[0-9a-f]{24}$`).MatchString(blockString(r["ticket"])) && gatecheck.Verified(r, key) {
			if _, had := tickets[file]; !had {
				order = append(order, file)
			}
			tickets[file] = blockString(r["ticket"])
		}
	}
	hand, other := closeReportTickets(text, files), map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		m := closeHandLine.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(line, "`", "")))
		if m != nil {
			if ticket, ok := tickets[m[1]]; ok && ticket != m[2] {
				other[m[1]] = true
			}
		}
	}
	// B405: a file with neither a report line nor a tool or ledger ticket is
	// credited by its latest done review-file ticket for the current content.
	need := map[string]string{}
	for _, f := range files {
		if !hand[f.File] && tickets[f.File] == "" {
			need[f.File] = f.Hash
		}
	}
	for file, ticket := range closeDoneTickets(qdir, run, id, need) {
		tickets[file] = ticket
	}
	missing := []string{}
	blockers := []gatecheck.Blocker{}
	for _, f := range files {
		if !hand[f.File] && tickets[f.File] == "" {
			missing = append(missing, f.File)
			blockers = append(blockers, gatecheck.Blocker{Code: "coder_report_failed", File: f.File, Detail: "coder report FAILED: no review-file ticket id for " + f.File})
		}
	}
	if len(missing) > 0 {
		return closeCheck{"coder report FAILED: no review-file ticket id for " + strings.Join(missing, ", "), blockers}, nil
	}
	warnings := []string{}
	for _, file := range order {
		if other[file] {
			warnings = append(warnings, "WARN report ticket mismatch "+file+"\n")
		}
	}
	return closeCheck{}, warnings
}

// closeDoneTickets returns, per wanted file, the latest (by enqueued_at, then
// id) review-file ticket of this run and block for the wanted content hash that
// has a done marker for a real review. It only reads the queue; an unreadable
// queue, ticket or marker credits nothing.
func closeDoneTickets(qdir, run, id string, want map[string]string) map[string]string {
	found := map[string]string{}
	if len(want) == 0 || qdir == "" {
		return found
	}
	names, err := os.ReadDir(qdir)
	if err != nil {
		return found
	}
	at := map[string]string{}
	for _, name := range names {
		if !closeTicketFile.MatchString(name.Name()) {
			continue
		}
		ticket := strings.TrimSuffix(name.Name(), ".json")
		var t map[string]any
		data, e := os.ReadFile(filepath.Join(qdir, name.Name()))
		if e != nil || json.Unmarshal(data, &t) != nil || t == nil {
			continue
		}
		file := blockString(t["file"])
		hash, ok := want[file]
		if !ok || t["run"] != run || t["block"] != id || t["content_hash"] != hash || t["kind"] != nil {
			continue
		}
		var marker map[string]any
		data, e = os.ReadFile(filepath.Join(qdir, ticket+".done"))
		if e != nil || json.Unmarshal(data, &marker) != nil || marker == nil || marker["ticket"] != ticket || blockString(marker["status"]) == "" || gatecheck.NeverReviewed(marker) || marker["status"] == "refused" {
			continue
		}
		when := blockString(t["enqueued_at"])
		if prev, had := found[file]; !had || when > at[file] || when == at[file] && ticket > prev {
			found[file], at[file] = ticket, when
		}
	}
	return found
}

var closeTicketFile = regexp.MustCompile(`^[0-9a-f]{24}\.json$`)

func closeWord(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}
func closeTokenBoundary(line string, start, end int) bool {
	if start > 0 && (closeWord(line[start-1]) || strings.ContainsRune("./-", rune(line[start-1]))) {
		return false
	}
	if end < len(line) && (closeWord(line[end]) || strings.ContainsRune("/-", rune(line[end])) || line[end] == '.' && end+1 < len(line) && closeWord(line[end+1])) {
		return false
	}
	return true
}

var closeInlineTicket = regexp.MustCompile(`[0-9a-f]{24}`)

// missingReviewTickets accepts an inline ticket when exactly one owned path is
// named on the line; the stricter hand-line grammar is only for mismatch warnings.
func closeReportTickets(text string, files []gatecheck.File) map[string]bool {
	ticketed := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		hits := []string{}
		replaced := ""
		for _, f := range files {
			remaining := line
			offset := 0
			found := false
			var clean strings.Builder
			for offset < len(line) {
				at := strings.Index(line[offset:], f.File)
				if at < 0 {
					break
				}
				start := offset + at
				end := start + len(f.File)
				if closeTokenBoundary(line, start, end) {
					clean.WriteString(line[offset:start])
					clean.WriteByte(' ')
					found = true
				} else {
					clean.WriteString(line[offset:end])
				}
				offset = end
			}
			if found {
				clean.WriteString(line[offset:])
				remaining = clean.String()
				hits = append(hits, f.File)
				replaced = remaining
			}
		}
		if len(hits) != 1 {
			continue
		}
		for _, span := range closeInlineTicket.FindAllStringIndex(replaced, -1) {
			if closeTokenBoundary(replaced, span[0], span[1]) {
				ticketed[hits[0]] = true
			}
		}
	}
	return ticketed
}

var closeComplete = regexp.MustCompile(`^===BLOCK\s+(\S+)\s+COMPLETE===$`)
var closeFailed = regexp.MustCompile(`^===BLOCK\s+(\S+)\s+FAILED:\s*(.*?)\s*===$`)
var closeTests = regexp.MustCompile(`^TESTS\s+(\S.*?)\s+exit=(0|[1-9][0-9]{0,2})$`)

func closeCoderTests(report any, id string, data []byte, readErr error) (command, reason string, supported bool) {
	if _, ok := report.(string); !ok {
		return "", "coder report FAILED: context.require_coder_tests needs --report", true
	}
	if readErr != nil {
		return "", "coder report FAILED: --report cannot be read", true
	}
	text := string(data)
	// parseSentinel decodes JSON envelopes, but its malformed-line scan does not.
	// Delegate that uncommon dialect rather than merging the two segments.
	if json.Valid(data) {
		return "", "", false
	}
	complete, lastCommand, lastMalformed, malformed := false, "", "", ""
	exit, lastExit := -1, -1
	pending := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		c, f := closeComplete.FindStringSubmatch(line), closeFailed.FindStringSubmatch(line)
		if c != nil || f != nil {
			block := ""
			if c != nil {
				block = c[1]
			} else {
				block = f[1]
			}
			if block == id {
				complete = c != nil
				lastCommand = pending
				lastExit = exit
				lastMalformed = malformed
			}
			pending, exit, malformed = "", -1, ""
			continue
		}
		m := closeTests.FindStringSubmatch(line)
		valid := false
		if m != nil {
			n, _ := strconv.Atoi(m[2])
			if n <= 255 {
				pending, exit = m[1], n
				valid = true
			}
		}
		if strings.HasPrefix(line, "TESTS ") && !valid {
			malformed = line
			if len(malformed) > 120 {
				malformed = malformed[:120]
			}
		}
	}
	if !complete {
		return "", "coder report FAILED: no ===BLOCK " + id + " COMPLETE=== sentinel", true
	}
	if lastMalformed != "" {
		return "", "coder report FAILED: TESTS line malformed: " + lastMalformed, true
	}
	if lastCommand == "" {
		return "", "coder report FAILED: no TESTS line", true
	}
	if lastExit != 0 {
		return "", fmt.Sprintf("coder report FAILED: TESTS exit=%d", lastExit), true
	}
	return lastCommand, "", true
}

var closeGateTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)

func closeTestGate(top, base, run, id string, entry ledger.Object, rows []gatecheck.Row, fileSets ...[]gatecheck.File) (closeCheck, bool) {
	var files []gatecheck.File
	for _, set := range fileSets {
		files = append(files, set...)
	}
	needsTests := closeOwnsGoTests(entry, files)
	lastRebase := -1
	for i, r := range rows {
		if r["block"] == id && r["event"] == "block.rebase" {
			lastRebase = i
		}
	}
	green := []gatecheck.Row{}
	for i, r := range rows {
		// A CI receipt proves only its exact SHA and must be checked through
		// the CI read path again, never reused as a timestamp-based local gate.
		if i > lastRebase && r["block"] == id && r["event"] == "gate.done" && r["source"] != "ci" && r["all_ok"] == true && (!needsTests || closeRanTestGate(r)) {
			green = append(green, r)
		}
	}
	if len(green) > 0 {
		args := []string{"log", "-1", "--format=%ct", base + "..HEAD", "--"}
		for _, v := range entry.Get("owned_files").([]any) {
			args = append(args, blockString(v))
		}
		commit, err := gitx.Run(top, args...)
		if err == nil {
			commit = strings.TrimSpace(commit)
			seconds, e := strconv.ParseInt(commit, 10, 64)
			if commit == "" {
				return closeCheck{}, true
			}
			if e == nil {
				for _, r := range green {
					// Node explicitly accepts non-finite Date.parse results for legacy
					// rows. Missing/null and empty timestamps are known invalid dates.
					if r["ts"] == nil || r["ts"] == "" {
						return closeCheck{}, true
					}
					text, ok := r["ts"].(string)
					at, e := time.Parse(time.RFC3339Nano, text)
					if !ok || e != nil || !closeGateTimestamp.MatchString(text) {
						// Date.parse accepts more formats and coerces non-strings.
						// Let Node distinguish an invalid date from a stale one.
						return closeCheck{}, false
					}
					if at.UnixMilli() > seconds*1000 {
						return closeCheck{}, true
					}
				}
			}
		}
	}
	reason := fmt.Sprintf("no green gates run; run: code-forge gates run --run %s --block %s", run, id)
	return closeCheck{reason, []gatecheck.Blocker{{Code: "no_green_gates", Detail: reason}}}, true
}

var closeShellSafe = regexp.MustCompile(`^[\w./:@=-]+$`)

func closeCommand(args []string) string {
	out := []string{}
	for _, arg := range args {
		if !closeShellSafe.MatchString(arg) {
			arg = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
		out = append(out, arg)
	}
	return strings.Join(out, " ")
}
func closeDash(v any) any {
	if v == nil {
		return "-"
	}
	if _, isText := v.(string); !isText {
		// Node prints a late or cap row's file as String(file).
		return gatecheck.JSString(v, true)
	}
	return v
}

// closeLandThrows prints Node's error when closeBlockers throws building a
// late or cap fix line (landCommand on a file that is not text); Node's
// refused close wrote nothing and the command exits 1 (B590).
func closeLandThrows(problems []gatecheck.Blocker, stderr io.Writer) bool {
	for _, p := range problems {
		if gatecheck.LandThrows(p) {
			fmt.Fprintln(stderr, "block close: arg.replaceAll is not a function")
			return true
		}
	}
	return false
}

func closeBlockersJSON(problems []gatecheck.Blocker, id, run string, flags map[string]any, entry ledger.Object) []any {
	return closeBlockersRows(problems, id, run, flags, entry, false)
}

// closeBlockersRows is the blocker list; withClearsBy adds each row's
// clears_by from the same table row as its fix (B622: ready, preflight and
// the --dry-run previews).
func closeBlockersRows(problems []gatecheck.Blocker, id, run string, flags map[string]any, entry ledger.Object, withClearsBy bool) []any {
	out := []any{}
	seen := map[string]bool{}
	for _, p := range problems {
		detailKey := p.Detail
		if p.Code == "unowned_change" {
			detailKey = ""
		}
		file, finding := closeBlockerValues(p)
		var detailValue any = detailKey
		if p.Code == "unowned_change" {
			detailValue = nil
		}
		encoded, _ := ledger.Stringify([]any{p.Code, file, finding, detailValue}, false)
		if seen[string(encoded)] {
			continue
		}
		seen[string(encoded)] = true
		fix, clearsBy := blockerFix(blockerFixInput{p: p, id: id, run: run, flags: flags, entry: entry})
		detail := p.Detail
		if detail == "" {
			detail = p.Finding
		}
		if detail == "" {
			detail = p.Code
		}
		o := ledger.Object{{Key: "code", Value: p.Code}, {Key: "file", Value: file}, {Key: "detail", Value: detail}}
		if p.Finding != "" {
			o.Set("finding", p.Finding)
		}
		o.Set("fix", fix)
		if withClearsBy {
			o.Set("clears_by", clearsBy)
		}
		out = append(out, o)
	}
	return out
}

// closeBlockerValues is a blocker's file and finding as Node keys and prints
// them: the row's own values for a late or cap row (undefined is null), and
// null for an empty Go field otherwise.
func closeBlockerValues(p gatecheck.Blocker) (file, finding any) {
	if p.Raw != nil {
		if p.Raw.HasFile {
			file = p.Raw.File
		}
		if p.Raw.HasFinding {
			finding = p.Raw.Finding
		}
		return file, finding
	}
	if p.File != "" {
		file = p.File
	}
	if p.Finding != "" {
		finding = p.Finding
	}
	return file, finding
}

func closeWriteDone(home, run, id string, record ledger.Object, result blockclose.Result, lines []any, rows []gatecheck.Row, key []byte, writers ...io.Writer) string {
	stderr := io.Writer(safeStderr)
	if len(writers) > 0 {
		stderr = writers[0]
	}
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
		fmt.Fprintf(stderr, "warning: done file not written: block id %s cannot name a done file\n", statusQuote(id))
		return ""
	}
	var spent, unknown, findings any
	values, err := closeDoneRows(home, run, id, record)
	if err == nil {
		all := []gatecheck.Row{}
		sessions := []ledger.Row{}
		for _, v := range values {
			if r, ok := v.(map[string]any); ok {
				all = append(all, r)
				if r["block"] == id && (r["event"] == "session" || r["event"] == "session.background") {
					sessions = append(sessions, r)
				}
			}
		}
		mapping, e := statusMap(record)
		if e == nil {
			mapping["blocks"] = map[string]any{}
			if facts, ok := runstatus.Compute(mapping, sessions, home); ok {
				spent, unknown = facts.Get("spent_usd"), facts.Get("unknown_usd_sessions")
			}
		}
		findings = blockclose.Findings(run, id, all, key)
	}
	workspace := blockString(record.Get("workspace"))
	tree := blockString(blockObject(blockObject(blockObject(record.Get("blocks")).Get(id)).Get("worktree")).Get("path"))
	if tree == "" {
		tree = workspace
	}
	var commit any
	if out, e := gitx.Run(tree, "rev-parse", "--verify", "HEAD"); e == nil && blockCommit.MatchString(strings.TrimSpace(out)) {
		commit = strings.TrimSpace(out)
	}
	if sha := blockString(blockObject(blockObject(record.Get("blocks")).Get(id)).Get("landed_sha")); sha != "" {
		commit = sha
	}
	event := result.Event
	if event == "" {
		if result.Status == "stopped" {
			event = "block.stop"
		} else {
			event = "block.close"
		}
	}
	var reason any
	if result.Reason != "" {
		reason = result.Reason
	}
	o := ledger.Object{{Key: "block", Value: id}, {Key: "run_id", Value: run}, {Key: "status", Value: result.Status}, {Key: "event", Value: event}, {Key: "reason", Value: reason}, {Key: "commit", Value: commit}, {Key: "spent_usd", Value: spent}, {Key: "unknown_usd_sessions", Value: unknown}, {Key: "findings", Value: findings}, {Key: "at", Value: at}}
	if result.OK && len(lines) > 0 {
		o.Set("reviewed", lines)
	}
	file := filepath.Join(home, ".code-forge/runs", run, "blocks", id+".done.json")
	dir := filepath.Dir(file)
	err = os.MkdirAll(dir, 0700)
	if err != nil {
		if st, e := os.Stat(dir); e == nil && !st.IsDir() {
			err = syscall.EEXIST
		}
	}
	if err == nil {
		tmp := filepath.Join(dir, "."+filepath.Base(file)+"."+strconv.Itoa(os.Getpid())+"."+strconv.FormatInt(time.Now().UnixMilli(), 10)+".tmp")
		defer os.Remove(tmp)
		data, _ := ledger.Stringify(o, false)
		err = os.WriteFile(tmp, append(data, '\n'), 0600)
		if err == nil {
			err = os.Rename(tmp, file)
			if err != nil {
				if st, e := os.Stat(file); e == nil && st.IsDir() {
					err = syscall.EISDIR
				}
			}
		}
	}
	if err != nil {
		code := "UNKNOWN"
		var errno syscall.Errno
		if errors.As(err, &errno) {
			code = blockErrno(errno)
		}
		fmt.Fprintln(stderr, "warning: done file not written:", code)
		return ""
	}
	return file
}

func closeWarnMovedBase(workspace string, entry ledger.Object, id, run string, writers ...io.Writer) {
	stderr := io.Writer(safeStderr)
	if len(writers) > 0 {
		stderr = writers[0]
	}
	branch := blockString(entry.Get("base_branch"))
	if branch == "" {
		return
	}
	head, err := gitx.Run(workspace, "rev-parse", "--verify", "--end-of-options", "refs/heads/"+branch+"^{commit}")
	if err != nil || strings.TrimSpace(head) == entry.Get("base_sha") {
		return
	}
	// See warnMovedBase in Node: this is advisory and runs only after publication.
	tree := blockString(blockObject(entry.Get("worktree")).Get("path"))
	if tree == "" {
		tree = workspace
	}
	blockHead, e := gitx.Run(tree, "rev-parse", "--verify", "HEAD^{commit}")
	if e != nil {
		return
	}
	_, e = gitx.Run(workspace, "merge-base", "--is-ancestor", strings.TrimSpace(head), strings.TrimSpace(blockHead))
	var command *gitx.CommandError
	if !errors.As(e, &command) || command.Code != 1 {
		return
	}
	count, e := gitx.Run(workspace, "rev-list", "--count", blockString(entry.Get("base_sha"))+".."+strings.TrimSpace(head))
	if e != nil || !regexp.MustCompile(`^[0-9]+$`).MatchString(strings.TrimSpace(count)) {
		return
	}
	fmt.Fprintf(stderr, "WARN block %s: base moved: %s is %s commit(s) ahead of the block base; run: code-forge block rebase %s --run %s\n", id, branch, strings.TrimSpace(count), id, run)
}

// Done-file facts use the daemon snapshot, independently of close's gate rows.
// An unavailable daemon returns no answer, so the ledger remains the fallback.
func closeDoneRows(home, run, id string, record ledger.Object) ([]any, error) {
	cfg, _ := blockSnapshot(record)
	if daemonclient.Enabled(cfg) {
		if reply, err := daemonclient.Request(run, map[string]any{"method": "rows", "block": id}, 6500*time.Millisecond); err == nil {
			if rows, ok := reply["rows"].([]any); ok {
				return rows, nil
			}
		}
	}
	return ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), blockString(record.Get("project")))
}

// blockVerbUsage is Node's verbUsage for a block verb with no extra lines.
func blockVerbUsage(sub, form string) string {
	return "usage: code-forge block " + sub + " " + form + " [--json] [--help|-h]\n  --help, -h  Print this usage and exit without changing state.\n  --json      Print one JSON line on success instead of text.\n"
}

// closeAudit is Node's agent waiver, agent reopen and accepted hit report of a
// close. ok is false when --json would print a value whose key order Go lost.
type closeAudit struct {
	text []string
	json [][2]any
}

func closeScalar(v any) bool {
	switch v.(type) {
	case nil, string, float64, bool:
		return true
	}
	return false
}

func closeAuditOf(id string, rows []gatecheck.Row, key []byte, accepted []gatecheck.AcceptedHit, jsonFlag bool, ordered map[uintptr]ledger.Object) (closeAudit, bool) {
	a := closeAudit{}
	// B583: an object value prints with JSON.stringify in the ledger line's
	// key order (closeOrderedRows); an array of plain values keeps its order.
	value := func(r map[string]any, k string) (any, bool) {
		v := r[k]
		if closeScalar(v) || !closeHoldsObject(v) {
			return v, true
		}
		if o, has := ordered[gatecheck.OrderedKey(r)]; has {
			for _, f := range o {
				if f.Key == k {
					return f.Value, true
				}
			}
		}
		return v, false
	}
	field := func(o *ledger.Object, r map[string]any, k string) bool {
		_, has := r[k]
		if !has {
			return true
		}
		v, known := value(r, k)
		o.Set(k, v)
		return known
	}
	waivers := []any{}
	for _, r := range gatecheck.AgentWaivers(rows, id, key) {
		o := ledger.Object{}
		for _, k := range []string{"file", "finding", "severity", "reason", "verdict"} {
			if !field(&o, r, k) && jsonFlag {
				return a, false
			}
		}
		waivers = append(waivers, o)
		_, hasFile := r["file"]
		_, hasFinding := r["finding"]
		_, hasReason := r["reason"]
		_, hasVerdict := r["verdict"]
		a.text = append(a.text, fmt.Sprintf("block %s: agent waiver %s %s reason: %s; verdict: %s\n", id, gatecheck.JSString(r["file"], hasFile), gatecheck.JSString(r["finding"], hasFinding), gatecheck.JSString(r["reason"], hasReason), gatecheck.JSString(r["verdict"], hasVerdict)))
	}
	reopens := []any{}
	for _, r := range gatecheck.AgentReopens(rows, id, key) {
		o := ledger.Object{}
		for _, k := range []string{"file", "reason"} {
			if !field(&o, r, k) && jsonFlag {
				return a, false
			}
		}
		verdict, hasVerdict := r["verdict"]
		said, saidOK := any(nil), false
		if m, isMap := verdict.(map[string]any); isMap {
			said, saidOK = m["verdict"]
		}
		if v, known := value(r, "verdict"); hasVerdict && known && !closeScalar(verdict) {
			o.Set("verdict", v)
		} else if m, isMap := verdict.(map[string]any); isMap {
			// Node writes {verdict, reason}; any other shape keeps its order with Node.
			ordered := ledger.Object{}
			for k, v := range m {
				if (k != "verdict" && k != "reason") || !closeScalar(v) {
					if jsonFlag {
						return a, false
					}
				}
			}
			for _, k := range []string{"verdict", "reason"} {
				if v, has := m[k]; has {
					ordered.Set(k, v)
				}
			}
			o.Set("verdict", ordered)
		} else if hasVerdict {
			if !closeScalar(verdict) && jsonFlag {
				return a, false
			}
			o.Set("verdict", verdict)
		}
		reopens = append(reopens, o)
		_, hasFile := r["file"]
		_, hasReason := r["reason"]
		a.text = append(a.text, fmt.Sprintf("agent reopen %s: %s (verdict: %s)\n", gatecheck.JSString(r["file"], hasFile), gatecheck.JSString(r["reason"], hasReason), gatecheck.JSString(said, saidOK)))
	}
	hits := []any{}
	for _, h := range accepted {
		hit := ledger.Object{{Key: "rule", Value: h.Rule}, {Key: "line", Value: h.Line}, {Key: "reason", Value: h.Reason}}
		by := "human"
		if h.By == "autopilot" {
			// B390: Node's JSON shape for human acceptances stays unchanged.
			by = h.By
			hit.Set("by", by)
		}
		hits = append(hits, hit)
		a.text = append(a.text, fmt.Sprintf("accepted rule_break %s transcript line %d: %s (by: %s)\n", h.Rule, h.Line, gatecheck.JSString(h.Reason, true), by))
	}
	for _, item := range [][2]any{{"agent_waivers", waivers}, {"agent_reopens", reopens}, {"accepted_hits", hits}} {
		if len(item[1].([]any)) > 0 {
			a.json = append(a.json, item)
		}
	}
	return a, true
}

// closeTreeHead is Node's assertOnBranch read: git symbolic-ref -q HEAD in the
// tree, never above it. "" is a detached HEAD or no worktree; known is false
// when git could not run (Node's git-failed, which stays on the hand-over).
func closeTreeHead(top string) (head string, known bool) {
	env := append(gitx.ChildEnv(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(top))
	out, err := gitx.WithEnv(top, env, "-C", top, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		var command *gitx.CommandError
		if errors.As(err, &command) && command.Code > 0 {
			return "", true
		}
		return "", false
	}
	return strings.TrimSpace(out), true
}

// closeLedgerReadMessage is Node's readAllRows errno text: readdir names the
// ledger directory as scandir, readFile's read drops the path, open keeps it.
// ok is false for anything else (a parse error), which stays on the hand-over.
func closeLedgerReadMessage(err error, dir string) (string, bool) {
	var pathErr *os.PathError
	var errno syscall.Errno
	if !errors.As(err, &pathErr) || !errors.As(err, &errno) {
		return "", false
	}
	if pathErr.Path == dir {
		return blockIOMessage(&os.PathError{Op: "scandir", Path: dir, Err: errno}), true
	}
	return closeTranscriptReadMessage(err), true
}

// closeHumanCheckItems is Node's `for (const check of entry.human_checks)`
// with each item as its template literal prints it (B697): an array's items
// through String(), a string's code points.
func closeHumanCheckItems(v any) []string {
	out := []string{}
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			out = append(out, closeJSString(item))
		}
	case string:
		for _, r := range x {
			out = append(out, string(r))
		}
	}
	return out
}

// closeJSString is JavaScript's String(value) for a decoded state value.
func closeJSString(v any) string {
	switch x := v.(type) {
	case ledger.Object, map[string]any:
		return "[object Object]"
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if item != nil {
				parts[i] = closeJSString(item)
			}
		}
		return strings.Join(parts, ",")
	}
	return gatecheck.JSString(v, true)
}

// closeRequeue is the close's requeueStoppedFiles and --wait-block join
// (B717). joined: files restarted and the join finished, so the rows are read
// again; code: the join did not finish (Node's "automatic requeue did not
// finish", already printed); handed: a value only Node reads (err says which;
// errRequeueExclusion is the gate's close-excluded-file case), found before
// any write. A preflight or dry run only checks: a dry run that would restart
// a review hands over (it never writes).
func closeRequeue(step *landStep, home, run, id, mainTop, top, cwd string, rows []gatecheck.Row, stderr io.Writer) (joined bool, code int, handed bool, err error) {
	o := reviewRequeue{home: home, repoRoot: mainTop, run: run, block: id, tree: top, files: gatecheck.ReviewedFiles(rows, id), print: stderr}
	if step != nil && (step.preflight || step.dry != nil) {
		restarted, err := o.pass(true)
		var se *state.Error
		switch {
		case errors.As(err, &se):
			return false, 0, false, err
		case errors.Is(err, queue.ErrScript):
			// B730: the real run fails with Node's TypeError, before any write.
			return false, 0, false, nil
		case err != nil:
			return false, 0, true, err
		case step.dry != nil && len(restarted) > 0:
			return false, 0, true, nil
		}
		return false, 0, false, nil
	}
	restarted, err := reviewRequeueStopped(o)
	if errors.Is(err, errRequeueUnsupported) {
		return false, 0, true, err
	}
	if err != nil || len(restarted) == 0 {
		return false, 0, false, err
	}
	answer := reviewBlockJoined{handed: true, handover: hCloseRequeue}
	if root, ok := reviewRunRootOK(context.Background(), cwd, run); ok { // B1005
		answer = reviewWaitBlockJoin(cwd, root, run, id, 90*time.Second, stderr)
	}
	if answer.handed {
		return false, 0, true, nil
	}
	if answer.refusal != nil || answer.code != 0 || answer.answer.Get("done") != true {
		fmt.Fprintf(stderr, "block %s open: automatic requeue did not finish\n", id)
		return false, max(answer.code, 1), false, nil
	}
	return true, 0, false, nil
}
