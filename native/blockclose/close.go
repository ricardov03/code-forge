// Package blockclose publishes a plain agent close in Node's run-lock order.
package blockclose

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testslot"
)

type Result struct {
	OK                    bool
	Status, Event, Reason string
	Blockers              []gatecheck.Blocker
}

func object(v any) ledger.Object { o, _ := v.(ledger.Object); return o }
func text(v any) string          { s, _ := v.(string); return s }

func ReadKey(home, run string) ([]byte, error) {
	file := filepath.Join(home, ".code-forge/runs", run+".key")
	st, err := os.Stat(file)
	if os.IsNotExist(err) {
		return nil, &state.Error{Code: "no-key", Message: fmt.Sprintf("run %s has no signer key", run)}
	}
	if err != nil {
		return nil, err
	}
	if st.Mode().Perm()&0077 != 0 {
		return nil, &state.Error{Code: "bad-key-mode", Message: fmt.Sprintf("run %s signer key is accessible to other users (mode %o); expected 600", run, st.Mode().Perm())}
	}
	key, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, &state.Error{Code: "bad-key", Message: fmt.Sprintf("run %s signer key is not 32 bytes", run)}
	}
	sign.KeyLoaded(key) // loadKey registers the key (B710)
	return key, nil
}

// Pin mirrors checkWorkerPin. The injected probe is shared with native status.
func Pin(record ledger.Object, live *float64, probe func(float64) string) (event, reason string) {
	pin := object(record.Get("worker"))
	pins, _ := record.Get("workers").([]any)
	valid := func(p ledger.Object) bool {
		n, ok := p.Get("pid").(float64)
		return ok && n > 1 && n == float64(int(n))
	}
	if len(pins) > 1 {
		found := live == nil
		for _, v := range pins {
			p := object(v)
			if !valid(p) {
				return "worker.replaced", "the live worker does not match a pinned worker"
			}
			if live != nil && p.Get("pid") == *live {
				pin = p
				found = true
			}
		}
		if !found {
			return "worker.replaced", "the live worker does not match a pinned worker"
		}
		if live == nil {
			for _, v := range pins {
				p := object(v)
				if judgePin(p, probe).Keeps() {
					return "", ""
				}
			}
			return "worker.down", "no pinned worker is running"
		}
	}
	if pin == nil {
		return "worker.down", "no worker is pinned for this run"
	}
	if !valid(pin) {
		return "worker.replaced", "the pinned worker pid is not an integer > 1"
	}
	pid := pin.Get("pid").(float64)
	if live != nil && *live != pid {
		return "worker.replaced", fmt.Sprintf("live worker pid %.0f is not the pinned pid %.0f", *live, pid)
	}
	match := judgePin(pin, probe)
	if !match.Keeps() && probe(pid) == "" {
		return "worker.down", fmt.Sprintf("pinned worker pid %.0f is not running", pid)
	}
	if !match.Keeps() {
		return "worker.replaced", fmt.Sprintf("pid %.0f was restarted (start time differs from the pin)", pid)
	}
	return "", ""
}

// judgePin compares the start a pin records with the live pid (B1313).
func judgePin(pin ledger.Object, probe func(float64) string) testslot.StartMatch {
	pid := pin.Get("pid").(float64)
	return testslot.JudgeStart(int(pid), text(pin.Get("start_token")), text(pin.Get("started_at")), func() *string {
		at := probe(pid)
		return &at
	})
}

func Tamper(run, id string, rows []gatecheck.Row, key []byte) string {
	reasons := []string{}
	dispatch := false
	for _, r := range rows {
		if r["block"] != id || r["run"] != nil && r["run"] != run || !slices.Contains([]string{"dispatch", "block.attempt", "block.rebase", "block.claim", "block.acceptance_amended", "review.approved", "proof"}, text(r["event"])) {
			continue
		}
		result, err := sign.VerifyRow(r, key)
		if err != nil || !result.OK {
			reasons = append(reasons, text(r["event"])+": "+result.Reason)
		} else if r["event"] == "dispatch" {
			dispatch = true
		}
	}
	if !dispatch {
		reasons = append(reasons, "no verified dispatch row")
	}
	return strings.Join(reasons, "; ")
}

func Stop(home, run, id, event, reason string) (Result, error) {
	err := state.UpdateBlock(home, run, id, func(record, block *ledger.Object) ([]ledger.Object, error) {
		block.Set("status", "stopped")
		block.Set("stop_reason", reason)
		return []ledger.Object{{{Key: "event", Value: event}, {Key: "block", Value: id}, {Key: "reason", Value: reason}}}, nil
	})
	return Result{Status: "stopped", Event: event, Reason: reason}, err
}

func Close(home, run, id string, closeRows []ledger.Object) (Result, error) {
	return CloseDeferring(home, run, id, closeRows, nil)
}

// Deferral (B632) runs under the run lock for a block with human checks. A
// non-nil row closes the block as deferredStatus with that row in place of
// block.awaiting_human_check; nil keeps today's awaiting_human_check.
type Deferral func(record, block ledger.Object) ledger.Object

var ownershipSHA = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

const deferredStatus = "closed_deferred_human" // humancheck.DeferredStatus

// CloseDeferring is Close with a deferral decision for human checks.
func CloseDeferring(home, run, id string, closeRows []ledger.Object, deferral Deferral) (Result, error) {
	result := Result{OK: true, Status: "closed"}
	snapshot, err := state.ReadRun(home, run)
	if err != nil {
		return Result{}, err
	}
	entry := object(object(snapshot.Get("blocks")).Get(id))
	top, base := text(snapshot.Get("workspace")), text(entry.Get("base_sha"))
	if wt := object(entry.Get("worktree")); wt != nil {
		top, base = text(wt.Get("path")), text(wt.Get("base_sha"))
	}
	// ClosedChanges fails closed: unreadable/missing evidence returns no
	// accounted files. Never infer accounting from an empty filtered list.
	orphans, _ := snapshot.Get("orphans").([]any)
	files := []string{}
	for _, v := range orphans {
		files = append(files, text(v))
	}
	accounted := gatecheck.ClosedChanges(home, top, base, run, snapshot, files)
	closeRow := ledger.Object{{Key: "event", Value: "block.close"}, {Key: "block", Value: id}, {Key: "status", Value: "complete"}}
	status, statusErr := gitx.Run(top, "status", "--porcelain", "--untracked-files=normal")
	if commit, err := gitx.Run(top, "rev-parse", "--verify", "HEAD"); err == nil && ownershipSHA.MatchString(strings.TrimSpace(commit)) && statusErr == nil && status == "" {
		closeRow.Set("commit", strings.TrimSpace(commit))
		closeRow.Set("base_sha", base)
		closeRow.Set("owned_files", entry.Get("owned_files"))
		closeRow.Set("owned_kinds", entry.Get("owned_kinds"))
	}
	err = state.UpdateBlock(home, run, id, func(record, block *ledger.Object) ([]ledger.Object, error) {
		orphans, _ := record.Get("orphans").([]any)
		orphans = slices.DeleteFunc(slices.Clone(orphans), func(v any) bool { return accounted[text(v)] })
		if len(orphans) > 0 {
			files := []string{}
			result = Result{Status: "open", Blockers: []gatecheck.Blocker{}}
			for _, value := range orphans {
				file := text(value)
				files = append(files, file)
				result.Blockers = append(result.Blockers, gatecheck.Blocker{Code: "unowned_change", File: file, Detail: "orphan in run registry: " + file})
			}
			result.Reason = "orphans: " + strings.Join(files, ", ")
			return []ledger.Object{}, nil
		}
		// B697: Node's closeBlock reads `(block.human_checks ?? []).length`, so a
		// nonblank string awaits too and any other shape closes; the row keeps
		// the raw value.
		checks := block.Get("human_checks")
		count := humanChecksLength(checks)
		var deferred ledger.Object
		if _, list := checks.([]any); count > 0 && list && deferral != nil {
			deferred = deferral(*record, *block)
		}
		if count > 0 {
			result.Status = "awaiting_human_check"
			if deferred != nil {
				result.Status = deferredStatus
			}
		}
		for _, row := range closeRows {
			if row.Get("event") == "block.close_landed" {
				block.Set("landed_sha", row.Get("landed_sha"))
			}
		}
		block.Set("status", result.Status)
		featureRows, err := mvp.ClosePart(record, block)
		if err != nil {
			return nil, err
		}
		rows := append(slices.Clone(closeRows), closeRow)
		if deferred != nil {
			rows = append(rows, deferred)
		} else if count > 0 {
			rows = append(rows, ledger.Object{{Key: "event", Value: "block.awaiting_human_check"}, {Key: "block", Value: id}, {Key: "checks", Value: checks}})
		}
		return append(rows, featureRows...), nil
	})
	if err == nil && result.OK {
		err = mvp.PublishFeatures(home, run)
	}
	if err == nil && result.OK {
		_, err = mvp.RefreshClock(home, run, time.Now())
	}
	return result, err
}

// humanChecksLength is JavaScript's `.length` of a decoded human_checks value:
// an array's length, a string's UTF-16 length, 0 for any other shape; an
// object with its own length key counts 1 when `.length > 0` (B714).
func humanChecksLength(v any) int {
	switch x := v.(type) {
	case ledger.Object:
		if ObjectHasLength(x) && objectLengthAwaits(x) {
			return 1
		}
	case []any:
		return len(x)
	case string:
		n := 0
		for _, r := range x {
			n++
			if r > 0xFFFF {
				n++
			}
		}
		return n
	}
	return 0
}

// Findings uses the gate's own finding rules at the last reviewed hashes, just
// as openFindingsOf does. It ignores proof and the absence of an approval.
func Findings(run, id string, rows []gatecheck.Row, key []byte) int {
	files := []gatecheck.File{}
	for _, file := range gatecheck.ReviewedFiles(rows, id) {
		hash := ""
		for _, r := range rows {
			if r["block"] == id && r["run"] == run && gatecheck.ReviewPath(text(r["file"])) == file && slices.Contains([]string{"review.result", "review.round", "review.approved", "review.triage", "review.cap", "review.late_finding"}, text(r["event"])) {
				if h, ok := r["content_hash"].(string); ok {
					hash = h
				}
			}
		}
		files = append(files, gatecheck.File{File: file, Hash: hash})
	}
	pairs := map[string]bool{}
	for _, b := range gatecheck.Check(run, id, files, rows, key, nil, nil, false).Blockers {
		if slices.Contains([]string{"not_approved", "late_unruled", "review_cap", "autopilot_waiver_invalid"}, b.Code) && b.Finding != "" {
			pairs[b.File+"\x00"+b.Finding] = true
		}
	}
	return len(pairs)
}
