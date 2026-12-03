package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/blockops"
	"github.com/ricardov03/code-forge/native/daemon"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/reviewq"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/ticket"
)

// Extend the shared parser for close's auto-claim and decide booleans. Complete token
// groups retain the shared usage precedence, duplicate and inline-value rules.
func closeFlags(args []string) (map[string]any, []string, string) {
	flags, pos := map[string]any{}, []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			pos = append(pos, arg)
			continue
		}
		name, value, inline := strings.Cut(arg[2:], "=")
		if name == "landed" {
			if _, has := flags[name]; has {
				return flags, pos, "--landed given more than once"
			}
			if !inline {
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "--") {
					return flags, pos, "--landed needs a value"
				}
				i++
				value = args[i]
			}
			if value == "" {
				return flags, pos, "--landed needs a value"
			}
			flags[name] = value
			continue
		}
		multi := name == "owned" || name == "tests"
		if _, has := flags[name]; has && !multi {
			return flags, pos, "--" + name + " given more than once"
		}
		if name == "auto-claim" || name == "decide" {
			if inline {
				return flags, pos, "--" + name + " takes no value"
			}
			flags[name] = true
			continue
		}
		end := i + 1
		part, _, message := blockFlags(args[i:end])
		if multi {
			for end < len(args) && !strings.HasPrefix(args[end], "--") {
				end++
			}
		} else if !inline && strings.HasSuffix(message, " needs a value") && end < len(args) && !strings.HasPrefix(args[end], "--") {
			end++
		}
		if end > i+1 {
			part, _, message = blockFlags(args[i:end])
		}
		if message != "" {
			return flags, pos, message
		}
		for key, value := range part {
			if multi {
				previous, _ := flags[key].([]string)
				value = append(previous, value.([]string)...)
			}
			flags[key] = value
		}
		i = end - 1
	}
	return flags, pos, ""
}

func closeMayHaveTerminal() bool {
	return humanTTY()
}

func closeWithFlags(args []string) int {
	// B744: secret-shaped argv text (--run, --reason) runs here as Node runs
	// it: Node masks only registered secrets (safeStdout/safeStderr), and the
	// error-log row goes through the same scrubber (was a refusal).
	// B498: both streams are held in one sequence and written in the order
	// the close wrote them, as Node writes them to a shared terminal (an
	// --auto-claim --json claim line on stderr comes before the JSON line).
	held := &closeHeld{}
	stderr := &closeErrorBuffer{}
	reason := hCloseAutoClaim
	var endHook func()
	code := closeFlagsStep(args, &landStep{stdout: closeHeldStream{held, nil}, stderr: closeHeldStream{held, stderr}}, &reason, &endHook)
	if code == landHandover {
		// Nothing was printed or written before the read-only boundary, so Node
		// runs the whole close once.
		return blockHandover(append([]string{"close"}, args...), reason)
	}
	before := gatesBreadcrumbName("block close")
	held.flush(safeStdout, safeStderr)
	if endHook != nil {
		endHook()
	}
	if code != 0 {
		var message any
		if stderr.last != "" {
			message = stderr.last
		}
		nativeVerbFailure("block", "close", args, code, message, before)
	}
	return code
}

// closeHeld keeps a close's stdout and stderr writes in the order they came.
type closeHeld struct{ chunks []closeChunk }
type closeChunk struct {
	toErr bool
	data  []byte
}

func (h *closeHeld) flush(stdout, stderr io.Writer) {
	for _, c := range h.chunks {
		if c.toErr {
			stderr.Write(c.data)
		} else {
			stdout.Write(c.data)
		}
	}
}

// closeHeldStream writes into the sequence; err non-nil marks stderr and also
// keeps its last write.
type closeHeldStream struct {
	held *closeHeld
	err  *closeErrorBuffer
}

func (w closeHeldStream) Write(data []byte) (int, error) {
	w.held.chunks = append(w.held.chunks, closeChunk{w.err != nil, bytes.Clone(data)})
	if w.err != nil {
		w.err.Write(data)
	}
	return len(data), nil
}

// Retain the last write, as the Node router does, rather than treating an earlier
// auto-claimed progress line as part of a later multiline refusal.
type closeErrorBuffer struct {
	bytes.Buffer
	last string
}

func (b *closeErrorBuffer) Write(data []byte) (int, error) {
	if text := jsTrim(string(data)); text != "" {
		b.last = text
	}
	return b.Buffer.Write(data)
}

func closeFlagsStep(args []string, step *landStep, reason *handoverReason, endHook ...*func()) int {
	stdout, stderr := step.writers()
	closeStep := func(s *landStep) int { return blockCloseStepWithReason(args, s, reason, endHook...) }
	flags, pos, message := closeFlags(args)
	if flags["auto-claim"] != true || message != "" || len(pos) == 0 {
		return closeStep(step)
	}
	fallback := func(why handoverReason) int { *reason = why; return landHandover }
	// B684: without a terminal the waived close refuses before any claim.
	// B697: at a terminal Node asks the owner before its claims; Go asks at
	// the same point below, after the whole read-only boundary.
	waived := flags["no-require-reviews"] == true
	if waived && !closeMayHaveTerminal() {
		return closeStep(step)
	}
	// Run the entire close's read-only boundary first, including unsupported
	// flag/config combinations. Even a refused enqueue must not precede it.
	dry := &landStep{preflight: true}
	preflight := closeStep(dry)
	if preflight == landHandover {
		return preflight
	}
	// B498: a refusal Node reaches only after its claims (transcript read,
	// --worker-pid, ...) still claims first, as Node does.
	if preflight != 0 && !dry.pastClaim {
		return closeStep(step)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fallback(hCloseHome)
	}
	run, id := blockString(flags["run"]), pos[0]
	record, err := state.ReadRun(home, run)
	if err != nil {
		return fallback(hCloseError)
	}
	entry := blockObject(blockObject(record.Get("blocks")).Get(id))
	main, err := gitx.RepoTop(blockString(record.Get("workspace")))
	if err != nil {
		return fallback(hCloseRepo)
	}
	top := blockString(blockObject(entry.Get("worktree")).Get("path"))
	if top == "" {
		top = main
	}
	files, err := landClaimFiles(home, run, id, top, main, record, entry)
	if errors.Is(err, errClaimScopeUnchecked) {
		// B697: Node's autoClaimChanges claims nothing without a checked scope
		// (unownedChanges is null); the close runs as without --auto-claim.
		files, err = nil, nil
	}
	if err != nil {
		return fallback(hCloseAutoClaim)
	}
	// B697: Node's claimPath refuses a path it cannot claim (a glob character,
	// a backslash, ...) only when the claim loop reaches it, after the earlier
	// claims and their enqueues; Go claims the same prefix, then refuses.
	var claimErr error
	for i, file := range files {
		if err := blockops.ValidateClaim(file); err != nil {
			files, claimErr = files[:i], err
			break
		}
	}
	if len(files) == 0 && claimErr == nil {
		return closeStep(step)
	}
	// Recheck close against predicted ownership before any claim is signed.
	encoded, _ := ledger.Stringify(record, false)
	predicted, _ := ledger.DecodeObject(encoded)
	blocks := blockObject(predicted.Get("blocks"))
	block := blockObject(blocks.Get(id))
	claimed, _ := block.Get("owned_files").([]any)
	kinds := blockObject(block.Get("owned_kinds")).Clone()
	for _, file := range files {
		claimed = append(claimed, file)
		kinds.Set(file, owned.PathKind(top, file))
	}
	block.Set("owned_files", claimed)
	block.Set("owned_kinds", kinds)
	blocks.Set(id, block)
	predicted.Set("blocks", blocks)
	dry.record = predicted
	if closeStep(dry) == landHandover {
		return landHandover
	}
	if err := closeAutoClaim(home, run, id, top, record, files, io.Discard, true); err != nil {
		return fallback(hCloseAutoClaim)
	}
	// An enqueue refusal ends auto-claim immediately; it needs no join support.
	willJoin := claimErr == nil
	for _, file := range files {
		if !willJoin {
			break
		}
		if reviewEnqueueStep([]string{file, "--block", id, "--run", run, "--cwd", top}, &landStep{preflight: true}) != 0 {
			willJoin = false
			break
		}
	}
	joinArgs := []string{"--wait-block", id, "--run", run, "--cwd", top}
	daemonJoin := false
	if willJoin {
		daemonJoin = reviewWaitBlockStep(joinArgs, &landStep{preflight: true}) != landHandover
		if !daemonJoin {
			if _, _, err := closeLocalJoin(home, run, id, main, top, predicted, true); err != nil {
				return fallback(hCloseAutoClaim)
			}
		}
	}
	// No handover is permitted after this point, including concurrent changes.
	fail := func(err error) int { fmt.Fprintln(stderr, "block close:", err); return 1 }
	print := stdout
	if flags["json"] == true {
		print = stderr
	}
	// Decide renders its terminal prompt directly. Publish claim progress before
	// that prompt too, matching Node's claim-before-confirmation ordering.
	if flags["decide"] == true {
		print = safeStdout
		if flags["json"] == true {
			print = safeStderr
		}
	}
	// B493: under close.require_human with no active grant, Node asks the owner
	// at the terminal before the claims; a cancel records nothing. The close
	// after the claims is then the confirmed one.
	asked := false
	if waived {
		cfg, _ := blockSnapshot(record)
		usage := func(text string) int { fmt.Fprintln(stderr, "block close:", text); return 2 }
		failState := func(err error) int {
			if _, ok := err.(*state.Error); !ok {
				fmt.Fprintln(stderr, "block close:", blockIOMessage(err))
				return 1
			}
			return fail(err)
		}
		if code := closeNoReviewsAsk(home, run, id, blockMap(cfg["close"])["require_human"] == true, stderr, failState, usage); code != 0 {
			return code
		}
		asked = true
	} else if flags["decide"] != true {
		if cfg, ok := blockSnapshot(record); ok && blockMap(cfg["close"])["require_human"] == true {
			grant, _ := autopilot.ReadNode(record, time.Now())
			active := false
			if grant.Grant != nil {
				s, _ := autopilot.GrantStateNode(grant.Grant, time.Now())
				active = s == "active"
			}
			if !active {
				if code := humanConfirm(stderr, "close", id, fmt.Sprintf("Close block %s of run %s? Only the owner may say yes.", id, run)); code != 0 {
					return code
				}
				asked = true
			}
		}
	}
	// B493: Node runs the lazy grant expiry check before the claims, so an
	// expired grant's autopilot.expire row precedes the block.claim rows. The
	// close's own later check is then a no-op.
	if record.Get("autopilot") != nil && flags["decide"] != true && !waived {
		if cfg, ok := blockSnapshot(record); ok && blockMap(cfg["close"])["require_human"] != true {
			closeGrantExpiry(home, run, stderr)
		}
	}
	if err := closeAutoClaim(home, run, id, top, record, files, print, false); err != nil {
		return fail(err)
	}
	if claimErr != nil {
		return fail(claimErr)
	}
	var joined landResult
	if daemonJoin {
		joined = landCapture(func(s *landStep) int { return reviewWaitBlockStep(joinArgs, s) }, nil)
	}
	if !daemonJoin || joined.code == landHandover {
		data, code, err := closeLocalJoin(home, run, id, main, top, nil, false)
		if err != nil {
			return fail(err)
		}
		encoded, _ := ledger.Stringify(data, false)
		joined = landResult{code: code, data: data, output: string(encoded) + "\n"}
	}
	if joined.code != 0 {
		return fail(fmt.Errorf("%s", landFirst(joined.error, joined.output, "auto-claim review failed")))
	}
	if joined.data.Get("done") != true {
		return fail(fmt.Errorf("auto-claim reviews did not finish: %s", strings.TrimSpace(joined.output)))
	}
	values, _ := joined.data.Get("files").([]any)
	for _, value := range values {
		file := blockObject(value)
		if file.Get("status") == "excluded" || file.Get("outcome") == "approved" {
			continue
		}
		detail := blockString(file.Get("outcome"))
		if file.Get("outcome") == nil {
			detail = blockString(file.Get("status"))
		}
		if ticket := blockString(file.Get("ticket")); ticket != "" {
			result := landTicket(main, ticket)
			if result.code != 0 {
				return fail(fmt.Errorf("%s", landFirst(result.error, result.output, "auto-claim review failed")))
			}
			detail = result.output
		}
		return fail(fmt.Errorf("auto-claim review refused %s: %s", file.Get("file"), detail))
	}
	code := 0
	if asked {
		code = blockCloseHumanStep(args, step, reason, true, endHook...)
	} else {
		code = closeStep(step)
	}
	if code == landHandover {
		return fail(fmt.Errorf("auto-claim review failed"))
	}
	return code
}

// The daemon is an accelerator, not a requirement for auto-claim. Ordinary
// current-content tickets use the same queue identities and completion markers
// in-process. Reopen/stopped dialects are rejected during read-only preflight.
func closeLocalJoin(home, run, id, main, top string, predicted ledger.Object, preflight bool) (ledger.Object, int, error) {
	deadline := time.Now().Add(90 * time.Second)
	down := 0
	// B730: waitBlock's TypeError (blockTickets' or reviewIdentity's sort,
	// requeueStoppedFiles' enqueue) is runReviewFile's refusal "error"; a
	// preflight serves it, since the real join fails the same way.
	thrown := func(err error, printed string) (ledger.Object, int, error) {
		if preflight {
			return nil, 0, nil
		}
		line, _ := ledger.Stringify(reviewEnqueueRefusal("error", err.Error()), false)
		return nil, 1, fmt.Errorf("%s", landFirst(printed, string(line)+"\n", "auto-claim review failed"))
	}
	for {
		record := predicted
		if !preflight {
			var ok bool
			record, ok = reviewWaitJSONPlain(filepath.Join(main, ".code-forge/runs", run+".json"))
			if !ok || record == nil || record.Get("run_id") != run {
				return nil, 1, fmt.Errorf("the block scope cannot be read")
			}
		}
		entry := blockObject(blockObject(record.Get("blocks")).Get(id))
		cfg, ok := blockSnapshot(record)
		if !ok {
			return nil, 1, fmt.Errorf("unsupported block scope")
		}
		idx := queue.Index{Dir: filepath.Join(main, ".code-forge/queue")}
		if err := idx.Refresh(); err != nil {
			return nil, 1, err
		}
		values, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), blockString(record.Get("project")))
		if err != nil {
			return nil, 1, err
		}
		reopens, err := closeJoinReopens(values, run, id)
		if err != nil {
			return nil, 1, err
		}
		worker, ok := reviewEnqueueWorker(main)
		if !ok {
			return nil, 1, fmt.Errorf("unsupported worker")
		}
		live := worker != nil && worker.Get("run") == run
		if live {
			down = 0
		} else {
			down++
		}
		changed, err := gitx.ChangedFiles(top, blockString(entry.Get("base_sha")))
		if err != nil {
			return nil, 1, err
		}
		ownedFiles, _ := entry.Get("owned_files").([]any)
		var namedTree *string
		if top != main {
			namedTree = &top
		}
		tickets, err := idx.BlockChecked(run, id, namedTree, nil)
		if errors.Is(err, queue.ErrScript) {
			return thrown(err, "")
		} else if err != nil {
			return nil, 1, err
		}
		// B717: waitBlock restarts a changed stopped review (requeueStoppedFiles:
		// a signed automatic reopen and a new ticket) before it joins. Its
		// auto-requeue lines go to the join's stderr, which autoClaimChanges
		// keeps for a failure message only. A preflight checks without writing.
		restartable := map[string]bool{}
		if live {
			stopped, err := daemon.StoppedFiles(main, &idx, tickets, changed, ownedFiles, blockObject(entry.Get("owned_kinds")).Map())
			if err != nil {
				return nil, 1, err
			}
			if len(stopped) > 0 {
				var printed strings.Builder
				o := reviewRequeue{home: home, repoRoot: main, run: run, block: id, tree: top, files: stopped, print: &printed}
				var restarted map[string]string
				if preflight {
					restarted, err = o.pass(true)
					var se *state.Error
					if errors.Is(err, queue.ErrScript) {
						return thrown(err, printed.String())
					}
					if err != nil && !errors.As(err, &se) {
						return nil, 1, fmt.Errorf("stopped review requires Node")
					}
				} else {
					restarted, err = reviewRequeueStopped(o)
					if err != nil {
						var se *state.Error
						if errors.As(err, &se) {
							// runReviewFile says the refusal (exit 1); the
							// join's stderr, else its stdout, is the message.
							line, _ := ledger.Stringify(reviewEnqueueRefusal(se.Code, se.Message), false)
							return nil, 1, fmt.Errorf("%s", landFirst(printed.String(), string(line)+"\n", "auto-claim review failed"))
						}
						if errors.Is(err, queue.ErrScript) {
							return thrown(err, printed.String())
						}
						return nil, 1, err
					}
					if err := idx.Refresh(); err != nil {
						return nil, 1, err
					}
					if tickets, err = idx.BlockChecked(run, id, namedTree, nil); err != nil {
						return nil, 1, err
					}
				}
				for file, ts := range restarted {
					restartable[file] = true
					if !preflight {
						reopens[file] = ts
					}
				}
			}
		}
		files := []any{}
		done := true
		for _, file := range changed {
			if !owned.OwnsFile(ownedFiles, blockObject(entry.Get("owned_kinds")), file) {
				continue
			}
			out := ledger.Object{{Key: "file", Value: file}, {Key: "ticket", Value: nil}, {Key: "status", Value: "not_queued"}, {Key: "outcome", Value: nil}}
			rule, supported := reviewq.ExclusionAt(cfg, top, file)
			if !supported {
				return nil, 1, fmt.Errorf("unsupported review exclusion")
			}
			if rule != "" {
				out.Set("status", "excluded")
				out.Set("rule", rule)
				files = append(files, out)
				continue
			}
			hash, err := gitx.ContentHash(top, file)
			if err != nil {
				return nil, 1, err
			}
			parts := ticket.Parts{Run: run, Block: id, File: file, ContentHash: hash, Tree: namedTree}
			var after *string
			if at, has := reopens[file]; has {
				after = &at
			}
			parts, identity, err := queue.Resolve(idx.Dir, parts, after)
			if errors.Is(err, queue.ErrScript) {
				return thrown(err, "")
			} else if err != nil {
				return nil, 1, err
			}
			previousTickets, err := closeJoinPrevious(tickets, file, after)
			if err != nil {
				return nil, 1, err
			}
			// A stopped latest attempt waitBlock did not restart still runs in
			// Node; a restarted one's new ticket is the latest after the restart.
			for i := len(tickets) - 1; i >= 0; i-- {
				if tickets[i]["file"] != file {
					continue
				}
				marker, err := idx.Marker(blockString(tickets[i]["ticket"]))
				if err != nil || marker["status"] == "stopped" && !restartable[file] {
					return nil, 1, fmt.Errorf("stopped or superseded review requires Node")
				}
				break
			}
			for _, previous := range previousTickets {
				marker, err := idx.Marker(blockString(previous["ticket"]))
				if err != nil || marker["status"] == "stopped" || previous["ticket"] != identity && marker["open_findings"] == true {
					return nil, 1, fmt.Errorf("stopped or superseded review requires Node")
				}
			}
			marker, err := idx.Marker(identity)
			if err != nil {
				return nil, 1, err
			}
			if preflight {
				continue
			}
			present := false
			for _, previous := range previousTickets {
				present = present || previous["ticket"] == identity
			}
			if !present && live {
				if err := queue.Publish(idx.Dir, parts, identity, time.Now()); err != nil {
					return nil, 1, err
				}
				present = true
			}
			if present {
				out.Set("ticket", identity)
				out.Set("status", "pending")
				if live && marker != nil {
					marker, err = idx.RetryOnce(main, identity, marker)
					if err != nil {
						return nil, 1, err
					}
				}
				if marker != nil {
					out.Set("status", "done")
					outcome := "unavailable"
					if marker["status"] == "reviewed" {
						outcome = "approved"
						if marker["open_findings"] == true || marker["approved"] == false {
							outcome = "findings"
						}
					} else if marker["status"] == "split_required" || marker["status"] == "stopped" {
						outcome = blockString(marker["status"])
					}
					out.Set("outcome", outcome)
					for _, field := range []string{"queued_at", "started_at", "finished_at", "duration_ms"} {
						if value, has := marker[field]; has {
							out.Set(field, value)
						}
					}
				}
			}
			done = done && out.Get("status") == "done"
			files = append(files, out)
		}
		if preflight {
			return nil, 0, nil
		}
		out := ledger.Object{{Key: "block", Value: id}, {Key: "files", Value: files}, {Key: "done", Value: false}}
		if down >= 2 {
			out.Set("status", "worker_down")
			return out, 3, nil
		}
		for _, value := range files {
			file := blockObject(value)
			if live && file.Get("outcome") == "unavailable" {
				out.Set("reason", "review_unavailable")
				out.Set("next", fmt.Sprintf("review-file %s --fresh re-runs it; if --fresh refuses, block reopen %s --run %s --file %s --reason <text>", file.Get("file"), id, run, file.Get("file")))
				return out, 0, nil
			}
			if live && file.Get("outcome") == "split_required" {
				out.Set("reason", "split_required")
				out.Set("next", fmt.Sprintf("The owner raises review.budgets for %s, runs run reload, then review-file %s --fresh.", file.Get("file"), file.Get("file")))
				return out, 0, nil
			}
		}
		if live && done {
			out.Set("done", true)
			return out, 0, nil
		}
		if live && !time.Now().Before(deadline) {
			out.Set("reason", "wait_timeout")
			return out, 0, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// closeJoinReopens is waitBlock's reopen map: per file, the lexically latest
// ts of this block's review.reopened rows by a human, an agreed agent, or the
// automatic stopped requeue. Like Node, the join does not verify signatures
// here; the worker verifies the signed row.
func closeJoinReopens(values []any, run, id string) (map[string]string, error) {
	reopens := map[string]string{}
	for _, value := range values {
		row, _ := value.(map[string]any)
		if row["event"] != "review.reopened" || row["run"] != run || row["block"] != id {
			continue
		}
		ts, present := row["ts"]
		_, finite, known := gatecheck.JSDateParse(ts, present)
		if !known {
			return nil, fmt.Errorf("unsupported reopen time")
		}
		if !finite {
			continue
		}
		verdict, _ := row["verdict"].(map[string]any)
		from, a := row["from_hash"].(string)
		to, b := row["to_hash"].(string)
		automatic := row["by"] == "auto" && row["reason"] == "auto-requeue: content changed after stopped review" && row["from"] == "stopped" && a && b && from != to
		if row["by"] != "human" && !(row["by"] == "agent" && verdict != nil && verdict["verdict"] == "agree") && !automatic {
			continue
		}
		file, ok := row["file"].(string)
		at, isText := ts.(string)
		if !ok || !isText {
			// A Map key or a ts compared by String() would need Node's coercions.
			return nil, fmt.Errorf("unsupported reopen row")
		}
		if current, has := reopens[file]; !has || at > current {
			reopens[file] = at
		}
	}
	return reopens, nil
}

// closeJoinPrevious keeps the file's tickets enqueued after its reopen, as
// waitBlock does; every ticket counts when the file was not reopened.
func closeJoinPrevious(tickets []queue.Object, file string, after *string) ([]queue.Object, error) {
	var afterMs float64
	if after != nil {
		ms, ok, known := gatecheck.JSDateParse(*after, true)
		if !known || !ok {
			return nil, fmt.Errorf("unsupported reopen time")
		}
		afterMs = ms
	}
	out := []queue.Object{}
	for _, t := range tickets {
		if t["file"] != file {
			continue
		}
		if after != nil {
			ms, ok, known := gatecheck.JSDateParse(t["enqueued_at"], true)
			if !known {
				return nil, fmt.Errorf("unsupported ticket time")
			}
			if !ok || ms <= afterMs {
				continue
			}
		}
		out = append(out, t)
	}
	return out, nil
}
