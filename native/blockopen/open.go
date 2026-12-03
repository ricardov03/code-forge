package blockopen

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/blockops"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/refguard"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worktree"
)

type Options struct {
	Home, Run, ID, Level, Kind, Base, BriefPath, Pointer, Floor, GuardWhy string
	Owned, Tests, Guarded                                                 []string
	Acceptance                                                            any
	BriefData                                                             []byte
	Attempt                                                               int64
	Lines                                                                 any
	BaseExplicit                                                          bool
	AllowAPIMismatch                                                      bool
	Settings                                                              *worktree.Settings
	Safe                                                                  func(ledger.Object) bool
	After                                                                 []string
	AfterOutcome                                                          []any
	Decision                                                              ledger.Object
	// BaseCheck (B920) vets the base a new block builds on before anything
	// is recorded: an error refuses the open. Nil skips it; a re-open keeps
	// its worktree's base and is not checked again.
	BaseCheck func(sha string) error
	// Shared (B994) names owned files another open block may also own when
	// it names them as shared too: append-only files such as CHANGELOG.md or
	// a docs table. Each must be an exact path listed in Owned.
	Shared       []string
	PartOf       string
	FeatureParts []string
}
type Result struct {
	Block   ledger.Object
	Pointer string
	Reused  bool
	Kept    int
	// Notes are api-fit lines the open did not refuse on; Rules is the
	// additive-only rule text for each extends: line of the brief.
	Notes, Rules []string
}

func Resolve(cwd, ref string) (string, error) {
	if ref == "" || strings.HasPrefix(ref, "-") {
		return "", refusal("bad-ref", `a git ref must be non-empty and not start with "-" (got `+quote(ref)+")")
	}
	out, err := gitx.Run(cwd, "rev-parse", ref+"^{commit}")
	if err != nil {
		code := -1
		if e, ok := err.(*gitx.CommandError); ok {
			code = e.Code
		}
		return "", refusal("git-failed", fmt.Sprintf("git rev-parse failed (exit %d)", code))
	}
	return strings.TrimSpace(out), nil
}
func previous(record ledger.Object, o Options) ledger.Object {
	if o.Settings == nil {
		return nil
	}
	return object(object(object(record.Get("blocks")).Get(o.ID)).Get("worktree"))
}

// loadKey is Node's loadKey: stat, the mode check, then the read; a missing
// key is no-key, any other error is the raw one (B581).
func loadKey(home, run string) ([]byte, error) {
	keyPath := filepath.Join(home, ".code-forge/runs", run+".key")
	st, err := os.Stat(keyPath)
	if os.IsNotExist(err) {
		return nil, refusal("no-key", "run "+run+" has no signer key")
	}
	if err != nil {
		return nil, err
	}
	if st.Mode().Perm()&0077 != 0 {
		return nil, refusal("bad-key-mode", fmt.Sprintf("run %s signer key is accessible to other users (mode %o); expected 600", run, st.Mode().Perm()))
	}
	key, err := os.ReadFile(keyPath)
	if os.IsNotExist(err) {
		return nil, refusal("no-key", "run "+run+" has no signer key")
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, refusal("bad-key", "run "+run+" signer key is not 32 bytes")
	}
	sign.KeyLoaded(key) // loadKey registers the key (B710)
	return key, nil
}

func claims(home, run, project, id string) ([]string, error) {
	key, err := loadKey(home, run)
	if err != nil {
		return nil, err
	}
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), project)
	if err != nil {
		return nil, err
	}
	out := []string{}
	seen := map[string]bool{}
	for i, v := range rows {
		r, ok := v.(map[string]any)
		if !ok || r["event"] != "block.claim" || r["run"] != run || r["block"] != id {
			continue
		}
		verified, err := sign.VerifyRow(r, key)
		if err != nil || !verified.OK {
			continue
		}
		file, ok := r["path"].(string)
		if !ok {
			// Node's assertOwned names the value as JSON.stringify prints it,
			// in its parsed key order (B581).
			shown := "undefined"
			if _, present := r["path"]; present {
				ordered, err := ledger.ReadAllOrdered(filepath.Join(home, ".code-forge/ledger"), project)
				if err != nil {
					return nil, err
				}
				if i >= len(ordered) {
					return nil, blockops.ErrHandover
				}
				data, err := ledger.Stringify(object(ordered[i]).Get("path"), false)
				if err != nil {
					return nil, blockops.ErrHandover
				}
				shown = string(data)
			}
			return nil, refusal("bad-owned", "owned files: invalid path "+shown+": must be a non-empty string")
		}
		if err := AssertOwned([]string{file}, "owned files", "bad-owned"); err != nil {
			return nil, err
		}
		if !seen[file] {
			seen[file] = true
			out = append(out, file)
		}
	}
	return out, nil
}

func Open(o Options) (result Result, err error) {
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`).MatchString(o.ID) {
		return result, refusal("bad-block-id", "block id must match /^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$/")
	}
	if !regexp.MustCompile(`^L[0-3]$`).MatchString(o.Level) {
		return result, refusal("bad-level", "level must be L0..L3")
	}
	if o.Attempt < 1 {
		return result, refusal("bad-attempt", "attempt must be an integer >= 1")
	}
	if o.Kind != "" && o.Kind != "trivial" && o.Kind != "light" && o.Kind != "code" && o.Kind != "docs" && o.Kind != "contract" {
		return result, refusal("bad-kind", "kind must be one of code, docs, contract, light, trivial")
	}
	var fit APIFit
	if o.BriefPath != "" {
		if fit, err = ParseAPIFit(o.BriefData); err != nil {
			return result, err
		}
		o.Owned = slices.Clone(o.Owned)
		for _, extend := range fit.Extends {
			if !slices.Contains(o.Owned, extend.File) {
				o.Owned = append(o.Owned, extend.File)
			}
		}
	}
	if err := AssertOwned(o.Owned, "owned files", "bad-owned"); err != nil {
		return result, err
	}
	acceptance, err := Acceptance(o.Acceptance)
	if err != nil {
		return result, err
	}
	if o.Tests != nil {
		if err := AssertOwned(o.Tests, "test files", "bad-tests"); err != nil {
			return result, err
		}
	}
	kind := Kind(o.Owned, o.Kind)
	level := o.Level
	if (kind == "docs" || kind == "contract") && o.Floor > level {
		level = o.Floor
	}
	if o.BriefPath != "" {
		o.Pointer, err = BriefPointer(o.BriefPath, o.BriefData)
		if err != nil {
			return result, err
		}
	}
	before, err := state.ReadRun(o.Home, o.Run)
	if err != nil {
		return result, err
	}
	if _, active := mvp.Config(before); active {
		speedKind, speedLevel := mvp.SpeedKind(before, o.Owned, int64Number(o.Lines), o.Kind, o.Level, object(o.Decision).Get("source") == "mvp", acceptance)
		kind, level = mvp.Select(before, o.Owned, int64Number(o.Lines), speedKind, speedLevel)
		o.Kind, o.Level = kind, level
		if o.Decision != nil && o.Decision.Get("source") == "mvp" {
			o.Decision = o.Decision.Clone()
			o.Decision.Set("answer", level)
		}
		tested := len(o.Tests) > 0
		for _, c := range acceptance {
			ts, _ := object(c).Get("tests").([]any)
			tested = tested || len(ts) > 0
		}
		if !tested {
			return result, refusal("mvp-tests", "MVP blocks require tests; security and review remain mandatory")
		}
	}
	if kind == "trivial" {
		if err := trivialCheck(o, before, acceptance); err != nil {
			return result, err
		}
	}
	prev := object(object(before.Get("blocks")).Get(o.ID))
	if prev.Get("kind") == "trivial" && (kind != "code" || o.Attempt != int64Number(prev.Get("attempt"))+1 || level < "L1") {
		return result, refusal("trivial-escalation", "a trivial attempt can only reopen as code at attempt n+1 with level L1 or higher")
	}
	if head, err := laneOpenBase(before, o); err != nil {
		return result, err
	} else if head != "" {
		o.Base, o.BaseExplicit = head, true
	}
	workspace := text(before.Get("workspace"))
	prior := previous(before, o)
	ref := o.Base
	if !o.BaseExplicit {
		ref = "HEAD"
	}
	// B942: a new coder worktree with no --base and no proof.worktree.base
	// starts from the newest base branch: the newer of the local branch and
	// origin's copy. The outer and the locked resolve share this sha.
	newest := ""
	if prior == nil && !o.BaseExplicit && o.Settings != nil && o.Settings.Base == "" && !o.Settings.BaseSet {
		sha, _, err := worktree.NewestBase(workspace)
		if err != nil {
			return result, err
		}
		newest = sha
	}
	if newest != "" {
		ref = newest
	}
	if prior != nil {
		ref = text(prior.Get("base_sha"))
	}
	stamped, err := Resolve(workspace, ref)
	if err != nil {
		return result, err
	}
	if prior != nil && o.BaseExplicit {
		explicit, err := Resolve(workspace, o.Base)
		if err != nil {
			return result, err
		}
		if explicit != prior.Get("base_sha") {
			return result, refusal("worktree-base", fmt.Sprintf("block %s: --base %s is not %s, the base of the block's worktree %s; a re-open keeps the worktree and its base — drop --base; nothing was recorded", o.ID, o.Base, stamped[:12], text(prior.Get("path"))))
		}
	}
	if prior == nil && o.BaseCheck != nil {
		if err := o.BaseCheck(stamped); err != nil {
			return result, err
		}
	}
	mismatches, notes := CheckAPIFit(workspace, stamped, fit.Uses)
	if len(mismatches) > 0 && !o.AllowAPIMismatch {
		return result, refusal("api-fit", strings.Join(mismatches, "\n")+"\nthe brief's uses: lines do not fit base "+stamped[:12]+"; fix the brief or add an extends: line, or pass --allow-api-mismatch; nothing was recorded")
	}
	for _, line := range mismatches {
		notes = append(notes, line+" (allowed by --allow-api-mismatch)")
	}
	rules := []string{}
	additive := []any{}
	for _, extend := range fit.Extends {
		rules = append(rules, fmt.Sprintf("rules: %s %s is additive only: you may add parameters with defaults; do not remove, rename or reorder existing ones", extend.File, extend.Symbol))
		additive = append(additive, ledger.Object{{Key: "path", Value: extend.File}, {Key: "symbol", Value: extend.Symbol}})
	}
	treeOpen, err := gitx.TreeAtOpen(workspace, stamped)
	if err != nil {
		return result, err
	}
	o.Guarded, err = blockops.Guarded(before, o.GuardWhy)
	if err != nil {
		return result, err
	}
	var made *worktree.Made
	prepared := false
	err = state.UpdateBlock(o.Home, o.Run, "", func(record, _ *ledger.Object) ([]ledger.Object, error) {
		if !o.Safe(*record) {
			return nil, blockops.ErrHandover
		}
		// Check again under the run lock: simultaneous opens cannot exceed
		// two blocks, and the lane checkout cannot move during preparation.
		if _, err := laneOpenBase(*record, o); err != nil {
			return nil, err
		}
		if kind == "trivial" {
			if err := trivialCheck(o, *record, acceptance); err != nil {
				return nil, err
			}
		}
		blocks := object(record.Get("blocks"))
		status := object(blocks.Get(o.ID)).Get("status")
		if status == "open" {
			return nil, refusal("already-open", "block "+o.ID+" is already open")
		}
		if status == "awaiting_human_check" {
			return nil, refusal("already-open", "block "+o.ID+" is awaiting a human check")
		}
		if err := CheckAfter(*record, o.ID, o.After); err != nil {
			return nil, err
		}
		kept := []string{}
		if o.Attempt > 1 {
			var err error
			kept, err = claims(o.Home, o.Run, text(record.Get("project")), o.ID)
			if err != nil {
				return nil, err
			}
		}
		files := []any{}
		seen := map[string]bool{}
		for _, file := range append(append([]string{}, o.Owned...), kept...) {
			if !seen[file] {
				seen[file] = true
				files = append(files, file)
			}
		}
		kinds := owned.Kinds(text(record.Get("workspace")), files)
		for _, file := range files {
			for _, path := range o.Guarded {
				if owned.OwnsFile([]any{file}, kinds, path) {
					return nil, refusal("config-owned", "owned entry "+quote(text(file))+" covers the project's .code-forge.yml; no block may own it while "+o.GuardWhy)
				}
			}
		}
		if err := assertShared(text(record.Get("workspace")), o.Shared, o.Owned); err != nil {
			return nil, err
		}
		prior := previous(*record, o)
		ref := o.Base
		if !o.BaseExplicit {
			ref = "HEAD"
		}
		if newest != "" {
			ref = newest
		}
		if prior != nil {
			ref = text(prior.Get("base_sha"))
		}
		base, err := Resolve(text(record.Get("workspace")), ref)
		if err != nil {
			return nil, err
		}
		if base != stamped || record.Get("workspace") != workspace {
			return nil, refusal("base-moved", "the base moved while block "+o.ID+" was being opened; run block open again")
		}
		branch, err := gitx.Run(workspace, "symbolic-ref", "--quiet", "--short", "HEAD")
		var baseBranch any
		if err == nil {
			baseBranch = strings.TrimSpace(branch)
		} else if e, ok := err.(*gitx.CommandError); !ok || e.Code != 1 {
			if !ok {
				// gitx.Run fails only with a *CommandError (B581).
				return nil, err
			}
			return nil, refusal("git-failed", fmt.Sprintf("git symbolic-ref failed (exit %d)", e.Code))
		}
		var planned *worktree.Plan
		tree := ""
		if o.Settings != nil {
			planned, err = worktree.Prepare(workspace, *o.Settings, o.Run, o.ID, base, o.BaseExplicit, prior)
			if err != nil {
				return nil, err
			}
			tree = planned.Path
		}
		// Re-enumerate JS integer keys before checking the first overlapping block.
		encoded, _ := ledger.Stringify(blocks, false)
		ordered, _ := ledger.DecodeObject(encoded)
		for _, f := range ordered {
			other := object(f.Value)
			if other.Get("status") != "open" {
				continue
			}
			if a, b := overlap(files, kinds, tree, other, o.Shared); a != "" {
				return nil, refusal("overlap", fmt.Sprintf("block %s owns %s, which overlaps %s owned by open block %s", o.ID, a, b, f.Key))
			}
		}
		if planned != nil {
			made, err = planned.Make()
			if err != nil {
				return nil, err
			}
			// B797: the coder worktree cannot move the main branch or other
			// blocks' branches. Another reference-transaction hook is kept
			// and runs after the guard; core.hooksPath in a work tree (husky)
			// gets a per-worktree hooks folder that runs it (B809). A guard
			// that cannot go on leaves the worktree usable; doctor shows why.
			protect, _ := baseBranch.(string)
			_, _ = refguard.Install(text(made.Record.Get("path")), protect, text(made.Record.Get("branch")), o.Settings.Branch)
		}
		entry := ledger.Object{{Key: "block", Value: o.ID}, {Key: "base_sha", Value: base}, {Key: "base_branch", Value: baseBranch}, {Key: "owned_files", Value: files}, {Key: "owned_kinds", Value: kinds}, {Key: "level", Value: level}, {Key: "kind", Value: kind}, {Key: "attempt", Value: o.Attempt}, {Key: "opened_at", Value: now}, {Key: "acceptance", Value: acceptance}, {Key: "lines_forecast", Value: o.Lines}, {Key: "status", Value: "open"}, {Key: "tree_at_open", Value: treeOpen}}
		if len(o.Shared) > 0 {
			shared := []any{}
			for _, file := range unique(o.Shared) {
				shared = append(shared, file)
			}
			entry.Set("shared_files", shared)
		}
		if o.Tests != nil {
			tests := []any{}
			for _, file := range o.Tests {
				tests = append(tests, file)
			}
			entry.Set("test_files", tests)
		}
		if o.After != nil {
			after := []any{}
			for _, dependency := range unique(o.After) {
				after = append(after, dependency)
			}
			entry.Set("after", after)
		}
		if o.AfterOutcome != nil {
			entry.Set("after_outcome", o.AfterOutcome)
		}
		if made != nil {
			entry.Set("worktree", made.Record)
		}
		human := []any{}
		for _, c := range acceptance {
			if object(c).Get("kind") == "human_check" {
				human = append(human, object(c).Get("clause"))
			}
		}
		if len(human) > 0 {
			entry.Set("human_checks", human)
		}
		if o.BriefPath != "" {
			entry.Set("brief", ledger.Object{{Key: "path", Value: o.BriefPath}})
		}
		if len(additive) > 0 {
			entry.Set("additive", additive)
		}
		if len(fit.Uses) > 0 {
			recorded := []any{}
			for _, note := range notes {
				recorded = append(recorded, note)
			}
			entry.Set("api_fit", ledger.Object{{Key: "checked", Value: len(fit.Uses)}, {Key: "notes", Value: recorded}})
		}
		if err := mvp.RegisterParts(record, &entry, o.PartOf, o.FeatureParts); err != nil {
			return nil, err
		}
		blocks = object(record.Get("blocks"))
		blocks.Set(o.ID, entry)
		record.Set("blocks", blocks)
		rows := []ledger.Object{}
		if o.Decision != nil {
			uuid := make([]byte, 16)
			if _, err := rand.Read(uuid); err != nil {
				return nil, err
			}
			uuid[6], uuid[8] = uuid[6]&0x0f|0x40, uuid[8]&0x3f|0x80
			decision := append(ledger.Object{}, o.Decision...)
			decision.Set("event", "decision")
			decision.Set("decision_id", fmt.Sprintf("%x-%x-%x-%x-%x", uuid[:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:]))
			decision.Set("block", o.ID)
			rows = append(rows, decision)
		}
		if made != nil && made.Created {
			rows = append(rows, ledger.Object{{Key: "event", Value: "worktree.created"}, {Key: "block", Value: o.ID}, {Key: "path", Value: made.Record.Get("path")}, {Key: "branch", Value: made.Record.Get("branch")}, {Key: "base", Value: made.Record.Get("base_sha")}})
		}
		dispatch := ledger.Object{{Key: "event", Value: "dispatch"}, {Key: "block", Value: o.ID}, {Key: "level", Value: level}, {Key: "kind", Value: kind}}
		if level != o.Level {
			dispatch.Set("requested_level", o.Level)
			dispatch.Set("trigger", "docs_floor")
		}
		for _, f := range (ledger.Object{{Key: "attempt", Value: o.Attempt}, {Key: "base_sha", Value: base}, {Key: "base_branch", Value: baseBranch}, {Key: "owned_files", Value: files}, {Key: "lines_forecast", Value: o.Lines}}) {
			dispatch.Set(f.Key, f.Value)
		}
		if o.Tests != nil {
			dispatch.Set("test_files", entry.Get("test_files"))
		}
		if o.After != nil {
			dispatch.Set("after", entry.Get("after"))
		}
		if o.AfterOutcome != nil {
			dispatch.Set("after_outcome", o.AfterOutcome)
		}
		rows = append(rows, dispatch)
		result = Result{Block: entry, Pointer: o.Pointer, Reused: made != nil && !made.Created, Kept: len(kept), Notes: notes, Rules: rules}
		prepared = true
		return rows, nil
	})
	if err != nil {
		if made != nil && made.Created && made.Rollback != nil {
			if left := made.Rollback(); left != "" {
				err = fmt.Errorf("%s. %s", strings.TrimSuffix(err.Error(), "."), left)
			}
		}
		if prepared {
			err = &blockops.PublicationError{Err: err}
		}
	}
	return result, err
}

// B1010a: a lane uses the existing checkout, with one base per block (the
// current lane tip). The run's original combine tip remains its ancestry
// boundary; closed and stopped blocks still consume a lane slot.
func laneOpenBase(record ledger.Object, o Options) (string, error) {
	if record.Get("lane") == nil {
		return "", nil
	}
	lane := object(record.Get("lane"))
	base, branch := text(lane.Get("base")), text(lane.Get("branch"))
	if base == "" || branch == "" || strings.HasPrefix(base, "-") {
		return "", refusal("lane-policy", "lane base and branch are required")
	}
	blocks := object(record.Get("blocks"))
	limit := float64(2)
	if v := lane.Get("max_blocks"); v != nil {
		n, ok := v.(float64)
		if !ok || n < 1 || n != float64(int(n)) {
			return "", refusal("lane-policy", "lane.max_blocks must be a positive integer")
		}
		limit = n
	}
	if blocks.Get(o.ID) == nil && float64(len(blocks)) >= limit {
		if limit == 2 {
			return "", refusal("lane-size", "a lane has at most two blocks; finish this lane and start another from the newest combine tip")
		}
		return "", refusal("lane-size", fmt.Sprintf("a lane has at most %g blocks; finish this lane and start another from the newest combine tip", limit))
	}
	if o.Settings != nil {
		return "", refusal("lane-worktree", "lane blocks use the lane checkout; use proof.isolation: export before lane start")
	}
	workspace := text(record.Get("workspace"))
	current, err := gitx.Run(workspace, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || strings.TrimSpace(current) != branch {
		return "", refusal("lane-branch", "block open must stay on the recorded lane branch "+branch)
	}
	if _, err := gitx.Run(workspace, "merge-base", "--is-ancestor", base, "HEAD"); err != nil {
		return "", refusal("lane-base", "current lane HEAD must descend from the pinned combine tip "+base)
	}
	head, err := Resolve(workspace, "HEAD")
	if err != nil {
		return "", err
	}
	if o.BaseExplicit {
		given, err := Resolve(workspace, o.Base)
		if err != nil {
			return "", err
		}
		if given != head {
			return "", refusal("lane-base", "block --base must equal current lane HEAD; keep the pinned combine tip and do not rebase")
		}
	}
	return head, nil
}

// Claims are block.mjs signedClaims: the deduplicated paths of the block's
// verified block.claim rows of the run, in ledger order.
func Claims(home, run, project, id string) ([]string, error) { return claims(home, run, project, id) }
