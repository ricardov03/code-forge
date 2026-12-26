package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
)

// B1381: one skip-audit escape no longer turns off every staged skip. A
// warning or nit escape turns skips off for its own file; a critical one,
// one with an empty or unknown severity, an escape the signed state names
// but the ledger lacks, or an unreadable ledger turns them all off.

const hookSkipsUsage = "usage: code-forge hook skips on\n"

// hookSkipsNext is the command the notice line names.
const hookSkipsNext = "code-forge hook skips on"

// proofSkipEscape is one active audit escape (ledger row the owner has not
// cleared through a valid signed state).
type proofSkipEscape struct {
	ID, File, Severity, Finding string
}

// proofSkipSwitch is the B1381 switch: all skips off, or the files whose
// skips are off.
type proofSkipSwitch struct {
	All     bool
	Files   map[string]bool
	Escapes []proofSkipEscape
	// Reason says why all skips are off when no escape row explains it.
	Reason string
	// Ledger is true when the ledger could not be read.
	Ledger bool
}

func (s proofSkipSwitch) off(file string) bool { return s.All || s.Files[file] }

// any is true when some skip is off.
func (s proofSkipSwitch) any() bool { return s.All || len(s.Files) > 0 }

// touches is true when one of files has its skips off.
func (s proofSkipSwitch) touches(files []string) bool {
	for _, file := range files {
		if s.off(file) {
			return true
		}
	}
	return false
}

// on are the files of list whose skips are on, in list order.
func (s proofSkipSwitch) on(list []string) []string {
	out := []string{}
	for _, file := range list {
		if !s.off(file) {
			out = append(out, file)
		}
	}
	return out
}

// restore is listed without the files a skip dropped (not in kept), except
// the files whose skips are off: those are reviewed. listed order is kept.
func (s proofSkipSwitch) restore(listed, kept []string) []string {
	keep := map[string]bool{}
	for _, file := range kept {
		keep[file] = true
	}
	out := []string{}
	for _, file := range listed {
		if keep[file] || s.off(file) {
			out = append(out, file)
		}
	}
	return out
}

// proofSkipRead reads the switch from the project's ledger rows and the
// repository's signed state. Signed or not, an escape row can only turn
// skips off; only a state signed with the user's hook signer that says "on"
// and names an escape id turns that escape's effect back off.
func proofSkipRead(root string, rows []map[string]any) proofSkipSwitch {
	state, named := hookProofSkipState(root)
	cleared := hookProofSkipCleared(root)
	sw := proofSkipSwitch{Files: map[string]bool{}}
	inLedger := map[string]bool{}
	seen := map[string]bool{}
	for _, r := range rows {
		if r["event"] != hookAuditEscapeRow {
			continue
		}
		id, ok := r["escape"].(string)
		if !ok || id == "" {
			continue
		}
		inLedger[id] = true
		if cleared[id] {
			continue
		}
		file, _ := r["file"].(string)
		severity, _ := r["severity"].(string)
		finding, _ := r["finding"].(string)
		key := id + "\x00" + file + "\x00" + severity
		if seen[key] {
			continue
		}
		seen[key] = true
		sw.Escapes = append(sw.Escapes, proofSkipEscape{ID: id, File: file, Severity: severity, Finding: finding})
	}
	if state == "off" {
		if len(named) == 0 {
			sw.All, sw.Reason = true, "the signed proof-skip state says off and names no escape"
		}
		for _, id := range sortedKeys(named) {
			if !inLedger[id] && !cleared[id] {
				sw.All, sw.Reason = true, "escape "+proofSkipText(id)+" named by the proof-skip state has no ledger row"
				break
			}
		}
	}
	for _, e := range sw.Escapes {
		if (e.Severity == "warning" || e.Severity == "nit") && e.File != "" {
			sw.Files[e.File] = true
			continue
		}
		sw.All = true // critical, empty or unknown severity: fail closed
	}
	return sw
}

// stagedSkipSwitchWithLedger is the switch for a command's ledger view; a
// ledger that cannot be read turns every skip off.
func stagedSkipSwitchWithLedger(root string, view stagedProofLedger) proofSkipSwitch {
	if view.err != nil {
		return proofSkipSwitch{All: true, Files: map[string]bool{}, Ledger: true, Reason: "the ledger cannot be read (" + view.err.Error() + ")"}
	}
	rows := []map[string]any{}
	for _, r := range view.raw {
		if row, ok := r.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return proofSkipRead(root, rows)
}

// notice is the one line run start, status and doctor print while skips are
// off; "" when they are on.
func (s proofSkipSwitch) notice() string {
	if !s.any() {
		return ""
	}
	if s.Ledger {
		return "proof skips off for all files (" + s.Reason + "); next: repair or restore the ledger file"
	}
	files := map[string]bool{}
	parts := []string{}
	for _, e := range s.Escapes {
		severity := e.Severity
		if severity == "" {
			severity = "no severity"
		}
		file := e.File
		if file == "" {
			file = "(no file)"
		}
		files[file] = true
		parts = append(parts, proofSkipText(file)+" (escape "+proofSkipText(e.ID)+", "+proofSkipText(severity)+")")
	}
	what := strings.Join(parts, ", ")
	if s.All {
		what = "all files"
		if len(parts) > 0 {
			what += ": " + strings.Join(parts, ", ")
		}
		if s.Reason != "" {
			what += " (" + s.Reason + ")"
		}
	}
	after := "file"
	if len(files) != 1 {
		after = "files"
	}
	return "proof skips off for " + what + "; next: " + hookSkipsNext + " (after you fixed the " + after + ")"
}

// proofSkipText is ledger text made safe for one terminal line: control
// characters (newlines, ESC) are escaped as in JSON, and every other rune
// that is not printable (DEL, C1 controls such as U+009B, bidi and format
// characters such as U+202E) as \uXXXX, so a finding cannot hide or forge
// the escape lines the owner confirms.
func proofSkipText(s string) string {
	q := reviewQuote(s)
	if len(q) < 2 {
		return q
	}
	var b strings.Builder
	for _, r := range q[1 : len(q)-1] {
		switch {
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r > 0xFFFF:
			fmt.Fprintf(&b, "\\U%08X", r)
		default:
			fmt.Fprintf(&b, "\\u%04X", r)
		}
	}
	return b.String()
}

// proofSkipIDOK is true for an escape id the line-based signed state can
// hold and read back: printable ASCII with no space.
func proofSkipIDOK(id string) bool {
	for i := 0; i < len(id); i++ {
		if id[i] <= ' ' || id[i] > '~' {
			return false
		}
	}
	return id != ""
}

// proofSkipWorthReading is false when the repository holding dir can have
// no skip turned off: it has no proof-skip state file and its project's
// ledger reads cleanly and holds no audit escape row. Then run start, status
// and doctor make no git call for the switch. It reads only files (.git,
// gitdir, commondir, the working tree's config, the ledger); when it cannot
// tell (GIT_DIR set, an unreadable .git file or config) it is true and the
// full read decides. A deleted state file next to an escape row, and a
// ledger that cannot be read (all skips off), still print the notice.
func proofSkipWorthReading(dir string) bool {
	if os.Getenv("GIT_DIR") != "" {
		return true
	}
	d, err := filepath.Abs(dir)
	if err == nil {
		d, err = filepath.EvalSymlinks(d) // walk the real parents, as git does
	}
	if err != nil {
		return true
	}
	for {
		dotgit := filepath.Join(d, ".git")
		if info, err := os.Stat(dotgit); err == nil {
			common := dotgit
			if !info.IsDir() {
				data, err := os.ReadFile(dotgit)
				gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
				if err != nil || !ok {
					return true
				}
				common = strings.TrimSpace(gitdir)
				if !filepath.IsAbs(common) {
					common = filepath.Join(d, common)
				}
			}
			if data, err := os.ReadFile(filepath.Join(common, "commondir")); err == nil {
				shared := strings.TrimSpace(string(data))
				if !filepath.IsAbs(shared) {
					shared = filepath.Join(common, shared)
				}
				common = shared
			}
			if _, err := os.Lstat(filepath.Join(common, "code-forge-hook", "proof-skip")); err == nil {
				return true
			}
			return proofSkipLedgerHasEscape(d)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}

// proofSkipLedgerHasEscape is true when the ledger of the project at top
// (slug from the working tree's config, as far as files tell) has an audit
// escape row, cannot be read (the staged review then turns every skip off)
// or cannot be told.
func proofSkipLedgerHasEscape(top string) bool {
	home := os.Getenv("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return false // stagedLoadProofLedger reads no ledger either
	}
	root := config.ProjectRootFor(top)
	var cfg map[string]any
	if _, err := os.Stat(filepath.Join(root, config.Filename)); err == nil {
		if cfg, err = config.LoadFile(filepath.Join(root, config.Filename)); err != nil {
			return true
		}
	}
	dir, slug := filepath.Join(home, ".code-forge", "ledger"), session.SlugFor(cfg, root)
	rows, err := ledger.ReadAllRows(dir, slug)
	if err != nil {
		return true // a ledger that cannot be read turns every skip off (stagedSkipSwitchWithLedger)
	}
	for _, r := range rows {
		if row, ok := r.(map[string]any); ok && row["event"] == hookAuditEscapeRow {
			return true
		}
	}
	return false
}

// proofSkipSwitchAt reads the switch of the repository holding dir with
// HEAD's config; ok is false outside a git repository and when no skip
// can be off there (proofSkipWorthReading).
func proofSkipSwitchAt(dir string) (proofSkipSwitch, bool) {
	if !proofSkipWorthReading(dir) {
		return proofSkipSwitch{}, false
	}
	root, err := gitx.RepoTop(dir)
	if err != nil {
		return proofSkipSwitch{}, false
	}
	cfg, _, _ := review.ProofConfig(root, reviewCommitOf("HEAD", root))
	return stagedSkipSwitchWithLedger(root, stagedLoadProofLedger(root, cfg)), true
}

// proofSkipNotice is the notice line for the repository holding dir.
func proofSkipNotice(dir string) string {
	sw, ok := proofSkipSwitchAt(dir)
	if !ok {
		return ""
	}
	return sw.notice()
}

// proofSkipJSON is the status --json value of the switch: nil when skips
// are on.
func proofSkipJSON(dir string) any {
	sw, ok := proofSkipSwitchAt(dir)
	if !ok || !sw.any() {
		return nil
	}
	files := sortedKeys(sw.Files)
	list := []any{}
	for _, f := range files {
		list = append(list, f)
	}
	escapes := []any{}
	for _, e := range sw.Escapes {
		escapes = append(escapes, ledger.Object{{Key: "id", Value: e.ID}, {Key: "file", Value: e.File}, {Key: "severity", Value: e.Severity}})
	}
	return ledger.Object{{Key: "all", Value: sw.All}, {Key: "files", Value: list}, {Key: "escapes", Value: escapes}, {Key: "notice", Value: sw.notice()}}
}

// hookSkipsGrant names a run of this repository (its workspace shares the
// git common dir, or is the same project root) whose autopilot grant is
// active (autopilot.ReadNode, read-only) or cannot be read; "" when none
// is. Ended runs and unreadable run records are skipped.
func hookSkipsGrant(home, root string, now time.Time) (string, error) {
	names, err := os.ReadDir(filepath.Join(home, ".code-forge", "runs"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	common, _ := hookGitPath(root, "--git-common-dir")
	want := statusReal(config.ProjectRootFor(root))
	sameRepo := map[string]bool{}
	ours := func(workspace string) bool {
		match, known := sameRepo[workspace]
		if !known {
			match = statusReal(config.ProjectRootFor(workspace)) == want
			if !match && common != "" {
				if other, e := hookGitPath(workspace, "--git-common-dir"); e == nil {
					match = statusReal(other) == statusReal(common)
				}
			}
			sameRepo[workspace] = match
		}
		return match
	}
	for _, n := range names {
		id, ok := strings.CutSuffix(n.Name(), ".json")
		if !ok || !runIDPattern.MatchString(id) {
			continue
		}
		// The head alone passes over an ended run and another repository's
		// run; a grant is only read from the full record (B1405).
		head := state.ReadRecordHead(home, id)
		if head.HasStatus && head.Status == "ended" {
			continue
		}
		if head.HasWorkspace && head.Workspace != "" && !ours(head.Workspace) {
			continue
		}
		record, e := state.ReadRun(home, id)
		if e != nil {
			continue
		}
		workspace, _ := record.Get("workspace").(string)
		if workspace == "" || record.Get("status") == "ended" || !ours(workspace) {
			continue
		}
		grant, e := autopilot.ReadNode(record, now)
		if e != nil {
			return id + " (its grant cannot be read)", nil // fail closed
		}
		if grant.State == "active" {
			return id, nil
		}
	}
	return "", nil
}

// runHookSkips is `hook skips on`: the owner turns proof skips back on after
// fixing the escaped files. Human-only: a terminal confirms (no --yes), and
// an active autopilot grant on a run of this repository refuses it.
func runHookSkips(args []string) int {
	return hookSkipsOn(args, safeStdout, safeStderr)
}

func hookSkipsOn(args []string, stdout, stderr io.Writer) int {
	usage := func(message string) int {
		fmt.Fprintln(stderr, "hook skips: "+message)
		fmt.Fprint(stderr, hookSkipsUsage)
		return 2
	}
	if len(args) == 0 {
		return usage("name the sub-verb: on")
	}
	if cliHelp(args[0]) {
		fmt.Fprint(stdout, hookSkipsUsage)
		return 0
	}
	if args[0] != "on" {
		return usage("unknown sub-verb " + reviewQuote(args[0]))
	}
	for _, arg := range args[1:] {
		switch {
		case cliHelp(arg):
			fmt.Fprint(stdout, hookSkipsUsage)
			return 0
		case arg == "--yes" || arg == "-y" || strings.HasPrefix(arg, "--yes="):
			return usage("there is no --yes: the owner confirms at a terminal; nothing was written")
		case strings.HasPrefix(arg, "-"):
			return usage("unknown flag " + reviewQuote(arg))
		default:
			return usage("unexpected argument " + reviewQuote(arg))
		}
	}
	fail := func(code int, message string) int {
		fmt.Fprintln(stderr, "hook skips on: "+message)
		return code
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(1, err.Error())
	}
	root, err := gitx.RepoTop(cwd)
	if err != nil {
		return fail(2, "not inside a git repository")
	}
	if !humanTTY() {
		return fail(2, "needs the human at a terminal to confirm; nothing was written (there is no --yes)")
	}
	home := os.Getenv("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return fail(1, "HOME is not an absolute path; nothing was written")
	}
	refuseGrant := func() int {
		run, err := hookSkipsGrant(home, root, time.Now())
		if err != nil {
			return fail(1, "the runs cannot be read ("+err.Error()+"); nothing was written")
		}
		if run != "" {
			return fail(1, "refused while an autopilot grant is active on run "+run+"; nothing was written")
		}
		return 0
	}
	if code := refuseGrant(); code != 0 {
		return code
	}
	cfg, _, _ := review.ProofConfig(root, reviewCommitOf("HEAD", root))
	view := stagedLoadProofLedger(root, cfg)
	if view.err != nil {
		return fail(1, "the ledger of project "+session.SlugFor(cfg, config.ProjectRootFor(root))+" cannot be read ("+view.err.Error()+"); repair or restore it; nothing was written")
	}
	rows := []map[string]any{}
	for _, r := range view.raw {
		if row, ok := r.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	ids := map[string]bool{}
	for _, id := range hookProofSkipEscapes(rows) {
		ids[id] = true
	}
	if _, named := hookProofSkipState(root); named != nil {
		for id := range named {
			ids[id] = true
		}
	}
	for _, id := range sortedKeys(ids) {
		if !proofSkipIDOK(id) {
			return fail(1, "escape id "+reviewQuote(id)+" is not one word of printable ASCII; repair the ledger; nothing was written")
		}
	}
	sw := proofSkipRead(root, rows)
	if !sw.any() {
		fmt.Fprintln(stdout, "proof skips are on; nothing was written")
		return 0
	}
	fmt.Fprintln(stdout, sw.notice())
	for _, e := range sw.Escapes {
		severity := e.Severity
		if severity == "" {
			severity = "no severity"
		}
		fmt.Fprintf(stdout, "  escape %s · %s · %s · %s\n", proofSkipText(e.ID), proofSkipText(severity), proofSkipText(e.File), proofSkipText(e.Finding))
	}
	if sw.Reason != "" {
		fmt.Fprintln(stdout, "  "+sw.Reason)
	}
	result, err := humanAsk(fmt.Sprintf("Turn proof skips back on for this repository (%d escape(s))? Fix the escaped files first. Only the owner may say yes.", len(ids)))
	if result == humanask.NoTTY {
		return fail(2, "needs the human at a terminal to confirm; nothing was written (there is no --yes)")
	}
	if err != nil || result != humanask.Confirmed {
		return fail(1, "cancelled; nothing was written")
	}
	if code := refuseGrant(); code != 0 {
		return code
	}
	list := sortedKeys(ids)
	lines := []string{hookProofSkipHeader, "state on"}
	for _, id := range list {
		lines = append(lines, "escape "+id)
	}
	if err = hookProofSkipWrite(root, lines); err != nil {
		return fail(1, err.Error())
	}
	shown := make([]string, len(list))
	for i, id := range list {
		shown[i] = proofSkipText(id)
	}
	fmt.Fprintf(stdout, "proof skips on (%d escape(s) named: %s); a later audit escape turns skips off for its own scope\n", len(list), strings.Join(shown, ", "))
	return 0
}
