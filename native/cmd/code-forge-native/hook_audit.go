package main

// B1239: the 1-in-10 audit of skipped commits. A signed pre-commit receipt
// (B1240) names how each file passed. A receipt that holds at least one
// skipped file (proven, cache, generated) is selected for audit in 1 of 10
// commits, chosen from the commit sha. The `run start` audit queues a
// selected commit in <git common dir>/code-forge-hook/audit/<sha>.json and
// starts a full `review --base <parent> --files <skipped files>` of a
// snapshot of that commit in the background (no cache, no proof skip, no
// generator skip: the plain review has none of them). The next `run start`
// reads the result: a pass closes the item, a reviewer that was down or
// timed out leaves it pending and starts it again (never a pass), and a
// finding is an escape. An escape writes the signed proof-skip state
// "off" (<git common dir>/code-forge-hook/proof-skip, signed with the user's
// hook signer), a signed hook.audit.escape ledger row and a binnacle entry
// naming commit, file and finding. From then on review --staged sends every
// file to the reviewer until the owner writes a signed "on" state naming
// every escape (docs/hook.md, Skip audit). Deleting the state or writing it
// by hand does not turn skips back on: the ledger rows keep them off.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/procguard"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
)

const (
	hookAuditRate       = 10 // 1 in hookAuditRate commits with skipped files
	hookAuditMaxJobs    = 4  // background audits running at once
	hookAuditMaxSeconds = 120
	// hookAuditStale: a job whose pid file is older than this is no longer
	// trusted as running (its pid may be reused after a reboot): the review
	// is bounded by hookAuditMaxSeconds, so it is counted unavailable.
	hookAuditStale = 10 * time.Minute
	// hookAuditSeedEnv is a test seam: it shifts which commits are selected,
	// never the rate. It is not a user setting.
	hookAuditSeedEnv    = "CODE_FORGE_HOOK_AUDIT_SEED"
	hookProofSkipHeader = "code-forge proof skip v1"
	hookAuditEscapeRow  = "hook.audit.escape"
)

// hookAuditSelected is true for 1 in 10 commit shas, deterministically.
// Under the test guard a commit is audited only when the test sets the seed:
// a test about something else never gets a background audit by chance.
func hookAuditSelected(sha string) bool {
	seed, set := os.LookupEnv(hookAuditSeedEnv)
	if !set && procguard.Guarded() {
		return false
	}
	sum := sha256.Sum256([]byte("code-forge-hook-audit-v1\x00" + seed + "\x00" + sha))
	return binary.BigEndian.Uint64(sum[:8])%hookAuditRate == 0
}

// hookAuditReceipt reads the signed receipt of the commit of parent with
// tree: ok only when its MAC verifies with the user's hook signer (as
// hookReceiptValid), and the files it names as skipped (proven, cache,
// generated) whose bytes a reviewer can read.
func hookAuditReceipt(root, parent, tree string) ([]string, bool) {
	path, err := hookReceiptPath(root, parent, tree)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	body, ok := hookSignedBody(string(data))
	if !ok {
		return nil, false
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(lines) < 3 || lines[0] != hookReceiptHeader || lines[1] != "parent "+parent || lines[2] != "tree "+tree {
		return nil, false
	}
	skipped := []string{}
	for _, line := range lines[3:] {
		rest, ok := strings.CutPrefix(line, "file ")
		if !ok {
			continue
		}
		quoted, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return nil, false
		}
		file, err := strconv.Unquote(quoted)
		if err != nil {
			return nil, false
		}
		sum, how, ok := strings.Cut(strings.TrimPrefix(rest[len(quoted):], " sha256="), " via=")
		if !ok || sum == "deleted" || strings.HasPrefix(sum, "mode:") {
			continue // nothing a reviewer can read
		}
		if how != "reviewed" && how != "config" {
			skipped = append(skipped, file)
		}
	}
	return skipped, true
}

// hookSignedBody is the text above the last line "mac <hex>" when that MAC
// verifies with the user's hook signer. Fail closed.
func hookSignedBody(text string) (string, bool) {
	cut := strings.LastIndex(strings.TrimSuffix(text, "\n"), "\n")
	if cut < 0 || !strings.HasSuffix(text, "\n") {
		return "", false
	}
	body, last := text[:cut+1], strings.TrimSuffix(text[cut+1:], "\n")
	mac, ok := strings.CutPrefix(last, "mac ")
	if !ok {
		return "", false
	}
	key, err := hookReceiptKey(false)
	if err != nil {
		return "", false
	}
	want, err := hex.DecodeString(mac)
	got, _ := hex.DecodeString(hookReceiptMAC(body, key))
	if err != nil || !hmac.Equal(want, got) {
		return "", false
	}
	return body, true
}

// hookAuditItem is one selected commit waiting for its audit.
type hookAuditItem struct {
	Commit   string   `json:"commit"`
	Parent   string   `json:"parent"`
	Tree     string   `json:"tree"`
	Files    []string `json:"files"`
	Attempts int      `json:"attempts"`
}

func hookAuditQueueDir(dir string) string { return filepath.Join(dir, "audit") }

// hookAuditQueue selects the commit for audit when its receipt holds skipped
// files and the sha falls in the 1 in 10; a queued commit stays as it is.
func hookAuditQueue(dir, sha, parent, tree string, skipped []string) error {
	if len(skipped) == 0 || parent == "" || !hookAuditSelected(sha) {
		return nil
	}
	queue := hookAuditQueueDir(dir)
	path := filepath.Join(queue, sha+".json")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(queue, 0700); err != nil {
		return err
	}
	return hookAuditSave(path, hookAuditItem{Commit: sha, Parent: parent, Tree: tree, Files: skipped})
}

func hookAuditSave(path string, item hookAuditItem) error {
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, append(data, '\n'), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// hookAuditEscape is one finding of an audit: the skip let it through.
type hookAuditEscape struct {
	ID, Commit, File, Finding, Severity string
}

// hookAuditOutcome reads a finished audit review's --json output: "passed"
// only when every file was approved, "escape" with the findings, else
// "unavailable" (reviewer down, timeout, no output): never a pass. pending
// lists the audited files that got neither an approval nor a finding: they
// stay queued, also next to an escape.
func hookAuditOutcome(item hookAuditItem, out []byte) (outcome string, escapes []hookAuditEscape, pending []string) {
	var doc struct {
		OK    bool `json:"ok"`
		Files []struct {
			File     string           `json:"file"`
			Result   string           `json:"result"`
			Findings []map[string]any `json:"findings"`
		} `json:"files"`
	}
	parsed := false
	lines := strings.Split(string(out), "\n")
	for i := len(lines) - 1; i >= 0 && !parsed; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, "{") {
			parsed = json.Unmarshal([]byte(line), &doc) == nil
		}
	}
	if !parsed {
		return "unavailable", nil, item.Files
	}
	judged := map[string]bool{}
	for _, f := range doc.Files {
		if f.Result == "approved" || (f.Result == "findings" && len(f.Findings) > 0) {
			judged[f.File] = true
		}
		if f.Result != "findings" {
			continue
		}
		for _, finding := range f.Findings {
			claim, _ := finding["claim"].(string)
			severity, _ := finding["severity"].(string)
			id, _ := finding["id"].(string)
			escapes = append(escapes, hookAuditEscape{
				ID:     config.Hash([]string{"hook-audit-escape", item.Commit, f.File, id, claim})[:16],
				Commit: item.Commit, File: f.File, Finding: claim, Severity: severity,
			})
		}
	}
	for _, file := range item.Files {
		if !judged[file] {
			pending = append(pending, file)
		}
	}
	if len(escapes) > 0 {
		return "escape", escapes, pending
	}
	if len(pending) > 0 {
		return "unavailable", nil, pending // the approved files are not reviewed again
	}
	if !doc.OK {
		return "unavailable", nil, item.Files
	}
	return "passed", nil, nil
}

// hookAuditAlive is true while the audit job of pidFile still runs.
func hookAuditAlive(pidFile string) bool {
	if st, err := os.Stat(pidFile); err != nil || time.Since(st.ModTime()) > hookAuditStale {
		return false
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 {
		return false
	}
	err = syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// hookAuditRun reads the finished background audits, records them, and
// starts the pending ones. It never waits for a review: run start stays fast.
// It holds its own lock (<common>/code-forge-hook/audit-run.lock) for the
// whole pass, so two run starts never read, launch or close the same queue
// item at once (run start also calls it under audit.lock). A background job
// holds no lock; it only writes its own <sha>.snap and <sha>.out* files.
func hookAuditRun(home, runID, root, dir string, o *runOut) error {
	if paths, err := filepath.Glob(filepath.Join(hookAuditQueueDir(dir), "*.json")); err != nil || len(paths) == 0 {
		return err
	}
	return filelock.WithLock(filepath.Join(dir, "audit-run.lock"), func() error {
		return hookAuditRunLocked(home, runID, root, dir, o)
	}, filelock.Options{})
}

func hookAuditRunLocked(home, runID, root, dir string, o *runOut) error {
	queue := hookAuditQueueDir(dir)
	paths, err := filepath.Glob(filepath.Join(queue, "*.json"))
	if err != nil || len(paths) == 0 {
		return err
	}
	sort.Strings(paths)
	type record struct {
		item    hookAuditItem
		outcome string
		pending []string // files to review again: the item stays queued
	}
	done := []record{}
	escapes := []hookAuditEscape{}
	idle := []hookAuditItem{}
	running := 0
	for _, path := range paths {
		data, e := os.ReadFile(path)
		if os.IsNotExist(e) {
			continue // closed meanwhile
		}
		if e != nil {
			return e
		}
		var item hookAuditItem
		if e = json.Unmarshal(data, &item); e != nil || item.Commit == "" {
			o.err("run start: skip audit item " + filepath.Base(path) + " is unreadable; it stays pending\n")
			continue
		}
		base := filepath.Join(queue, item.Commit)
		out, outErr := os.ReadFile(base + ".out")
		_, pidErr := os.Stat(base + ".pid")
		switch {
		case outErr == nil:
			outcome, found, pending := hookAuditOutcome(item, out)
			done = append(done, record{item, outcome, pending})
			escapes = append(escapes, found...)
		case pidErr == nil && hookAuditAlive(base+".pid"):
			running++
			continue
		case pidErr == nil:
			done = append(done, record{item, "unavailable", item.Files}) // the job died or went stale without a result
		default:
			idle = append(idle, item)
			continue
		}
	}
	if len(escapes) > 0 {
		// The switch first: an escape turns skips off before anything else.
		if err = hookProofSkipOff(root, home, escapes); err != nil {
			return err
		}
	}
	if len(done) > 0 {
		err = state.WithRunLock(home, runID, func() error {
			rec, e := state.ReadRun(home, runID)
			if e != nil {
				return e
			}
			found, _ := rec.Get("found").([]any)
			for _, x := range escapes {
				title := "Skip audit escape: commit " + x.Commit + " file " + x.File + ": " + x.Finding + " (proven-file skip is off)"
				entry := ledger.Object{{Key: "finding", Value: fmt.Sprintf("F%d", len(found)+1)}, {Key: "fingerprint", Value: config.Hash([]string{"hook-audit-escape", x.ID})}, {Key: "source", Value: "gate"}, {Key: "title", Value: title}, {Key: "evidence", Value: x.Commit}, {Key: "severity", Value: x.Severity}, {Key: "state", Value: apfStateOwner}, {Key: "reason", Value: "Fix " + x.File + ", then the owner runs " + hookSkipsNext + " at a terminal (docs/hook.md, Skip audit); escape " + x.ID}, {Key: "seen", Value: float64(1)}, {Key: "found_at", Value: autopilotStamp(time.Now())}}
				found = append(found, entry)
				if _, e = state.WriteSigned(home, runID, ledger.Object{{Key: "event", Value: hookAuditEscapeRow}, {Key: "escape", Value: x.ID}, {Key: "commit", Value: x.Commit}, {Key: "file", Value: x.File}, {Key: "finding", Value: x.Finding}, {Key: "severity", Value: x.Severity}}); e != nil {
					return e
				}
			}
			for _, d := range done {
				row := ledger.Object{{Key: "event", Value: "hook.audit"}, {Key: "commit", Value: d.item.Commit}, {Key: "result", Value: d.outcome}, {Key: "files", Value: len(d.item.Files)}, {Key: "attempt", Value: d.item.Attempts + 1}}
				if _, e = state.WriteSigned(home, runID, row); e != nil {
					return e
				}
			}
			if len(escapes) > 0 {
				rec.Set("found", found)
				return state.SaveRun(home, rec)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(escapes) > 0 {
			if _, _, err = bnRefresh(home, runID, time.Now()); err != nil {
				return err
			}
			o.out(fmt.Sprintf("hook audit: %d skip audit finding(s) listed in the binnacle; proven-file skips are off\n", len(escapes)))
		}
	}
	for _, d := range done {
		base := filepath.Join(queue, d.item.Commit)
		for _, suffix := range []string{".out", ".out.err", ".out.tmp", ".pid"} {
			_ = os.Remove(base + suffix)
		}
		// A finished job removed its own snapshot; a dead one's is moved
		// aside here (cheap) and the next background job deletes it.
		if _, e := os.Lstat(base + ".snap"); e == nil {
			trash := filepath.Join(queue, "trash")
			if os.MkdirAll(trash, 0700) != nil || os.Rename(base+".snap", filepath.Join(trash, d.item.Commit+"."+strconv.FormatInt(time.Now().UnixNano(), 10))) != nil {
				_ = os.RemoveAll(base + ".snap")
			}
		}
		if len(d.pending) > 0 {
			// Reviewer down, timeout, or files the review did not judge next
			// to an escape: pending, never passed, retried now.
			d.item.Attempts++
			d.item.Files = d.pending
			if err = hookAuditSave(base+".json", d.item); err != nil {
				return err
			}
			idle = append(idle, d.item)
			continue
		}
		if err = os.Remove(base + ".json"); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	started := 0
	for _, item := range idle {
		if running+started >= hookAuditMaxJobs {
			break
		}
		if e := hookAuditStart(root, queue, item); e != nil {
			o.err("run start: skip audit of " + item.Commit + " not started (" + e.Error() + "); it stays pending\n")
			continue
		}
		started++
	}
	if started > 0 {
		o.out(fmt.Sprintf("hook audit: %d skipped commit(s) under full review in the background\n", started))
	}
	return nil
}

// hookAuditStart starts the full review of a commit's skipped files on a
// snapshot of that commit (HEAD at its parent, the commit's tree checked
// out, the parent's config and context, as review --staged judged it), in
// its own session, its output in <sha>.out once it ends. run start only
// writes the config and context files (<sha>.snap/ctx); the clone and
// checkout, which grow with the repository, run in the background job.
func hookAuditStart(root, queue string, item hookAuditItem) error {
	base := filepath.Join(queue, item.Commit)
	snap := base + ".snap"
	if err := os.RemoveAll(snap); err != nil {
		return err
	}
	ctx := filepath.Join(snap, "ctx")
	if err := os.MkdirAll(ctx, 0700); err != nil {
		return err
	}
	cfg, _, err := stagedConfig(root, item.Parent, item.Tree)
	if err != nil {
		return err
	}
	if err = stagedCopyContext(root, ctx, item.Parent, cfg); err != nil {
		return err
	}
	// B1380: readable git-ignored files ride in ctx and stay ignored in the snapshot.
	readable, err := stagedCopyReadableIgnored(root, ctx, cfg)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(snap, "exclude"), []byte(readable), 0600); err != nil {
		return err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(snap, "config.json"), data, 0600); err != nil {
		return err
	}
	self, err := rvfSelf()
	if err != nil {
		return err
	}
	// The job: build the snapshot, run the review, then publish its output.
	// A context file never replaces a file of the commit's tree and never
	// goes through a symlink or a non-directory the commit checked out, so
	// nothing is written outside the snapshot (the rules of stagedCopyContext).
	// A failed snapshot leaves an output with no JSON: unavailable, retried.
	// The job deletes its snapshot before it publishes, and the snapshots of
	// dead jobs that run start moved to trash/, so run start never waits on
	// a checkout's deletion.
	script := `exec 2> "$CODE_FORGE_HOOK_AUDIT_OUT.err"
snap="$CODE_FORGE_HOOK_AUDIT_SNAP"; repo="$snap/repo"
rm -rf -- trash/* 2>/dev/null
if git clone --shared --no-checkout --quiet -- "$CODE_FORGE_HOOK_AUDIT_ROOT" "$repo" &&
	git -C "$repo" checkout --quiet --detach "$CODE_FORGE_HOOK_AUDIT_PARENT" &&
	git -C "$repo" read-tree --reset -u "$CODE_FORGE_HOOK_AUDIT_TREE" &&
	rm -rf -- "$repo/.code-forge" "$repo/` + config.Filename + `" &&
	printf '.code-forge/\n' > "$repo/.git/info/exclude" &&
	cat -- "$snap/exclude" >> "$repo/.git/info/exclude" &&
	(cd "$snap/ctx" && find . -type f) | while IFS= read -r f; do
		f=${f#./}; p=$repo; ok=1; set -f; oldifs=$IFS; IFS=/
		for part in $(dirname -- "$f"); do
			[ "$part" = . ] && continue
			p="$p/$part"
			if [ -L "$p" ]; then ok=0; break; fi
			if [ -e "$p" ]; then [ -d "$p" ] || { ok=0; break; }; else mkdir -- "$p" || exit 1; fi
		done
		IFS=$oldifs; set +f
		[ "$ok" = 1 ] || continue
		[ -e "$repo/$f" ] || [ -L "$repo/$f" ] || cp -- "$snap/ctx/$f" "$repo/$f" || exit 1
	done &&
	cp -- "$snap/config.json" "$repo/` + config.Filename + `" && cd "$repo"; then
	"$0" "$@" > "$CODE_FORGE_HOOK_AUDIT_OUT.tmp"
else
	: > "$CODE_FORGE_HOOK_AUDIT_OUT.tmp"
fi
cd / && rm -rf -- "$snap"
mv -- "$CODE_FORGE_HOOK_AUDIT_OUT.tmp" "$CODE_FORGE_HOOK_AUDIT_OUT"`
	args := []string{"-c", script,
		self, "review", "--base", item.Parent, "--json", "--max", strconv.Itoa(hookAuditMaxSeconds), "--run", drunNewRunID(), "--files"}
	cmd := exec.Command("/bin/sh", append(args, item.Files...)...)
	cmd.Dir = queue
	env := []string{"CODE_FORGE_BACKGROUND_REVIEW=1", "CODE_FORGE_HOOK_AUDIT_OUT=" + base + ".out", "CODE_FORGE_HOOK_AUDIT_SNAP=" + snap, "CODE_FORGE_HOOK_AUDIT_ROOT=" + root, "CODE_FORGE_HOOK_AUDIT_PARENT=" + item.Parent, "CODE_FORGE_HOOK_AUDIT_TREE=" + item.Tree}
	for _, kv := range gitx.ChildEnv() {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "CODE_FORGE_BACKGROUND_REVIEW", "CODE_FORGE_RUN_ID", "CODE_FORGE_OWNER_PID", "CODE_FORGE_OWNER_START_TIME", "CODE_FORGE_HOOK_AUDIT_OUT", "CODE_FORGE_HOOK_AUDIT_SNAP", "CODE_FORGE_HOOK_AUDIT_ROOT", "CODE_FORGE_HOOK_AUDIT_PARENT", "CODE_FORGE_HOOK_AUDIT_TREE":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = procguard.LaunchEnv(env)                   // a detached job its launcher owns, like the run worker
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // outlives run start
	if err = cmd.Start(); err != nil {
		return err
	}
	err = os.WriteFile(base+".pid", []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0600)
	_ = cmd.Process.Release()
	return err
}

// hookProofSkipPath is the signed proof-skip state of the repository.
func hookProofSkipPath(root string) (string, error) {
	dir, err := hookAuditDir(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proof-skip"), nil
}

// hookProofSkipOff writes the signed state "off" naming every escape: the
// new ones and those already in the project's ledger, so the owner's "on"
// state can name them all. B1381: the escapes the owner cleared (named by a
// valid signed "on" state, or by its signed "cleared" lines) stay cleared
// as signed "cleared <id>" lines, so a later escape turns skips off only
// for its own scope. A new escape is never cleared.
func hookProofSkipOff(root, home string, escapes []hookAuditEscape) error {
	ids := map[string]bool{}
	for _, x := range escapes {
		ids[x.ID] = true
	}
	cleared := hookProofSkipCleared(root)
	for _, x := range escapes {
		delete(cleared, x.ID)
	}
	// An id the old off state names keeps its place even with no ledger
	// row (that keeps every skip off until the owner clears it).
	if state, named := hookProofSkipState(root); state == "off" {
		for id := range named {
			if !cleared[id] {
				ids[id] = true
			}
		}
	}
	if cfg, _, err := review.ProofConfig(root, reviewCommitOf("HEAD", root)); err == nil {
		for _, id := range hookProofSkipLedgerIDs(home, root, cfg) {
			ids[id] = true
		}
	}
	lines := []string{hookProofSkipHeader, "state off"}
	for _, id := range sortedKeys(ids) {
		lines = append(lines, "escape "+id)
	}
	for _, id := range sortedKeys(cleared) {
		lines = append(lines, "cleared "+id)
	}
	for _, x := range escapes {
		lines = append(lines, "found escape="+x.ID+" commit="+x.Commit+" file="+strconv.Quote(x.File)+" finding="+strconv.Quote(x.Finding))
	}
	return hookProofSkipWrite(root, lines)
}

func sortedKeys(set map[string]bool) []string {
	list := make([]string, 0, len(set))
	for k := range set {
		list = append(list, k)
	}
	sort.Strings(list)
	return list
}

// hookProofSkipLedgerIDs are the escape ids of the project's ledger rows.
func hookProofSkipLedgerIDs(home, root string, cfg map[string]any) []string {
	slug := session.SlugFor(cfg, config.ProjectRootFor(root))
	raw, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), slug)
	if err != nil {
		return nil
	}
	rows := []map[string]any{}
	for _, r := range raw {
		if row, ok := r.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return hookProofSkipEscapes(rows)
}

// hookProofSkipEscapes are the escape ids in ledger rows. Signed or not, an
// escape row can only keep skips off.
func hookProofSkipEscapes(rows []map[string]any) []string {
	ids := []string{}
	for _, r := range rows {
		if r["event"] != hookAuditEscapeRow {
			continue
		}
		if id, ok := r["escape"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// hookProofSkipWrite signs the state lines with the user's hook signer.
func hookProofSkipWrite(root string, lines []string) error {
	key, err := hookReceiptKey(true)
	if err != nil {
		return err
	}
	path, err := hookProofSkipPath(root)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	body := strings.Join(lines, "\n") + "\n"
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, []byte(body+"mac "+hookReceiptMAC(body, key)+"\n"), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// hookProofSkipLines are the lines of the signed state; nil when it is
// absent or does not verify.
func hookProofSkipLines(root string) []string {
	path, err := hookProofSkipPath(root)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	body, ok := hookSignedBody(string(data))
	if !ok {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(lines) < 2 || lines[0] != hookProofSkipHeader {
		return nil
	}
	return lines
}

// hookProofSkipCleared are the escape ids the owner cleared: those a valid
// signed "on" state names and the signed "cleared" lines of either state.
// An absent or forged state clears nothing.
func hookProofSkipCleared(root string) map[string]bool {
	cleared := map[string]bool{}
	lines := hookProofSkipLines(root)
	if lines == nil {
		return cleared
	}
	on := lines[1] == "state on"
	for _, line := range lines[2:] {
		if id, ok := strings.CutPrefix(line, "cleared "); ok {
			cleared[strings.TrimSpace(id)] = true
		} else if id, ok := strings.CutPrefix(line, "escape "); ok && on {
			cleared[strings.TrimSpace(id)] = true
		}
	}
	return cleared
}

// hookProofSkipState reads the signed state: "off", "on" with the escape ids
// it names, or "" when it is absent or does not verify.
func hookProofSkipState(root string) (string, map[string]bool) {
	lines := hookProofSkipLines(root)
	if lines == nil {
		return "", nil
	}
	named := map[string]bool{}
	for _, line := range lines[2:] {
		if id, ok := strings.CutPrefix(line, "escape "); ok {
			named[strings.TrimSpace(id)] = true
		}
	}
	switch lines[1] {
	case "state off":
		return "off", named
	case "state on":
		return "on", named
	}
	return "", nil
}
