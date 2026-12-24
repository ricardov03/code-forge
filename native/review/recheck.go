package review

// B517: the fix loop's recheck and patch_check rounds (src/review/fixloop.mjs
// runRound with kind `recheck` or `patch_check`) on the fix-hunk path:
// fixHunkDiff, the recheck packet (buildRecheckPacket: the `recheck` lens in
// hunk context, then the open findings), one L2 recheck session through the
// stub guard (recheckSession: B30's same-model timeout retry, the schema-miss
// row, the open-findings coverage check), stale answers, late findings and
// the terminal stop before a round (stopBeforeRound). B533: with deps.Jev,
// S1's resolved band closes an open finding before the packet is built; the
// rest go to the session (the dry pass plans with every open finding).
//
// B537 added review.recheck_scope file (the packet against the block base),
// moved-code hints and cross-file evidence (a base with peers) and the
// import-header context. Not ported (ErrUnsupported before anything runs):
// a recheck_scope file diff that fails to read (Node throws) and every config
// shape levelGuards refuses. B704: a stop that names a Markdown heading whose
// 120-unit cut splits a surrogate pair runs in Go (the lone half is WTF-8 and
// is written as \udXXX, as Node's JSON.stringify writes it). B545:
// review.second_levels, a levels.L2 ladder and review.routes run like Node's
// recheckSession. B683: a Markdown packet over the budget is rechecked
// section by section (recheck_sections.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

// normaliseWhitespace is fixloop.mjs normaliseWhitespace.
func normaliseWhitespace(text string) string {
	return strings.Join(strings.FieldsFunc(trimJS(text), jsSpace), " ")
}

func valueOf(f ledger.Object, key string) (any, bool) { return lookup(f, key) }

// openFindingLine is fixloop.mjs openFindingLine.
func openFindingLine(f ledger.Object) string {
	id, hasID := valueOf(f, "id")
	sev, hasSev := valueOf(f, "severity")
	start, hasStart := valueOf(f, "line_start")
	end, hasEnd := valueOf(f, "line_end")
	claim := ""
	if c, ok := valueOf(f, "claim"); ok && c != nil {
		claim = jsString(c, true)
	}
	return "- " + jsString(id, hasID) + " (" + jsString(sev, hasSev) + ", lines " + jsString(start, hasStart) + "-" + jsString(end, hasEnd) + "): " + claim
}

// openFindingsText is fixloop.mjs openFindingsText.
func openFindingsText(open []any) string {
	evidence := ""
	if len(open) > 0 {
		lines := []string{}
		for _, v := range open {
			f := asObject(v)
			id, hasID := valueOf(f, "id")
			ev := ""
			if e, ok := valueOf(f, "evidence"); ok && e != nil {
				ev = jsString(e, true)
			}
			lines = append(lines, jsString(id, hasID)+": "+cutUTF16(normaliseWhitespace(ev), 300))
		}
		evidence = "## finding evidence\n" + strings.Join(lines, "\n") + "\n"
	}
	list := "(none)"
	if len(open) > 0 {
		lines := []string{}
		for _, v := range open {
			lines = append(lines, openFindingLine(asObject(v)))
		}
		list = strings.Join(lines, "\n")
	}
	return evidence + "## open findings\n" + list + "\n"
}

// fixHunkDiff is fixloop.mjs fixHunkDiff: `git diff --no-index` between the
// content reviewed last round and the current content, named `file`.
func fixHunkDiff(file, previous string, current loopContent, workDir string, deps Deps) (*FileDiff, error) {
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return nil, err
	}
	tag, err := randomHex(deps.Rand)
	if err != nil {
		return nil, err
	}
	before := filepath.Join(workDir, "prev-"+tag)
	after := filepath.Join(workDir, "cur-"+tag)
	defer os.Remove(before)
	defer os.Remove(after)
	if err := os.WriteFile(before, []byte(previous), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(after, []byte(current.raw), 0o600); err != nil {
		return nil, err
	}
	out, code, ok := gitOK(workDir, gitx.ChildEnv(), []int{1}, "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "-U3", "--", before, after)
	if !ok {
		return nil, fmt.Errorf("git diff --no-index failed (exit %d)", code)
	}
	body := ""
	if strings.HasPrefix(out, "@@") {
		body = out
	} else if at := strings.Index(out, "\n@@"); at >= 0 {
		body = out[at+1:]
	}
	diffText := ""
	if body != "" {
		diffText = "--- a/" + file + "\n+++ b/" + file + "\n" + body
	}
	view, err := reviewText(diffText)
	if err != nil {
		return nil, err
	}
	diffText = view.text
	content := current.text
	if view.escaped || current.escaped {
		if !view.escaped {
			diffText = escapeReviewBytes(diffText)
		}
		if !current.escaped {
			content = escapeReviewBytes(content)
		}
		if diffText != "" {
			diffText = nonUTF8Notice + "\n" + diffText
		}
	}
	hunks, plus, minus := ParseDiff(diffText)
	return &FileDiff{File: file, Kind: "tracked", DiffText: diffText, Content: &content, Hunks: hunks, PlusCount: plus, MinusCount: minus}, nil
}

// insideHunks is fixloop.mjs insideHunks.
func insideHunks(f ledger.Object, hunks []Hunk) bool {
	start, sok := f.Get("line_start").(float64)
	end, eok := f.Get("line_end").(float64)
	if !sok || !eok {
		return false
	}
	for _, h := range hunks {
		last := float64(h.NewStart + max(h.NewLines, 1) - 1)
		if start >= float64(h.NewStart) && end <= last && start <= end {
			return true
		}
	}
	return false
}

// buildRecheckPacket is fixloop.mjs buildRecheckPacket: the recheck lens in
// contextMode, the moved-code text, then the cross-file evidence when it fits
// the packet budget (else its one-line cut, else nothing) and the open
// findings.
func buildRecheckPacket(diff *FileDiff, open []any, deps LoopDeps, paired, moved, mode string, extra extraEvidence) (*Packet, error) {
	in := deps.Input
	if in.RepoRoot == "" {
		in.RepoRoot = deps.RepoRoot
	}
	if in.Cfg == nil {
		in.Cfg = deps.Cfg
	}
	in, err := architectureReviewContext(in)
	if err != nil {
		return nil, err
	}
	if diff.AnswerSchema == "" { // B1395: a fix-hunk diff is not from ReadFileDiff
		ref := in.Base
		if ref == "" {
			ref = "HEAD"
		}
		withSchema := *diff
		withSchema.AnswerSchema = answerSchemaText(in.RepoRoot, ref, diff.File)
		diff = &withSchema
	}
	p, err := assemblePacketMode(diff, "recheck", in.RulesDigest, in.FactsExcerpt, deps.Cfg, paired, moved, mode)
	if err != nil || p.Status != "ok" {
		return p, err
	}
	appended := openFindingsText(open)
	out := *p
	if len(extra.files) == 0 && extra.omitted == 0 {
		out.Text = p.Text + appended
		out.TokensIn = p.TokensIn + EstimateTokens(appended)
		return &out, nil
	}
	baseline := p.Text + appended
	fits := EstimateTokens(baseline+extra.text) <= p.Budget
	cut := fmt.Sprintf("## cross-file evidence\n(%d other files omitted: packet budget)\n", extra.omitted+len(extra.files))
	addition := ""
	if fits {
		addition = extra.text
	} else if EstimateTokens(baseline+cut) <= p.Budget {
		addition = cut
	}
	out.Text = p.Text + addition + appended
	out.TokensIn = EstimateTokens(out.Text)
	out.HasExtra = true
	out.ExtraText = addition
	out.ExtraFiles, out.ExtraOmitted, out.ExtraTrimmed = []string{}, extra.omitted+len(extra.files), []string{}
	if fits {
		out.ExtraFiles, out.ExtraOmitted, out.ExtraTrimmed = extra.files, extra.omitted, extra.trimmed
	}
	return &out, nil
}

// recheckPlan is runRound's recheck before any session or write.
type recheckPlan struct {
	rel, content, hash string
	diff               *FileDiff
	extra              extraEvidence
	noFixHunks         bool
	pending            []any
	jevClosed          int // nits S1's resolved band closed (B1333)
	s1Rows             []ledger.Object
	whole              *Packet // nil: no session (no hunks or nothing open)
	parts              []recheckPart
	built              []*Packet    // one per part, every one ok
	stop               *recheckStop // the round stops before any session
}

func idKey(v any) string {
	b, _ := ledger.Stringify(v, false)
	return string(b)
}

// planRecheck is runRound up to the recheck session: the fix hunks and the
// whole packet. dry: the dry pass (no seam randomness, the work dir it made
// is removed again). ErrUnsupported for a part not ported.
func planRecheck(state ledger.Object, kind string, deps LoopDeps, dry bool, current loopContent) (*recheckPlan, error) {
	scopeFile := section(deps.Cfg, "review")["recheck_scope"] == "file"
	if deps.Input.WorkDir == "" {
		return nil, unsupported("a recheck with no work dir")
	}
	previous := ""
	switch rc := state.Get("reviewed_content").(type) {
	case nil:
	case string:
		previous = rc
	default:
		return nil, unsupported("a review state whose reviewed_content is not a string")
	}
	previous, err := previousReviewedContent(state, previous)
	if err != nil {
		return nil, err
	}
	file := state.Get("file").(string)
	hash, err := gitx.ContentHash(deps.RepoRoot, file)
	if err != nil {
		return nil, err
	}
	content := current.raw
	p := &recheckPlan{rel: file, content: content, hash: hash}
	session := deps.Session
	if dry {
		session.Rand = nil
		if _, err := os.Stat(deps.Input.WorkDir); os.IsNotExist(err) {
			defer os.Remove(deps.Input.WorkDir)
		}
	}
	if scopeFile {
		if p.diff, err = ReadFileDiff(deps.RepoRoot, file, deps.Input.Base); err != nil {
			if errors.Is(err, ErrUnsupported) {
				return nil, err
			}
			return nil, unsupported("a recheck_scope file diff that fails to read (" + err.Error() + ")")
		}
	} else if p.diff, err = fixHunkDiff(file, previous, current, deps.Input.WorkDir, session); err != nil {
		return nil, err
	}
	// the peers' diffs, read once for the evidence and the moves (Node's
	// memoised reader); any failure is none
	var peerDiffs []mvPeerDiff
	if deps.Input.Base != "" {
		peers := deps.Input.Peers
		if peers == nil {
			peers = deps.Input.ChangedFiles
		}
		peerDiffs, _ = readPeerDiffs(deps.RepoRoot, deps.Input.Base, file, peers)
		open, _ := state.Get("open").([]any)
		p.extra = crossFileEvidence(deps.RepoRoot, file, peerDiffs, &content, open, "", deps.Cfg)
	} else {
		p.extra = packExtraDiffs(nil, 0)
	}
	_, isString := state.Get("reviewed_content").(string)
	if kind == "recheck" && ((isString && previous == content) || len(p.diff.Hunks) == 0) && len(p.extra.files) == 0 {
		p.noFixHunks = true
		return p, nil
	}
	if len(p.diff.Hunks) == 0 && len(p.extra.files) == 0 {
		return p, nil
	}
	open, _ := state.Get("open").([]any)
	p.pending = open
	if !dry && deps.Jev != nil {
		p.pending = []any{}
		round := float64(num(state, "round"))
		if kind != "patch_check" {
			round++
		}
		for _, f := range open {
			probability, threshold, accepted := resolvedDecision(f, p.diff.DiffText, deps)
			if accepted {
				finding := asObject(f)
				outcome := "to_reviewer"
				if finding.Get("severity") == "nit" {
					outcome = "closed"
					p.jevClosed++
				}
				p.s1Rows = append(p.s1Rows, ledger.Object{{Key: "event", Value: "review.s1_resolved"}, {Key: "file", Value: file},
					{Key: "finding", Value: finding.Get("id")}, {Key: "severity", Value: finding.Get("severity")},
					{Key: "p", Value: probability}, {Key: "threshold", Value: threshold}, {Key: "round", Value: round}, {Key: "outcome", Value: outcome}})
				if outcome == "closed" {
					continue
				}
			}
			p.pending = append(p.pending, f)
		}
	}
	if len(p.pending) == 0 {
		return p, nil
	}
	mode := "recheck"
	if scopeFile {
		mode = "auto"
	}
	var moves *mvMoves
	if len(peerDiffs) > 0 {
		baseDiff := p.diff
		if !scopeFile {
			if baseDiff, err = ReadFileDiff(deps.RepoRoot, file, deps.Input.Base); err != nil && errors.Is(err, ErrUnsupported) {
				return nil, err
			}
		}
		if err == nil {
			m := mvMovedCode(baseDiff.DiffText, peerDiffs)
			moves = &m
		}
	}
	moved := movedText(moves, p.diff.Content, nil)
	lens, err := LoadLens("recheck")
	if err != nil {
		return nil, err
	}
	changed := deps.Input.ChangedFiles
	if changed == nil {
		changed = deps.Input.Peers
	}
	paired := PairedContext(PairedInput{RepoRoot: deps.RepoRoot, File: file, OwnedFiles: deps.Input.OwnedFiles, ChangedFiles: changed,
		TestFiles: deps.Input.TestFiles, Secrets: deps.Input.Secrets})
	whole, err := buildRecheckPacket(p.diff, p.pending, deps, paired, moved, mode, p.extra)
	if err != nil {
		return nil, err
	}
	p.whole = whole
	all := make([]int, len(p.pending))
	for i := range all {
		all[i] = i
	}
	p.parts = []recheckPart{{diff: p.diff, open: all}}
	if whole.Status != "ok" {
		// B683: a Markdown split_required is rechecked section by section;
		// any other status stops as it is
		if whole.Status != "split_required" || !markdownFile.MatchString(file) {
			p.stop = rsStopOf(whole)
		} else {
			p.parts, p.stop = packRecheck(lens, p.diff, p.pending, whole.Budget, moves)
		}
	}
	// every packet is built and held to the budget before any session
	for _, part := range p.parts {
		if p.stop != nil {
			break
		}
		if part.index == 0 {
			p.built = append(p.built, whole)
			continue
		}
		open := make([]any, 0, len(part.open))
		for _, i := range part.open {
			open = append(open, p.pending[i])
		}
		moved := movedText(moves, p.diff.Content, part.keys)
		packet, err := buildRecheckPacket(part.diff, open, deps, paired, moved, mode, p.extra)
		if err != nil {
			return nil, err
		}
		if packet.Status != "ok" {
			p.stop = rsStopOf(packet)
		} else if size := recheckTokens(lens, part.diff, open, moved); size > whole.Budget {
			p.stop = &recheckStop{status: "split_required", tokensIn: size, budget: whole.Budget}
		} else {
			p.built = append(p.built, packet)
			continue
		}
		p.stop.section, p.stop.hasSection = part.heading, true
	}
	if p.stop != nil {
		return p, nil
	}
	// B545: the session's ladder, second level and routes run like Node's;
	// only a config shape the port does not read stays with Node
	if err := levelGuards(deps.Cfg, "L2"); err != nil {
		return nil, err
	}
	return p, nil
}

// recheckSpawns is whether a planned recheck runs its session.
func (p *recheckPlan) spawns() bool {
	return p != nil && !p.noFixHunks && p.whole != nil && p.stop == nil
}

type recheckResult struct {
	verdict             Verdict
	tokensIn, tokensOut any
}

// recheckSession is fixloop.mjs recheckSession (B545: with its recovery):
// the prompt file, spawnWithTimeoutRetry on the run's config (B30's
// same-model timeout retry; a timed-out packet's second broken result tries
// review.second_levels.L2 through afterSchemaMiss), the stub guard plus the
// open-findings coverage check, and a schema miss's signed row and its one
// second-level try (that level's own ladder on a timeout or capacity).
func recheckSession(packet *Packet, deps LoopDeps, open []any) (recheckResult, error) {
	sd := deps.Session
	sd.WriteRow = deps.WriteRow
	workDir := deps.Input.WorkDir
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return recheckResult{}, err
	}
	suffix, err := randomHex(sd.Rand)
	if err != nil {
		return recheckResult{}, err
	}
	promptPath := filepath.Join(workDir, "recheck-"+suffix+".md")
	if err := os.WriteFile(promptPath, []byte(packet.Text), 0o600); err != nil {
		return recheckResult{}, err
	}
	defer os.Remove(promptPath)
	spec := sessionSpec{lens: "recheck", role: "reviewer", level: "L2"}
	sum := sha256.Sum256([]byte(packet.Text))
	r := &oneRun{spec: spec, text: packet.Text, hash: hex.EncodeToString(sum[:]), promptPath: promptPath, packet: packet,
		in: Input{Cfg: deps.Cfg, WorkDir: workDir}, deps: sd, recheck: true, timeouts: map[string]int{}}
	validate := func(res ledger.Object) Verdict {
		verdict := ValidateReview(res, packet.HunkHeaders, MinTokensOut(deps.Cfg))
		if !verdict.OK {
			return verdict
		}
		ids := map[string]bool{}
		resolved, _ := verdict.Review.Get("resolved").([]any)
		for _, entry := range resolved {
			ids[idKey(asObject(entry).Get("id"))] = true
		}
		for _, f := range open {
			if !ids[idKey(asObject(f).Get("id"))] {
				return Verdict{Reason: "schema", Detail: "resolved does not cover the packet open findings"}
			}
		}
		return verdict
	}
	var first retryResult
	if sd.Spawn != nil {
		// the first attempt runs on the spawner's own config (no cfg: no ladder)
		if first, err = r.timeoutRetry(nil, 0, false); err != nil {
			return recheckResult{}, err
		}
	}
	res := first.res
	verdict := validate(res)
	var tokensIn, tokensOut any
	if first.to != nil {
		if !verdict.OK && verdict.Reason == "schema" {
			sd.note(schemaInvalidRow(spec, res, r.hash, true))
		}
		tokensIn = addTokens(get(usageOf(first.broken), "tokens_in"), get(usageOf(res), "tokens_in"))
		tokensOut = addTokens(get(usageOf(first.broken), "tokens_out"), get(usageOf(res), "tokens_out"))
	} else {
		tokensIn = get(usageOf(res), "tokens_in")
		tokensOut = get(usageOf(res), "tokens_out")
	}
	if first.to == nil && !verdict.OK && verdict.Reason == "schema" {
		second, err := r.tryNext(res, "schema")
		if err != nil {
			return recheckResult{}, err
		}
		if second != nil {
			verdict = validate(second.res)
			tokensIn = addTokens(tokensIn, get(usageOf(second.res), "tokens_in"))
			tokensOut = addTokens(tokensOut, get(usageOf(second.res), "tokens_out"))
			if !verdict.OK && verdict.Reason == "schema" {
				sd.note(schemaInvalidRow(spec, second.res, r.hash, true))
			}
		}
	}
	publishFound(verdict, sd)
	return recheckResult{verdict: verdict, tokensIn: tokensIn, tokensOut: tokensOut}, nil
}

// stopBeforeRound is fixloop.mjs stopBeforeRound: a non-ok recheck packet is
// a terminal stop that is not a counted round (a Markdown section names its
// heading).
func stopBeforeRound(state ledger.Object, deps LoopDeps, kind, file, contentHash string, packet *recheckStop) ledger.Object {
	reason := packet.status
	open := []any{}
	for _, f := range state.Get("open").([]any) {
		open = append(open, asObject(f).Get("id"))
	}
	size := ledger.Object{{Key: "tokens_in", Value: float64(packet.tokensIn)}, {Key: "budget", Value: float64(packet.budget)}}
	if packet.hasSection {
		size = append(size, ledger.Field{Key: "section", Value: packet.section})
	}
	row := ledger.Object{{Key: "event", Value: "review.cap"}, {Key: "file", Value: file}, {Key: "round", Value: state.Get("round")}, {Key: "reason", Value: reason}, {Key: "open", Value: open}}
	row = append(row, size...)
	row = append(row, ledger.Field{Key: "lens", Value: kind})
	if !mustNote(deps.WriteRow, row) {
		return retry(state, kind, "ledger_write_failed")
	}
	state.Set("status", "stopped")
	state.Set("stop_content_hash", contentHash)
	state.Set("stop_lens", kind)
	state.Set("next", append(ledger.Object{{Key: "action", Value: "stop"}, {Key: "reason", Value: reason}}, size...))
	state.Set("pending_kind", nil)
	return state
}

// addAny is fixloop.mjs sum.
func addAny(a, b any) any { return addTokens(a, b) }

// runRecheck is runRound's recheck / patch_check branch.
func runRecheck(state ledger.Object, deps LoopDeps, kind string, content loopContent) (result ledger.Object, roundErr error) {
	defer func() {
		// A thrown session must still retry after S1 writes changed the state.
		if roundErr != nil && state.Get("s1_resolved_written") != nil {
			retry(state, kind, "unavailable")
		}
	}()
	s := loopSettingsFor(deps)
	late := "sweep"
	if section(deps.Cfg, "review")["late_findings"] == "block" {
		late = "block"
	}
	plan, err := planRecheck(state, kind, deps, false, content)
	if err != nil {
		return state, err
	}
	// Keep successful writes across a saved retry, including a partial batch
	// or a later round-row failure. A completed round drops these markers.
	written, _ := state.Get("s1_resolved_written").([]any)
	seenS1 := map[string]bool{}
	for _, key := range written {
		seenS1[idKey(key)] = true
	}
	for _, row := range plan.s1Rows {
		key := idKey([]any{plan.hash, kind, row.Get("round"), row.Get("finding")})
		if seenS1[idKey(key)] {
			continue
		}
		if !mustNote(deps.WriteRow, row) {
			return retry(state, kind, "ledger_write_failed"), nil
		}
		written = append(written, key)
		seenS1[idKey(key)] = true
		state.Set("s1_resolved_written", written)
	}
	stateOpen, _ := state.Get("open").([]any)
	stateLate, _ := state.Get("late").([]any)
	openBefore := len(stateOpen)
	draft := state.Clone()
	draft.Delete("s1_resolved_written")
	draft.Set("next", nil)
	draft.Set("pending_kind", nil)
	draft.Set("open", append([]any{}, stateOpen...))
	draftLate := append([]any{}, stateLate...)
	closed, newInHunks := plan.jevClosed, 0
	lateRows, staleRows := []ledger.Object{}, []ledger.Object{}

	// the ordered sets of fixloop.mjs (JS Set insertion order)
	type orderedSet struct {
		seen  map[string]bool
		items []any
	}
	add := func(set *orderedSet, v any) {
		if set.seen == nil {
			set.seen = map[string]bool{}
		}
		if k := idKey(v); !set.seen[k] {
			set.seen[k] = true
			set.items = append(set.items, v)
		}
	}
	var history, knownIDs, roundFindings, roundIDs, repeated orderedSet
	if h, ok := state.Get("finding_history").([]any); ok {
		for _, k := range h {
			add(&history, k)
		}
	}
	for _, f := range stateOpen {
		add(&history, findingKey(asObject(f)))
	}
	for _, f := range stateLate {
		add(&history, findingKey(asObject(f)))
	}
	if ids, ok := state.Get("finding_ids").([]any); ok {
		for _, id := range ids {
			add(&knownIDs, id)
		}
	}
	for _, f := range stateOpen {
		add(&knownIDs, asObject(f).Get("id"))
	}
	for _, f := range stateLate {
		add(&knownIDs, asObject(f).Get("id"))
	}
	var tokensIn, tokensOut any
	var packetInfo ledger.Object
	var extraFiles, extraTrimmed orderedSet
	extraOmitted, hasExtra := 0, false

	if plan.noFixHunks {
		state.Set("next", nextStep("action", "fix", "level", state.Get("level"), "trigger", nil, "reason", "no-fix-hunks"))
		state.Set("pending_kind", nil)
		return state, nil
	}
	if len(plan.diff.Hunks) > 0 || len(plan.extra.files) > 0 {
		pending := plan.pending
		draft.Set("open", []any{})
		if len(pending) > 0 {
			if plan.stop != nil {
				return stopBeforeRound(state, deps, kind, plan.rel, plan.hash, plan.stop), nil
			}
			resolved := map[int]bool{}
			inside, blocking := []any{}, []any{}
			nextRound := float64(num(state, "round") + 1)
			for pi, part := range plan.parts {
				packet := plan.built[pi]
				currentText := normaliseWhitespace(plan.content + "\n" + currentDiffLines(packet.ExtraText))
				if packet.HasExtra {
					hasExtra = true
					for _, f := range packet.ExtraFiles {
						add(&extraFiles, f)
					}
					for _, f := range packet.ExtraTrimmed {
						add(&extraTrimmed, f)
					}
					extraOmitted = max(extraOmitted, packet.ExtraOmitted)
				}
				packetInfo = mergePacketInfo(packetInfo, packet)
				partOpen := make([]any, 0, len(part.open))
				for _, i := range part.open {
					partOpen = append(partOpen, pending[i])
				}
				session, err := recheckSession(packet, deps, partOpen)
				if err != nil {
					return state, err
				}
				tokensIn = addAny(tokensIn, session.tokensIn)
				tokensOut = addAny(tokensOut, session.tokensOut)
				if !session.verdict.OK {
					row := ledger.Object{{Key: "event", Value: "review.unavailable"}, {Key: "file", Value: plan.rel}, {Key: "lens", Value: "recheck"}, {Key: "reason", Value: session.verdict.Reason}}
					if part.index != 0 {
						row = append(row, ledger.Field{Key: "section", Value: float64(part.index)})
					}
					note(deps.WriteRow, row)
					reason := session.verdict.Reason
					if reason == "" {
						reason = "unavailable"
					}
					return retry(state, kind, reason), nil
				}
				reviews := []ledger.Object{session.verdict.Review}
				resolvedAnswers, _ := reviews[0].Get("resolved").([]any)
				misquoted, quotes, misquotedIndices := []any{}, []string{}, []int{}
				for _, i := range part.open {
					f := asObject(pending[i])
					yes, quote := recheckAnswer(resolvedAnswers, f.Get("id"), currentText)
					resolved[i] = yes
					if quote != "" {
						misquoted = append(misquoted, f)
						quotes = append(quotes, quote)
						misquotedIndices = append(misquotedIndices, i)
					}
				}
				if len(misquoted) > 0 {
					secondPacket := quoteCheckPacket(packet, partOpen, misquoted, quotes, plan.content, deps.Cfg)
					if secondPacket != nil {
						second, err := recheckSession(secondPacket, deps, misquoted)
						if err != nil {
							return state, err
						}
						tokensIn = addAny(tokensIn, second.tokensIn)
						tokensOut = addAny(tokensOut, second.tokensOut)
						if !second.verdict.OK {
							row := ledger.Object{{Key: "event", Value: "review.unavailable"}, {Key: "file", Value: plan.rel}, {Key: "lens", Value: "recheck"}, {Key: "reason", Value: second.verdict.Reason}}
							if part.index != 0 {
								row.Set("section", float64(part.index))
							}
							note(deps.WriteRow, row)
							reason := second.verdict.Reason
							if reason == "" {
								reason = "unavailable"
							}
							return retry(state, kind, reason), nil
						}
						reviews = append(reviews, second.verdict.Review)
						answers, _ := second.verdict.Review.Get("resolved").([]any)
						for _, i := range misquotedIndices {
							resolved[i], _ = recheckAnswer(answers, asObject(pending[i]).Get("id"), currentText)
						}
					}
					for _, i := range misquotedIndices {
						outcome := "open"
						if resolved[i] {
							outcome = "resolved"
						}
						staleRows = append(staleRows, ledger.Object{{Key: "event", Value: "review.stale_finding"}, {Key: "file", Value: plan.rel}, {Key: "round", Value: nextRound},
							{Key: "finding", Value: asObject(pending[i]).Get("id")}, {Key: "reason", Value: "current_lines_not_found"}, {Key: "outcome", Value: outcome}})
					}
				}
				findingIdentity := func(f ledger.Object) string {
					return idKey([]any{findingKey(f), f.Get("line_start"), f.Get("line_end")})
				}
				found := []any{}
				firstFindings := map[string]bool{}
				for sessionIndex, review := range reviews {
					findings, _ := review.Get("findings").([]any)
					for _, v := range findings {
						f := asObject(v)
						identity := findingIdentity(f)
						// Only the quote check can repeat its own packet's
						// first session. Equal claims at other locations, in
						// another packet, or within one session all survive.
						if sessionIndex == 1 && firstFindings[identity] {
							continue
						}
						if sessionIndex == 0 {
							firstFindings[identity] = true
						}
						found = append(found, v)
					}
				}
				if part.index != 0 {
					found = sectionFindings(found, part.index)
				}
				found, refuted := refuteFindings(plan.rel, found, deps)
				draft = appendRefutations(draft, refuted)
				for _, v := range found {
					f := asObject(v)
					key := findingKey(f)
					collision := roundIDs.seen[idKey(f.Get("id"))]
					for _, v := range stateOpen {
						prior := asObject(v)
						if idKey(prior.Get("id")) == idKey(f.Get("id")) && findingIdentity(prior) != findingIdentity(f) {
							collision = true
						}
					}
					if collision {
						f = f.Clone()
						f.Set("id", recheckFreshID(f.Get("id"), func(id any) bool { return knownIDs.seen[idKey(id)] || roundIDs.seen[idKey(id)] }))
					}
					add(&roundFindings, key)
					add(&roundIDs, f.Get("id"))
					if kind == "recheck" && !knownIDs.seen[idKey(f.Get("id"))] && history.seen[idKey(key)] {
						f.Set("repeated", true)
						add(&repeated, f.Get("id"))
					}
					if insideHunks(f, plan.diff.Hunks) {
						inside = append(inside, f)
						continue
					}
					draftLate = append(draftLate, f)
					row := ledger.Object{{Key: "event", Value: "review.late_finding"}, {Key: "file", Value: plan.rel}, {Key: "round", Value: nextRound}}
					row = present(row, "finding", renameID(f))
					row = present(row, "severity", f)
					row = present(row, "line_start", f)
					row = present(row, "line_end", f)
					lateRows = append(lateRows, append(row, ledger.Field{Key: "mode", Value: late}))
					if late == "block" && f.Get("severity") != "nit" {
						blocking = append(blocking, f)
					}
				}
			}
			stillOpen := []any{}
			for i, f := range pending {
				if !resolved[i] {
					stillOpen = append(stillOpen, f)
				}
			}
			closed += len(pending) - len(stillOpen)
			fixNow := triage(plan.rel, inside, false, plan.diff.DiffText, deps)
			newInHunks = len(fixNow)
			open := append(append(stillOpen, fixNow...), blocking...)
			draft.Set("open", open)
		}
	}
	// A patch_check with no fix hunks closed nothing: B73 still stops it.
	draft.Set("late", draftLate)
	draftOpen := draft.Get("open").([]any)
	allRepeated, anyRepeated := true, false
	for _, f := range draftOpen {
		if truthyValue(asObject(f).Get("repeated")) {
			anyRepeated = true
		} else {
			allRepeated = false
		}
	}
	unweighted := (len(staleRows) > 0 || len(repeated.items) > 0 || anyRepeated) && allRepeated
	if kind != "patch_check" {
		draft.Set("round", float64(num(draft, "round")+1))
		if !unweighted {
			draft.Set("rounds_at_level", float64(num(draft, "rounds_at_level")+1))
		}
		if !unweighted && heavyRound(draftOpen, s.warnThreshold) {
			draft.Set("warn_rounds_at_level", float64(num(draft, "warn_rounds_at_level")+1))
		}
	} else {
		draft.Set("rounds_at_level", 0.0)
		draft.Set("warn_rounds_at_level", 0.0)
	}
	saveReviewedContent(&draft, content)
	if len(history.items) > 0 || len(roundFindings.items) > 0 {
		all := history
		for _, k := range roundFindings.items {
			add(&all, k)
		}
		draft.Set("finding_history", append([]any{}, all.items...))
	}
	if len(knownIDs.items) > 0 || len(roundIDs.items) > 0 {
		all := knownIDs
		for _, id := range roundIDs.items {
			add(&all, id)
		}
		draft.Set("finding_ids", append([]any{}, all.items...))
	}
	if packetInfo != nil {
		draft.Set("last_packet", packetInfo)
	} else {
		draft.Set("last_packet", nil)
	}
	roundRow := ledger.Object{{Key: "event", Value: "review.round"}, {Key: "file", Value: plan.rel}, {Key: "round", Value: draft.Get("round")},
		{Key: "level", Value: draft.Get("level")}, {Key: "kind", Value: kind}, {Key: "open_before", Value: float64(openBefore)},
		{Key: "closed", Value: float64(closed)}, {Key: "new_in_hunks", Value: float64(newInHunks)}, {Key: "late", Value: float64(len(lateRows))},
		{Key: "open_after", Value: float64(len(draftOpen))}, {Key: "tokens_in", Value: tokensIn}, {Key: "tokens_out", Value: tokensOut}}
	if packetInfo != nil {
		roundRow = append(roundRow, ledger.Field{Key: "context_mode", Value: packetInfo.Get("context_mode")})
	}
	if hasExtra {
		roundRow = append(roundRow, ledger.Field{Key: "extra_files", Value: append([]any{}, extraFiles.items...)},
			ledger.Field{Key: "extra_files_omitted", Value: float64(extraOmitted)},
			ledger.Field{Key: "extra_files_trimmed", Value: append([]any{}, extraTrimmed.items...)})
	}
	if len(repeated.items) > 0 {
		roundRow = append(roundRow, ledger.Field{Key: "repeated", Value: append([]any{}, repeated.items...)})
	}
	if len(draftOpen) == 0 {
		draft.Set("status", "complete")
		draft.Set("next", nextStep("action", "complete"))
	} else {
		after := map[string]bool{}
		for _, f := range draftOpen {
			after[idKey(asObject(f).Get("id"))] = true
		}
		var closedSet orderedSet
		for _, f := range stateOpen {
			if id := asObject(f).Get("id"); !after[idKey(id)] {
				add(&closedSet, id)
			}
		}
		var next ledger.Object
		if unweighted && kind != "patch_check" {
			next = nextStep("action", "fix", "level", draft.Get("level"), "trigger", nil)
		} else {
			next = decideNextKind(draft, openBefore, s, kind, len(closedSet.items))
		}
		draft.Set("next", next)
		if next.Get("action") == "stop" {
			draft.Set("status", "stopped")
			draft.Set("stop_content_hash", plan.hash)
		}
	}
	rows := append(append(staleRows, lateRows...), roundRow)
	if draft.Get("status") == "stopped" {
		open := []any{}
		for _, f := range draftOpen {
			open = append(open, asObject(f).Get("id"))
		}
		rows = append(rows, ledger.Object{{Key: "event", Value: "review.cap"}, {Key: "file", Value: plan.rel}, {Key: "round", Value: draft.Get("round")},
			{Key: "reason", Value: draft.Get("next").(ledger.Object).Get("reason")}, {Key: "open", Value: open}})
	}
	for _, row := range rows {
		if !mustNote(deps.WriteRow, row) {
			return retry(state, kind, "ledger_write_failed"), nil
		}
	}
	state.Delete("s1_resolved_written")
	for _, f := range draft {
		state.Set(f.Key, f.Value)
	}
	if state.Get("status") == "complete" {
		approved := ledger.Object{{Key: "event", Value: "review.approved"}, {Key: "file", Value: plan.rel}, {Key: "content_hash", Value: plan.hash}, {Key: "round", Value: state.Get("round")}}
		// B1248: the signed review context, as the full review writes it
		// (B1235); on error the row is written without it.
		if context, err := BlockProofContext(deps.RepoRoot, deps.Input.Base, plan.rel); err == nil {
			approved.Set("review_context", context)
		}
		note(deps.WriteRow, approved)
	}
	return state, nil
}

// truthyValue is JS truthiness for a JSON value.
func truthyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && x == x
	case string:
		return x != ""
	}
	return true
}
