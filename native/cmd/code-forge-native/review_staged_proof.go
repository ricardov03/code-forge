package main

// B1235: proven-file skip for review --staged. A staged file whose exact
// bytes (path and sha256) already hold a valid signed review.approved or
// review.answered row in this project's ledger is not sent to the reviewer
// again, but only when the signed row also carries review_context equal to
// this commit's key (review.ProofContext, which the block review also uses
// to write it): the file's HEAD parent, the lens texts, HEAD's reviewer
// config, the rules and lessons that judge the commit, and the intent and
// acceptance. Same bytes judged under other rules prove nothing. Everything
// fails closed: any doubt (no or other review_context, bad MAC, missing or
// bad run signer, a malformed row, a later non-approving review of the same
// bytes) leaves the file on the review list, and a ledger that cannot be read
// refuses the commit before any reviewer runs. Waived rows never prove
// bytes. Each skip is written in the commit's receipt and named in --json.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/reviewcache"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/sign"
)

// stagedProofSkip is one staged file left out of the review: the proving
// row's run and MAC, for the receipt.
type stagedProofSkip struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Run    string `json:"run"`
	MAC    string `json:"mac"`
}

// stagedProofContext is the review context a proving row must name for file:
// what the reviewer would judge besides the bytes. fields is the staged
// review's cache key (stagedCacheFields): its lens, reviewer config and
// intent/acceptance hashes are reused; rules is stagedContextHash, HEAD's
// rules and lessons. The block review writes the same value
// (review.BlockProofContext).
func stagedProofContext(root, head, file, rules string, fields reviewcache.Fields) string {
	return review.ProofContext(root, head, file, review.ProofFields{Lens: fields.Lens, Reviewer: fields.Reviewer, Rules: rules, Acceptance: fields.Acceptance})
}

// stagedProven splits files into those still to review and those proven by a
// signed ledger row for the staged bytes in tree under this commit's review
// context. cfg is the config that judges the commit (HEAD's, B1209); it names
// the project slug. Any doubt proves nothing: every file stays on the review
// list. A ledger that cannot be read is an error: the caller refuses the
// commit before any reviewer runs (owner amendment C2).
func stagedProven(root, head, tree string, cfg map[string]any, fields reviewcache.Fields, files []string) ([]string, []stagedProofSkip, error) {
	ledgerView := stagedLoadProofLedger(root, cfg)
	return stagedProvenWithLedger(root, head, tree, cfg, fields, files, ledgerView)
}

// The command owns this view and passes it to both skip policy and file proof.
// No process-global snapshot can hide a ledger change between invocations.
var stagedReadProofLedger = ledger.ReadAllRows

type stagedProofLedger struct {
	raw []ledger.Row
	err error
}

func stagedLoadProofLedger(root string, cfg map[string]any) stagedProofLedger {
	home := os.Getenv("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return stagedProofLedger{}
	}
	raw, err := stagedReadProofLedger(filepath.Join(home, ".code-forge", "ledger"), session.SlugFor(cfg, config.ProjectRootFor(root)))
	return stagedProofLedger{raw: raw, err: err}
}

func stagedProvenWithLedger(root, head, tree string, cfg map[string]any, fields reviewcache.Fields, files []string, view stagedProofLedger) ([]string, []stagedProofSkip, error) {
	if len(files) == 0 || head == "" {
		return files, nil, nil
	}
	slug := session.SlugFor(cfg, config.ProjectRootFor(root))
	raw, err := view.raw, view.err
	if err != nil {
		return nil, nil, fmt.Errorf("the ledger of project %s cannot be read (%v); the proven-file check cannot run. Repair or restore the ledger file, then commit again", slug, err)
	}
	rows := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		row, ok := r.(map[string]any)
		if !ok {
			return files, nil, nil // a row that is not an object: malformed ledger
		}
		rows = append(rows, row)
	}
	skipsOff := proofSkipRead(root, rows)
	if skipsOff.All {
		return files, nil, nil // B1239/B1381: an audit escape turned every skip off
	}
	keys := map[string][]byte{}
	keyOf := func(run string) []byte {
		if key, seen := keys[run]; seen {
			return key
		}
		var key []byte
		if runIDPattern.MatchString(run) {
			if message, secret, ok := ledgerLoadKey(run); ok && message == "" {
				if decoded, err := hex.DecodeString(secret); err == nil && len(decoded) == 32 {
					key = decoded
				}
			}
		}
		keys[run] = key
		return key
	}
	byFile := make(map[string][]map[string]any)
	for _, row := range rows {
		if file, ok := row["file"].(string); ok {
			byFile[file] = append(byFile[file], row)
		}
	}
	rules := stagedContextHash(root, head, cfg)
	// B1246: one listing per folder and one cat-file --batch for the staged
	// bytes and their HEAD parents, instead of two ls-tree and a cat-file
	// per file
	review.PrefetchTreeBlobs(root, []string{tree, head}, files)
	pending := []string{}
	skips := []stagedProofSkip{}
	for _, file := range files {
		if skipsOff.off(file) {
			pending = append(pending, file) // B1381: a warning or nit escape of this file
			continue
		}
		data, ok := stagedTreeBlob(root, tree, file)
		if !ok {
			pending = append(pending, file)
			continue
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])
		context := stagedProofContext(root, head, file, rules, fields)
		if proof := stagedProofRow(byFile[file], slug, file, hash, context, keyOf); proof != nil {
			skips = append(skips, *proof)
			continue
		}
		pending = append(pending, file)
	}
	return pending, skips, nil
}

// stagedProofRow reads the rows for file at hash in ledger order: a verified
// approval or answer for this review context proves the bytes, a later
// non-approving review of the same bytes takes that proof back (as the block
// close gate reads it), whatever its context.
func stagedProofRow(rows []map[string]any, slug, file, hash, context string, keyOf func(string) []byte) *stagedProofSkip {
	// Include stale rows even when they carry no content hash or occur later.
	staleRows := []any{}
	for _, row := range rows {
		if row["event"] == "review.stale_finding" {
			staleRows = append(staleRows, row)
		}
	}
	var proof *stagedProofSkip
	for _, r := range rows {
		if r["file"] != file || r["content_hash"] != hash {
			continue
		}
		switch r["event"] {
		case "review.approved", "review.answered":
			if r["event"] == "review.approved" && review.ApprovalHasLegacyStale(staleRows, r) {
				continue
			}
			if r["review_context"] != context {
				continue // other or no review context: the row cannot vouch for this judgment
			}
			if row := stagedProofVerified(r, slug, file, hash, keyOf); row != nil {
				proof = row
			}
		default:
			if stagedProofDenial(r) {
				proof = nil
			}
		}
	}
	return proof
}

// stagedProofVerified is the row's proof when its MAC verifies with its run's
// signer; nil on any doubt.
func stagedProofVerified(r map[string]any, slug, file, hash string, keyOf func(string) []byte) *stagedProofSkip {
	if project, has := r["project"]; has && project != slug {
		return nil
	}
	run, _ := r["run"].(string)
	mac, _ := r["mac"].(string)
	if run == "" || mac == "" {
		return nil
	}
	key := keyOf(run)
	if key == nil {
		return nil
	}
	if result, err := sign.VerifyRow(r, key); err != nil || !result.OK {
		return nil
	}
	return &stagedProofSkip{File: file, SHA256: hash, Run: run, MAC: mac}
}

// stagedProofDenial is a review of the same bytes that did not approve: a
// result that is not a clean approval, a round that left findings open, or a
// cap. Rows that never reviewed (stale, unavailable, answers) say nothing.
// Denials count signed or not: they can only take a proof away.
func stagedProofDenial(r map[string]any) bool {
	switch r["event"] {
	case "review.result":
		if gatecheck.NeverReviewed(r) {
			return false
		}
		if r["approved"] != true {
			return true
		}
		open, _ := r["open"].([]any)
		for _, item := range open {
			if f, ok := item.(map[string]any); ok && f["severity"] == "critical" {
				return true
			}
		}
		return false
	case "review.round":
		return r["open_after"] != float64(0)
	case "review.cap":
		return true
	}
	return false
}

// stagedProofReceipt is the receipt text for skipped files: one line each.
func stagedProofReceipt(skips []stagedProofSkip) []string {
	lines := make([]string, 0, len(skips))
	for _, s := range skips {
		lines = append(lines, "proven "+strconv.Quote(s.File)+" sha256="+s.SHA256+" run="+s.Run+" mac="+s.MAC)
	}
	return lines
}

// stagedProofJSON is the staged review's --json line with the skipped files.
func stagedProofJSON(source string, skips []stagedProofSkip) string {
	if len(skips) == 0 {
		return fmt.Sprintf("{\"ok\":true,\"staged\":true,\"source\":%q}", source)
	}
	list, err := json.Marshal(skips)
	if err != nil {
		list = []byte("[]")
	}
	return fmt.Sprintf("{\"ok\":true,\"staged\":true,\"source\":%q,\"proven_skipped\":%s}", source, list)
}

// stagedProofNote is the plain-text line naming the skipped files.
func stagedProofNote(skips []stagedProofSkip) string {
	if len(skips) == 0 {
		return ""
	}
	names := make([]string, 0, len(skips))
	for _, s := range skips {
		names = append(names, s.File)
	}
	return fmt.Sprintf("proven files skipped (%d, signed ledger rows): %s", len(skips), strings.Join(names, ", "))
}

// stagedProofSkipOff is true when an audit escape turned any staged skip
// off (all, or for some files; B1239, B1381). Skips are on until an audit
// escape: a hook.audit.escape row in the project's ledger keeps its effect
// until a state signed with the user's hook signer says "on" and names it.
// A missing, hand-written or bad-MAC state counts only as "no state": it
// never turns skips back on. proofSkipRead gives which files are off.
func stagedProofSkipOff(root string, rows []map[string]any) bool {
	return proofSkipRead(root, rows).any()
}

// stagedSkipsOff is true when some staged skip (whole-index and per-file
// cache, generator, proven file) is off, read before the first one. A ledger
// that cannot be read counts as all off: no skip without the check
// (stagedProven then refuses the commit).
func stagedSkipsOff(root string, cfg map[string]any) bool {
	return stagedSkipsOffWithLedger(root, stagedLoadProofLedger(root, cfg))
}

func stagedSkipsOffWithLedger(root string, view stagedProofLedger) bool {
	return stagedSkipSwitchWithLedger(root, view).any()
}

// stagedSkipSwitch is the B1381 switch with the project's ledger.
func stagedSkipSwitch(root string, cfg map[string]any) proofSkipSwitch {
	return stagedSkipSwitchWithLedger(root, stagedLoadProofLedger(root, cfg))
}
