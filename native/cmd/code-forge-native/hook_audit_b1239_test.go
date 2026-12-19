package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// B1239: 1 in 10 committed receipts with skipped files gets a full review in
// the background of run start; an escape turns the proven-file skip off.

// b1239Selected is the documented selection: 1 in 10 commit shas, from
// sha256("code-forge-hook-audit-v1\0" + seed + "\0" + sha).
func b1239Selected(seed, sha string) bool {
	sum := sha256.Sum256([]byte("code-forge-hook-audit-v1\x00" + seed + "\x00" + sha))
	return binary.BigEndian.Uint64(sum[:8])%10 == 0
}

// b1239SeedFor is the first seed that selects every sha of want and no sha
// of not.
func b1239SeedFor(t *testing.T, want, not []string) string {
	t.Helper()
	for i := 0; i < 1000000; i++ {
		seed := strconv.Itoa(i)
		ok := true
		for _, sha := range want {
			ok = ok && b1239Selected(seed, sha)
		}
		for _, sha := range not {
			ok = ok && !b1239Selected(seed, sha)
		}
		if ok {
			return seed
		}
	}
	t.Fatal("no seed found")
	return ""
}

func (f b1235Fix) auditDir() string {
	return filepath.Join(f.repo, ".git", "code-forge-hook", "audit")
}

// runStart runs `run start` (then `run end`) and returns how long the
// start took.
func (f *b1235Fix) runStart(t *testing.T, run string) time.Duration {
	t.Helper()
	start := time.Now()
	f.cf(t, "run", "start", "--cwd", ".", "--run", run)
	took := time.Since(start)
	f.cf(t, "run", "end", "--run", run)
	return took
}

// waitAudits waits until every background audit started so far has ended
// (its <sha>.pid has its <sha>.out). It returns the number of audits seen.
func (f b1235Fix) waitAudits(t *testing.T) int {
	t.Helper()
	deadline := time.Now().Add(240 * time.Second)
	for {
		pids, _ := filepath.Glob(filepath.Join(f.auditDir(), "*.pid"))
		finished := 0
		for _, pid := range pids {
			if _, err := os.Stat(strings.TrimSuffix(pid, ".pid") + ".out"); err == nil {
				finished++
			}
		}
		if finished == len(pids) {
			return len(pids)
		}
		if time.Now().After(deadline) {
			t.Fatalf("background audits not finished after 240s: %d of %d", finished, len(pids))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// ledgerEvents are the ledger rows of the test project with this event.
func (f b1235Fix) ledgerEvents(t *testing.T, event string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(f.ledgerPath("rvb553"))
	if err != nil {
		t.Fatal(err)
	}
	rows := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var row map[string]any
		if json.Unmarshal([]byte(line), &row) == nil && row["event"] == event {
			rows = append(rows, row)
		}
	}
	return rows
}

func (f b1235Fix) found(t *testing.T, run string) []b1240Found {
	t.Helper()
	bin := f.cf(t, "autopilot", "binnacle", "--run", run, "--json")
	var doc struct {
		Found []b1240Found `json:"found"`
	}
	if err := json.Unmarshal([]byte(bin), &doc); err != nil {
		t.Fatalf("binnacle: %v\n%s", err, bin)
	}
	return doc.Found
}

// commit commits the index through the installed hook.
func (f b1235Fix) commit(t *testing.T, message string) string {
	t.Helper()
	if code, text := f.git(t, f.repo, "commit", "-qm", message); code != 0 {
		t.Fatalf("hook commit %q = %d\n%s", message, code, text)
	}
	return f.mustGit(t, f.repo, "rev-parse", "HEAD")
}

func TestB1239SelectsOneInTen(t *testing.T) {
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	content := func(i int) string { return fmt.Sprintf("proven file %d\nAUDIT-MARK-%02d\n", i, i) }
	file := func(i int) string { return fmt.Sprintf("src/p%02d.txt", i) }
	rows := []map[string]any{}
	for i := 0; i < 20; i++ {
		rows = append(rows, f.row(t, key, "review.approved", file(i), content(i), nil))
	}
	f.writeLedger(t, "rvb553", rows...)
	f.cf(t, "hook", "install")
	proven := []string{}
	for i := 0; i < 20; i++ {
		f.stage(t, file(i), content(i))
		proven = append(proven, f.commit(t, "proven "+strconv.Itoa(i)))
	}
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("proven commits made %d reviewer calls, want 0", len(calls))
	}
	reviewed := []string{}
	for i := 0; i < 3; i++ {
		f.stage(t, fmt.Sprintf("src/r%d.txt", i), fmt.Sprintf("REVIEWED-MARK-%d\n", i))
		reviewed = append(reviewed, f.commit(t, "reviewed "+strconv.Itoa(i)))
	}
	// Seed: exactly 2 of the 20 proven commits (1 in 10) fall in the
	// selection, and every commit without skips does too (it must still
	// never be audited).
	seed := ""
	var picked []int
	for i := 0; i < 1000000 && seed == ""; i++ {
		s := strconv.Itoa(i)
		picked = nil
		for n, sha := range proven {
			if b1239Selected(s, sha) {
				picked = append(picked, n)
			}
		}
		all := len(picked) == 2
		for _, sha := range reviewed {
			all = all && b1239Selected(s, sha)
		}
		if all {
			seed = s
		}
	}
	if seed == "" {
		t.Fatal("no seed selects 2 proven and all reviewed commits")
	}
	if err := os.Remove(f.calls); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "CODE_FORGE_HOOK_AUDIT_SEED="+seed)
	f.runStart(t, "r-b1239-select-1")
	if n := f.waitAudits(t); n != 2 {
		t.Fatalf("background audits started = %d, want 2", n)
	}
	// A finished job removed its own snapshot: run start has none to delete.
	if snaps, _ := filepath.Glob(filepath.Join(f.auditDir(), "*.snap")); len(snaps) != 0 {
		t.Fatalf("finished audits left snapshots %v", snaps)
	}
	got := []string{}
	for _, call := range f.callPackets(t) {
		for i := 0; i < 20; i++ {
			if strings.Contains(call, fmt.Sprintf("AUDIT-MARK-%02d", i)) {
				got = append(got, file(i))
			}
		}
		if strings.Contains(call, "REVIEWED-MARK-") {
			t.Errorf("a commit without skipped files was audited:\n%s", call)
		}
	}
	sort.Strings(got)
	want := []string{file(picked[0]), file(picked[1])}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("audited files = %v, want exactly %v (seed %s)", got, want, seed)
	}
	f.runStart(t, "r-b1239-select-2")
	passed := map[string]bool{}
	for _, row := range f.ledgerEvents(t, "hook.audit") {
		if row["result"] != "passed" {
			t.Errorf("audit row %v, want result passed", row)
		}
		passed[row["commit"].(string)] = true
	}
	if len(passed) != 2 || !passed[proven[picked[0]]] || !passed[proven[picked[1]]] {
		t.Fatalf("audit ledger rows name %v, want exactly %s and %s", passed, proven[picked[0]], proven[picked[1]])
	}
	// Closed audits leave nothing behind: no output, log, pid or snapshot.
	if left, _ := filepath.Glob(filepath.Join(f.auditDir(), "*")); len(left) != 0 {
		t.Fatalf("audit folder after both audits passed holds %d entries, want 0: %v", len(left), left)
	}
}

const b1239BadContent = "hello\nBAD-B1239\nthree\n"

// b1239Escape commits a bad src/a.txt that holds a valid proof row, has the
// audit select it and find it. extra are more proven files (with their
// proof rows) for later checks. It returns the commit and the escape row.
func b1239Escape(t *testing.T, extra map[string]string) (b1235Fix, string, map[string]any) {
	t.Helper()
	return b1239EscapeWith(t, extra, nil, nil)
}

// b1239EscapeWith is b1239Escape with prepare run before the proof rows are
// signed (a committed setup that changes their review context) and prime
// run after the hook is installed, before the bad commit.
func b1239EscapeWith(t *testing.T, extra map[string]string, prepare, prime func(f b1235Fix)) (b1235Fix, string, map[string]any) {
	t.Helper()
	return b1239EscapeAt(t, "critical", extra, prepare, prime)
}

// b1239EscapeAt is b1239EscapeWith where the reviewer reports the finding
// at severity.
func b1239EscapeAt(t *testing.T, severity string, extra map[string]string, prepare, prime func(f b1235Fix)) (b1235Fix, string, map[string]any) {
	t.Helper()
	f := b1235Setup(t)
	if prepare != nil {
		prepare(f)
	}
	approve := filepath.Join(f.bin, "approved-reviewer")
	// The bad bytes draw a finding at severity (B1381: a critical escape
	// turns every skip off); any other packet is approved.
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nif printf '%s' \"$in\" | grep -q BAD-B1239; then echo findings > '"+filepath.Join(f.bin, "mode")+"'; else echo approve > '"+filepath.Join(f.bin, "mode")+"'; fi\nprintf '%s' \"$in\" | '"+approve+"' | sed 's/\"severity\":\"warning\"/\"severity\":\""+severity+"\"/'\n")
	key := f.key(t, b1235Run)
	rows := []map[string]any{f.row(t, key, "review.approved", "src/a.txt", b1239BadContent, nil)}
	names := []string{}
	for name := range extra {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rows = append(rows, f.row(t, key, "review.approved", name, extra[name], nil))
	}
	f.writeLedger(t, "rvb553", rows...)
	f.cf(t, "hook", "install")
	if prime != nil {
		prime(f)
	}
	primed := len(f.callPackets(t))
	f.stage(t, "src/a.txt", b1239BadContent)
	sha := f.commit(t, "proven but bad")
	if calls := f.newPackets(t, primed); len(calls) != 0 {
		t.Fatalf("the proven commit made %d reviewer calls, want 0 (skip on)", len(calls))
	}
	f.env = append(f.env, "CODE_FORGE_HOOK_AUDIT_SEED="+b1239SeedFor(t, []string{sha}, nil))
	f.runStart(t, "r-b1239-escape-1")
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("background audits = %d, want 1", n)
	}
	f.runStart(t, "r-b1239-escape-2")
	escapes := f.ledgerEvents(t, "hook.audit.escape")
	if len(escapes) != 1 {
		t.Fatalf("hook.audit.escape rows = %d, want 1", len(escapes))
	}
	return f, sha, escapes[0]
}

// stagedCalls stages file and runs review --staged; it returns the reviewer
// calls it made and whether it skipped file as proven (0 or 1).
func (f b1235Fix) stagedCalls(t *testing.T, file, content string) (int, int) {
	t.Helper()
	before := len(f.callPackets(t))
	f.stage(t, file, content)
	skipped := 0
	for _, s := range f.stagedJSON(t) {
		if s.File == file {
			skipped++
		}
	}
	f.mustGit(t, f.repo, "rm", "--cached", "-q", "--", file) // each check stands alone
	return len(f.callPackets(t)) - before, skipped
}

func TestB1239EscapeTurnsSkipOff(t *testing.T) {
	next := "next proven file\nNEXT-B1239\n"
	f, sha, row := b1239Escape(t, map[string]string{"src/c.txt": next})
	if row["commit"] != sha || row["file"] != "src/a.txt" || row["finding"] != "a bug" || row["mac"] == nil {
		t.Fatalf("escape row = %v, want signed, commit %s, file src/a.txt, finding \"a bug\"", row, sha)
	}
	found := f.found(t, "r-b1239-escape-2")
	if len(found) != 1 || !strings.Contains(found[0].Title, sha) || !strings.Contains(found[0].Title, "src/a.txt") || !strings.Contains(found[0].Title, "a bug") {
		t.Fatalf("binnacle found = %+v, want 1 entry naming %s, src/a.txt and \"a bug\"", found, sha)
	}
	data, err := os.ReadFile(filepath.Join(f.repo, ".git", "code-forge-hook", "proof-skip"))
	if err != nil {
		t.Fatalf("proof-skip state: %v", err)
	}
	text := string(data)
	cut := strings.LastIndex(strings.TrimSuffix(text, "\n"), "\n") + 1
	body, macLine := text[:cut], strings.TrimSpace(text[cut:])
	signer, err := os.ReadFile(filepath.Join(f.home, ".code-forge", "store", "hook-receipt.key"))
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, signer)
	m.Write([]byte(body))
	if want := "mac " + hex.EncodeToString(m.Sum(nil)); macLine != want || !strings.Contains(body, "\nstate off\n") || !strings.Contains(body, "\nescape "+row["escape"].(string)+"\n") {
		t.Fatalf("proof-skip state is not a signed off naming escape %v:\n%s", row["escape"], text)
	}
	if calls, skipped := f.stagedCalls(t, "src/c.txt", next); calls != 1 || skipped != 0 {
		t.Fatalf("review --staged of a proven file after the escape: %d reviewer call(s), %d skipped; want 1 and 0", calls, skipped)
	}
}

func TestB1239WarningEscapeOffOnlyForItsFile(t *testing.T) {
	fixed := "hello\nFIXED-B1239\nthree\n"
	next := "next proven file\nNEXT-B1239\n"
	// src/a.txt also holds a proof row for its fixed bytes.
	f, _, row := b1239EscapeAt(t, "warning", map[string]string{"src/a.txt": fixed, "src/c.txt": next}, nil, nil)
	if row["file"] != "src/a.txt" || row["severity"] != "warning" {
		t.Fatalf("escape row = %v, want file src/a.txt at severity warning", row)
	}
	// The escaped file is reviewed again, even at proven bytes (its diff
	// still shows the bad line, so the reviewer now approves everything).
	b460Write(t, filepath.Join(f.bin, "mode"), "approve\n")
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nprintf '%s' \"$in\" | '"+filepath.Join(f.bin, "approved-reviewer")+"'\n")
	if calls, skipped := f.stagedCalls(t, "src/a.txt", fixed); calls != 1 || skipped != 0 {
		t.Fatalf("review --staged of the escaped file: %d reviewer call(s), %d skipped; want 1 and 0", calls, skipped)
	}
	// Another proven file is still skipped.
	if calls, skipped := f.stagedCalls(t, "src/c.txt", next); calls != 0 || skipped != 1 {
		t.Fatalf("review --staged of another proven file after a warning escape: %d reviewer call(s), %d skipped; want 0 and 1", calls, skipped)
	}
}

func TestB1239ForgedStateIgnored(t *testing.T) {
	files := map[string]string{"src/d.txt": "D-B1239\n", "src/e.txt": "E-B1239\n", "src/g.txt": "G-B1239\n"}
	f, _, row := b1239Escape(t, files)
	path := filepath.Join(f.repo, ".git", "code-forge-hook", "proof-skip")
	id := row["escape"].(string)
	// Deleting the signed state does not turn skips back on.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if calls, skipped := f.stagedCalls(t, "src/d.txt", files["src/d.txt"]); calls != 1 || skipped != 0 {
		t.Fatalf("after deleting the state: %d reviewer call(s), %d skipped; want 1 and 0", calls, skipped)
	}
	// A hand-written "on" state with a bad MAC does not either.
	body := "code-forge proof skip v1\nstate on\nescape " + id + "\n"
	b460Write(t, path, body+"mac "+strings.Repeat("0", 64)+"\n")
	if calls, skipped := f.stagedCalls(t, "src/e.txt", files["src/e.txt"]); calls != 1 || skipped != 0 {
		t.Fatalf("after a forged on state: %d reviewer call(s), %d skipped; want 1 and 0", calls, skipped)
	}
	// Boundary: the owner's "on" state, signed with their hook signer, does.
	signer, err := os.ReadFile(filepath.Join(f.home, ".code-forge", "store", "hook-receipt.key"))
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, signer)
	m.Write([]byte(body))
	b460Write(t, path, body+"mac "+hex.EncodeToString(m.Sum(nil))+"\n")
	if calls, skipped := f.stagedCalls(t, "src/g.txt", files["src/g.txt"]); calls != 0 || skipped != 1 {
		t.Fatalf("after the signed on state: %d reviewer call(s), %d skipped; want 0 and 1", calls, skipped)
	}
}

func TestB1239UnavailableStaysPending(t *testing.T) {
	b1239UnavailableStaysPending(t, false)
}

func TestB1239SpeedCheckRunStart(t *testing.T) {
	if os.Getenv("CODE_FORGE_SPEED_CHECK") != "1" {
		t.Skip("audit run-start timing requires a quiet machine; set CODE_FORGE_SPEED_CHECK=1")
	}
	b1239UnavailableStaysPending(t, true)
}

func b1239UnavailableStaysPending(t *testing.T, speed bool) {
	f := b1235Setup(t)
	approve := filepath.Join(f.bin, "approved-reviewer")
	down := filepath.Join(f.dir, "reviewer-down")
	// While down: a slow reviewer that fails (exit 3), as a provider outage.
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nif [ -f '"+down+"' ]; then sleep 4; echo boom >&2; exit 3; fi\nprintf '%s' \"$in\" | '"+approve+"'\n")
	key := f.key(t, b1235Run)
	content := "proven while the reviewer is down\nDOWN-B1239\n"
	f.writeLedger(t, "rvb553", f.row(t, key, "review.approved", "src/p.txt", content, nil))
	f.cf(t, "hook", "install")
	f.stage(t, "src/p.txt", content)
	sha := f.commit(t, "proven")
	f.env = append(f.env, "CODE_FORGE_HOOK_AUDIT_SEED="+b1239SeedFor(t, []string{sha}, nil))
	b460Write(t, down, "down\n")
	results := func() []string {
		out := []string{}
		for _, row := range f.ledgerEvents(t, "hook.audit") {
			if row["commit"] == sha {
				out = append(out, row["result"].(string))
			}
		}
		return out
	}
	took := f.runStart(t, "r-b1239-down-1")
	t.Logf("run start with unavailable audit: %s; speed limit=3s", took)
	if speed && took >= 3*time.Second {
		t.Fatalf("run start took %s with the audit running, want under 3s", took)
	}
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("background audits = %d, want 1", n)
	}
	first := len(f.callPackets(t))
	if first == 0 {
		t.Fatal("the audit made no reviewer call")
	}
	took = f.runStart(t, "r-b1239-down-2")
	t.Logf("second run start with unavailable audit: %s; speed limit=3s", took)
	if speed && took >= 3*time.Second {
		t.Fatalf("second run start took %s, want under 3s", took)
	}
	if got := results(); len(got) != 1 || got[0] != "unavailable" {
		t.Fatalf("audit results after the reviewer was down = %v, want [unavailable]", got)
	}
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("retried audits = %d, want 1", n)
	}
	if again := len(f.callPackets(t)); again <= first {
		t.Fatalf("reviewer calls after the next run start = %d, want more than %d (retried)", again, first)
	}
	if found := f.found(t, "r-b1239-down-2"); len(found) != 0 {
		t.Fatalf("binnacle found = %+v, want 0 (an unavailable audit is no finding)", found)
	}
	// The reviewer is back: the pending audit passes at last.
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	f.runStart(t, "r-b1239-down-3")
	f.waitAudits(t)
	f.runStart(t, "r-b1239-down-4")
	if got := results(); len(got) != 3 || got[0] != "unavailable" || got[1] != "unavailable" || got[2] != "passed" {
		t.Fatalf("audit results = %v, want [unavailable unavailable passed]", got)
	}
}

// b1239OnState is the owner's step of docs/hook.md: a state "on" naming
// the escapes, signed with the user's hook signer.
func b1239OnState(t *testing.T, f b1235Fix, ids ...string) {
	t.Helper()
	body := "code-forge proof skip v1\nstate on\n"
	for _, id := range ids {
		body += "escape " + id + "\n"
	}
	signer, err := os.ReadFile(filepath.Join(f.home, ".code-forge", "store", "hook-receipt.key"))
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, signer)
	m.Write([]byte(body))
	b460Write(t, filepath.Join(f.repo, ".git", "code-forge-hook", "proof-skip"), body+"mac "+hex.EncodeToString(m.Sum(nil))+"\n")
}

// newPackets are the reviewer packets after the first before.
func (f b1235Fix) newPackets(t *testing.T, before int) []string {
	t.Helper()
	return f.callPackets(t)[before:]
}

func TestB1239EscapeTurnsAllSkipsOff(t *testing.T) {
	const cached = "cached before the escape\nCACHED-B1239\n"
	prepare := func(f b1235Fix) {
		// out/ref.txt is generated from in.txt (B1236); in.txt changed
		// without regenerating, so a staged "BETA" is generator-equal.
		cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
		if err != nil {
			t.Fatal(err)
		}
		b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"  auto_resolve:\n    generated:\n"+b1236RefByGen)
		b460Write(t, filepath.Join(f.repo, "gen.sh"), "mkdir -p out\ntr a-z A-Z < in.txt > out/ref.txt\n")
		b460Write(t, filepath.Join(f.repo, "in.txt"), "beta\n")
		b460Write(t, filepath.Join(f.repo, "out", "ref.txt"), "ALPHA\n")
		f.mustGit(t, f.repo, "add", ".code-forge.yml", "gen.sh", "in.txt", "out/ref.txt")
		f.mustGit(t, f.repo, "commit", "-qm", "generated fixture")
	}
	prime := func(f b1235Fix) {
		// Before the escape the generator-equal file is skipped.
		before := len(f.callPackets(t))
		f.stage(t, "out/ref.txt", "BETA\n")
		f.stagedJSON(t)
		if got := f.newPackets(t, before); len(got) != 0 {
			t.Fatalf("generator-equal file before the escape: %d reviewer call(s), want 0", len(got))
		}
		f.mustGit(t, f.repo, "reset", "-q", "HEAD", "--", "out/ref.txt")
		// A per-file pass of src/cached.txt is cached; then it is unstaged.
		f.stage(t, "src/cached.txt", cached)
		f.stagedJSON(t)
		f.mustGit(t, f.repo, "rm", "--cached", "-q", "--", "src/cached.txt")
	}
	f, _, row := b1239EscapeWith(t, nil, prepare, prime)
	// The cached file is reviewed again.
	before := len(f.callPackets(t))
	f.stage(t, "src/cached.txt", cached)
	f.stagedJSON(t)
	if got := f.newPackets(t, before); len(got) != 1 || !strings.Contains(got[0], "CACHED-B1239") {
		t.Fatalf("cached file after the escape: %d reviewer call(s), want 1 holding CACHED-B1239", len(got))
	}
	f.mustGit(t, f.repo, "rm", "--cached", "-q", "--", "src/cached.txt")
	// The generator-equal file is reviewed too.
	before = len(f.callPackets(t))
	f.stage(t, "out/ref.txt", "BETA\n")
	f.stagedJSON(t)
	if got := f.newPackets(t, before); len(got) != 1 || !strings.Contains(got[0], "out/ref.txt") {
		t.Fatalf("generator-equal file after the escape: %d reviewer call(s), want 1 naming out/ref.txt", len(got))
	}
	// Boundary: after the owner's signed "on", both skips work again.
	b1239OnState(t, f, row["escape"].(string))
	before = len(f.callPackets(t))
	f.stage(t, "src/cached.txt", cached)
	f.stagedJSON(t)
	if got := f.newPackets(t, before); len(got) != 0 {
		t.Fatalf("cached and generator-equal files after the signed on state: %d reviewer call(s), want 0", len(got))
	}
}

func TestB1239AuditCopyStaysInSnapshot(t *testing.T) {
	f := b1235Setup(t)
	outside := filepath.Join(f.dir, "outside")
	if err := os.MkdirAll(outside, 0700); err != nil {
		t.Fatal(err)
	}
	// rules/team.md is a context file that HEAD does not track: the audit
	// copies the main tree's copy into its snapshot. The audited tree holds
	// "rules" as a symlink to a folder outside the repository.
	cfg, err := os.ReadFile(filepath.Join(f.repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), string(cfg)+"context:\n  rules:\n    - rules/team.md\n")
	b460Write(t, filepath.Join(f.dir, "link-target"), outside)
	oid := f.mustGit(t, f.repo, "hash-object", "-w", filepath.Join(f.dir, "link-target"))
	f.mustGit(t, f.repo, "add", ".code-forge.yml")
	f.mustGit(t, f.repo, "update-index", "--add", "--cacheinfo", "120000,"+oid+",rules")
	f.mustGit(t, f.repo, "commit", "-qm", "context rules, rules is a symlink")
	b460Write(t, filepath.Join(f.repo, "rules", "team.md"), "TEAM-RULES-B1239\n")
	content := "proven next to a symlinked rules folder\nLINK-B1239\n"
	key := f.key(t, b1235Run)
	f.writeLedger(t, "rvb553", f.row(t, key, "review.approved", "src/p.txt", content, nil))
	f.cf(t, "hook", "install")
	f.stage(t, "src/p.txt", content)
	sha := f.commit(t, "proven")
	f.env = append(f.env, "CODE_FORGE_HOOK_AUDIT_SEED="+b1239SeedFor(t, []string{sha}, nil))
	f.runStart(t, "r-b1239-link-1")
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("background audits = %d, want 1", n)
	}
	if left, _ := filepath.Glob(filepath.Join(outside, "*")); len(left) != 0 {
		t.Fatalf("the audit wrote %d file(s) outside its snapshot: %v", len(left), left)
	}
	errText, _ := os.ReadFile(filepath.Join(f.auditDir(), sha+".out.err"))
	f.runStart(t, "r-b1239-link-2")
	// The snapshot's rules lead outside, so the review refuses (B1221): the
	// audit stays pending, never passed.
	results := []string{}
	for _, row := range f.ledgerEvents(t, "hook.audit") {
		results = append(results, row["result"].(string))
	}
	if len(results) != 1 || results[0] != "unavailable" {
		t.Fatalf("audit results = %v, want [unavailable]\naudit stderr:\n%s", results, errText)
	}
	t.Logf("audit stderr: %s", errText)
	// The pending audit was started again: let it end, and check again.
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("retried audits = %d, want 1", n)
	}
	if left, _ := filepath.Glob(filepath.Join(outside, "*")); len(left) != 0 {
		t.Fatalf("the retried audit wrote %d file(s) outside its snapshot: %v", len(left), left)
	}
}

func TestB1239TestsAuditOnlyWithSeed(t *testing.T) {
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	file := func(i int) string { return fmt.Sprintf("src/g%03d.txt", i) }
	content := func(i int) string { return fmt.Sprintf("proven %d\nGUARD-B1239\n", i) }
	const most = 100 // 0.9^100: a selected commit is all but certain
	rows := []map[string]any{}
	for i := 0; i < most; i++ {
		rows = append(rows, f.row(t, key, "review.approved", file(i), content(i), nil))
	}
	f.writeLedger(t, "rvb553", rows...)
	f.cf(t, "hook", "install")
	// Commit proven files until one falls in the selection of the empty
	// seed: with no seed set, a test binary still never audits it.
	selected := ""
	for i := 0; i < most && selected == ""; i++ {
		f.stage(t, file(i), content(i))
		if sha := f.commit(t, "proven "+strconv.Itoa(i)); b1239Selected("", sha) {
			selected = sha
		}
	}
	if selected == "" {
		t.Fatal("no commit fell in the selection")
	}
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("proven commits made %d reviewer calls, want 0 (every file skipped)", len(calls))
	}
	f.runStart(t, "r-b1239-guard-1")
	if left, _ := filepath.Glob(filepath.Join(f.auditDir(), "*")); len(left) != 0 {
		t.Fatalf("a test without the seed queued %d audit entries: %v", len(left), left)
	}
	if rows := f.ledgerEvents(t, "hook.audit"); len(rows) != 0 {
		t.Fatalf("a test without the seed wrote audit rows %v", rows)
	}
}

func TestB1239RetryReviewsOnlyUnjudged(t *testing.T) {
	f := b1235Setup(t)
	approve := filepath.Join(f.bin, "approved-reviewer")
	down := filepath.Join(f.dir, "reviewer-down")
	// While down, only the review of src/q.txt fails; src/p.txt is approved.
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\nprintf '===CALL===\\n%s\\n' \"$in\" >> '"+f.calls+"'\nif [ -f '"+down+"' ]; then case \"$in\" in *FLAKY-B1239*) echo boom >&2; exit 3 ;; esac; fi\nprintf '%s' \"$in\" | '"+approve+"'\n")
	key := f.key(t, b1235Run)
	steady, flaky := "proven and approved\nSTEADY-B1239\n", "proven, its review fails\nFLAKY-B1239\n"
	f.writeLedger(t, "rvb553", f.row(t, key, "review.approved", "src/p.txt", steady, nil), f.row(t, key, "review.approved", "src/q.txt", flaky, nil))
	f.cf(t, "hook", "install")
	f.stage(t, "src/p.txt", steady)
	f.stage(t, "src/q.txt", flaky)
	sha := f.commit(t, "proven pair")
	if calls := f.callPackets(t); len(calls) != 0 {
		t.Fatalf("the proven commit made %d reviewer calls, want 0", len(calls))
	}
	f.env = append(f.env, "CODE_FORGE_HOOK_AUDIT_SEED="+b1239SeedFor(t, []string{sha}, nil))
	b460Write(t, down, "down\n")
	f.runStart(t, "r-b1239-retry-1")
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("background audits = %d, want 1", n)
	}
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	f.runStart(t, "r-b1239-retry-2")
	if n := f.waitAudits(t); n != 1 {
		t.Fatalf("retried audits = %d, want 1", n)
	}
	f.runStart(t, "r-b1239-retry-3")
	results := []string{}
	for _, row := range f.ledgerEvents(t, "hook.audit") {
		results = append(results, row["result"].(string))
	}
	if len(results) != 2 || results[0] != "unavailable" || results[1] != "passed" {
		t.Fatalf("audit results = %v, want [unavailable passed]", results)
	}
	count := func(mark string) int {
		n := 0
		for _, call := range f.callPackets(t) {
			if strings.Contains(call, mark) {
				n++
			}
		}
		return n
	}
	if n := count("STEADY-B1239"); n != 1 {
		t.Fatalf("the approved file was reviewed %d times, want 1 (the retry reviews only the unjudged file)", n)
	}
	if n := count("FLAKY-B1239"); n < 2 {
		t.Fatalf("the unjudged file was reviewed %d times, want at least 2", n)
	}
}
