package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/review"
)

// B1381: one skip-audit escape no longer turns off every staged skip. A
// warning or nit escape turns skips off for its own file; a critical,
// empty or unknown severity, a named escape with no ledger row, a bad or
// hand-written state and an unreadable ledger fail closed (all off).

const (
	b1381A = "hello\nPROVEN-A-B1381\nthree\n"
	b1381B = "one\nPROVEN-B-B1381\n"
	b1381C = "UNPROVEN-C-B1381\n"
)

// b1381Escape is a hook.audit.escape ledger row (unsigned rows count too:
// they can only keep skips off).
func b1381Escape(id, file, severity string) map[string]any {
	return map[string]any{"event": "hook.audit.escape", "escape": id, "commit": "0123456789abcdef0123456789abcdef01234567", "file": file, "finding": "a bug", "severity": severity, "ts": "2026-12-05T00:00:00.000Z"}
}

// b1381Setup is a staged-review fixture whose ledger proves src/a.txt and
// src/b.txt at b1381A and b1381B, followed by rows.
func b1381Setup(t *testing.T, rows ...map[string]any) b1235Fix {
	t.Helper()
	f := b1235Setup(t)
	key := f.key(t, b1235Run)
	all := []map[string]any{f.row(t, key, "review.approved", "src/a.txt", b1381A, nil), f.row(t, key, "review.approved", "src/b.txt", b1381B, nil)}
	f.writeLedger(t, "rvb553", append(all, rows...)...)
	return f
}

// b1381State writes the repository's proof-skip state signed with the
// fixture HOME's hook signer.
func b1381State(t *testing.T, f b1235Fix, state string, ids ...string) {
	t.Helper()
	t.Setenv("HOME", f.home)
	lines := []string{"code-forge proof skip v1", "state " + state}
	for _, id := range ids {
		lines = append(lines, "escape "+id)
	}
	if err := hookProofSkipWrite(f.repo, lines); err != nil {
		t.Fatal(err)
	}
}

func (f b1235Fix) stateFile() string {
	return filepath.Join(f.repo, ".git", "code-forge-hook", "proof-skip")
}

// stagedFiles runs review --staged and returns the proven-skipped files and
// the new reviewer packets.
func (f b1235Fix) stagedFiles(t *testing.T) ([]string, []string) {
	t.Helper()
	before := len(f.callPackets(t))
	skipped := []string{}
	for _, s := range f.stagedJSON(t) {
		skipped = append(skipped, s.File)
	}
	return skipped, f.newPackets(t, before)
}

// deferred is the deferred hook's pending list for the current index.
func (f b1235Fix) deferred(t *testing.T) []string {
	t.Helper()
	t.Setenv("HOME", f.home)
	head := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	tree, err := stagedIndexTree(f.repo)
	if err != nil {
		t.Fatal(err)
	}
	pending, _ := hookDeferPending(f.repo, head, tree, 120)
	return pending
}

// statusText is `code-forge status` stdout+stderr.
func (f b1235Fix) statusText(t *testing.T) string {
	t.Helper()
	code, text := f.call(t, f.repo, "status")
	if code != 0 {
		t.Fatalf("status = %d\n%s", code, text)
	}
	return text
}

func TestB1381WarningEscapeOffOnlyForItsFile(t *testing.T) {
	f := b1381Setup(t, b1381Escape("e1aaaaaaaaaaaaaa", "src/a.txt", "warning"))
	b1381State(t, f, "off", "e1aaaaaaaaaaaaaa")
	f.stage(t, "src/a.txt", b1381A)
	f.stage(t, "src/b.txt", b1381B)
	skipped, calls := f.stagedFiles(t)
	if strings.Join(skipped, ",") != "src/b.txt" {
		t.Fatalf("proven-skipped = %v, want only src/b.txt (the warning escape turns off src/a.txt only)", skipped)
	}
	if len(calls) != 1 || !strings.Contains(calls[0], "PROVEN-A-B1381") || strings.Contains(calls[0], "PROVEN-B-B1381") {
		t.Fatalf("reviewer calls = %d, want 1 carrying src/a.txt only:\n%s", len(calls), strings.Join(calls, "\n"))
	}
	// The same index again: no whole-index and no per-file cache hit for the
	// escaped file; the proven file is still skipped.
	skipped, calls = f.stagedFiles(t)
	if strings.Join(skipped, ",") != "src/b.txt" || len(calls) != 1 || !strings.Contains(calls[0], "PROVEN-A-B1381") {
		t.Fatalf("second review: skipped %v, %d call(s); want src/b.txt skipped and 1 call carrying src/a.txt", skipped, len(calls))
	}
	// The deferred hook pends the escaped file only.
	if got := f.deferred(t); strings.Join(got, ",") != "src/a.txt" {
		t.Fatalf("deferred hook pending = %v, want [src/a.txt]", got)
	}
}

func TestB1381LegacyOffStateWarningIsPerFile(t *testing.T) {
	// The repository state before B1381: a signed off state naming two
	// warning escapes.
	f := b1381Setup(t, b1381Escape("d6414c6ec588ccaf", "src/a.txt", "warning"), b1381Escape("7f3e2a9b1c0d4e5f", "native/cmd/x_test.go", "warning"))
	b1381State(t, f, "off", "7f3e2a9b1c0d4e5f", "d6414c6ec588ccaf")
	f.stage(t, "src/a.txt", b1381A)
	f.stage(t, "src/b.txt", b1381B)
	f.stage(t, "src/c.txt", b1381C)
	skipped, calls := f.stagedFiles(t)
	if strings.Join(skipped, ",") != "src/b.txt" {
		t.Fatalf("proven-skipped = %v, want only src/b.txt (the legacy off state is per file)", skipped)
	}
	if all := strings.Join(calls, "\n"); !strings.Contains(all, "PROVEN-A-B1381") || !strings.Contains(all, "UNPROVEN-C-B1381") || strings.Contains(all, "PROVEN-B-B1381") {
		t.Fatalf("reviewer calls = %d, want them to carry src/a.txt and src/c.txt only:\n%s", len(calls), all)
	}
	// src/c.txt passed above (per-file cache); src/a.txt has no cache hit.
	if got := f.deferred(t); strings.Join(got, ",") != "src/a.txt" {
		t.Fatalf("deferred hook pending = %v, want [src/a.txt]", got)
	}
}

func TestB1381CriticalEscapeTurnsAllOff(t *testing.T) {
	for _, tc := range []struct{ severity, shown string }{{"critical", "critical"}, {"", "no severity"}, {"blocker", "blocker"}} {
		t.Run("severity "+tc.shown, func(t *testing.T) {
			f := b1381Setup(t, b1381Escape("e2bbbbbbbbbbbbbb", "src/a.txt", tc.severity))
			b1381State(t, f, "off", "e2bbbbbbbbbbbbbb")
			f.stage(t, "src/a.txt", b1381A)
			f.stage(t, "src/b.txt", b1381B)
			skipped, calls := f.stagedFiles(t)
			if all := strings.Join(calls, "\n"); len(skipped) != 0 || !strings.Contains(all, "PROVEN-A-B1381") || !strings.Contains(all, "PROVEN-B-B1381") {
				t.Fatalf("skipped %v, %d call(s); want nothing skipped and both files reviewed", skipped, len(calls))
			}
			if got := f.deferred(t); strings.Join(got, ",") != "src/a.txt,src/b.txt" {
				t.Fatalf("deferred hook pending = %v, want both files", got)
			}
			want := "proof skips off for all files: src/a.txt (escape e2bbbbbbbbbbbbbb, " + tc.shown + "); next: code-forge hook skips on (after you fixed the file)"
			if text := f.statusText(t); strings.Count(text, want) != 1 {
				t.Fatalf("status lacks the one all-off line %q:\n%s", want, text)
			}
		})
	}
}

func TestB1381FailClosed(t *testing.T) {
	t.Run("named escape without a ledger row", func(t *testing.T) {
		f := b1381Setup(t)
		b1381State(t, f, "off", "e9eeeeeeeeeeeeee")
		f.stage(t, "src/b.txt", b1381B)
		if skipped, calls := f.stagedFiles(t); len(skipped) != 0 || len(calls) != 1 {
			t.Fatalf("skipped %v, %d call(s); want nothing skipped, 1 call", skipped, len(calls))
		}
		want := "proof skips off for all files (escape e9eeeeeeeeeeeeee named by the proof-skip state has no ledger row); next: code-forge hook skips on"
		if text := f.statusText(t); !strings.Contains(text, want) {
			t.Fatalf("status lacks %q:\n%s", want, text)
		}
	})
	t.Run("bad MAC on state counts as no state", func(t *testing.T) {
		f := b1381Setup(t, b1381Escape("e3cccccccccccccc", "src/a.txt", "critical"))
		b460Write(t, f.stateFile(), "code-forge proof skip v1\nstate on\nescape e3cccccccccccccc\nmac "+strings.Repeat("0", 64)+"\n")
		f.stage(t, "src/b.txt", b1381B)
		if skipped, calls := f.stagedFiles(t); len(skipped) != 0 || len(calls) != 1 {
			t.Fatalf("skipped %v, %d call(s); want nothing skipped, 1 call", skipped, len(calls))
		}
		if text := f.statusText(t); !strings.Contains(text, "proof skips off for all files: src/a.txt (escape e3cccccccccccccc, critical)") {
			t.Fatalf("status lacks the all-off line:\n%s", text)
		}
	})
	t.Run("hand-written on state without a MAC counts as no state", func(t *testing.T) {
		f := b1381Setup(t, b1381Escape("e4dddddddddddddd", "src/a.txt", "warning"))
		b460Write(t, f.stateFile(), "code-forge proof skip v1\nstate on\nescape e4dddddddddddddd\n")
		f.stage(t, "src/a.txt", b1381A)
		if skipped, calls := f.stagedFiles(t); len(skipped) != 0 || len(calls) != 1 {
			t.Fatalf("skipped %v, %d call(s); want src/a.txt reviewed", skipped, len(calls))
		}
		if text := f.statusText(t); !strings.Contains(text, "proof skips off for src/a.txt (escape e4dddddddddddddd, warning)") {
			t.Fatalf("status lacks the per-file line:\n%s", text)
		}
	})
	t.Run("unreadable ledger", func(t *testing.T) {
		f := b1381Setup(t)
		path := f.ledgerPath("rvb553")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(path, 0o700); err != nil { // a folder cannot be read as the ledger
			t.Fatal(err)
		}
		text := f.statusText(t)
		if !strings.Contains(text, "proof skips off for all files (the ledger cannot be read (") || !strings.Contains(text, "next: repair or restore the ledger file") {
			t.Fatalf("status lacks the unreadable-ledger line:\n%s", text)
		}
	})
}

const b1381Notice = "proof skips off for native/cmd/x_test.go (escape d6414c6ec588ccaf, warning); next: code-forge hook skips on (after you fixed the file)"

func TestB1381SkipsOffNoticeRunStartStatusDoctor(t *testing.T) {
	f := b1381Setup(t, b1381Escape("d6414c6ec588ccaf", "native/cmd/x_test.go", "warning"))
	b1381State(t, f, "off", "d6414c6ec588ccaf")
	start := f.cf(t, "run", "start", "--cwd", ".", "--run", "r-b1381-notice")
	defer f.cf(t, "run", "end", "--run", "r-b1381-notice")
	if strings.Count(start, b1381Notice) != 1 {
		t.Fatalf("run start lacks the one notice line:\n%s", start)
	}
	status := f.statusText(t)
	if strings.Count(status, b1381Notice) != 1 {
		t.Fatalf("status lacks the one notice line:\n%s", status)
	}
	if lines := strings.Count(strings.TrimRight(status, "\n"), "\n") + 1; lines > 10 {
		t.Fatalf("status prints %d lines, over its 10-line budget:\n%s", lines, status)
	}
	code, out, _ := b969Exec(t, f.repo, f.env, f.binary, "status", "--json")
	if code != 0 {
		t.Fatalf("status --json = %d\n%s", code, out)
	}
	var doc struct {
		ProofSkips *struct {
			All    bool     `json:"all"`
			Files  []string `json:"files"`
			Notice string   `json:"notice"`
		} `json:"proof_skips"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.ProofSkips == nil || doc.ProofSkips.All || strings.Join(doc.ProofSkips.Files, ",") != "native/cmd/x_test.go" || doc.ProofSkips.Notice != b1381Notice {
		t.Fatalf("status --json proof_skips = %+v (err %v), want files [native/cmd/x_test.go] and the notice:\n%s", doc.ProofSkips, err, out)
	}
	_, doctor := f.call(t, f.repo, "doctor")
	found := false
	for _, line := range strings.Split(doctor, "\n") {
		if strings.Contains(line, b1381Notice) {
			if found || !strings.Contains(line, "WARN") {
				t.Fatalf("doctor notice row is not one WARN row:\n%s", doctor)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("doctor lacks the WARN notice row:\n%s", doctor)
	}
}

// A linked worktree finds the proof-skip state in the shared git folder.
func TestB1381NoticeInLinkedWorktree(t *testing.T) {
	f := b1381Setup(t) // no escape row: only the state file can turn skips off
	wt := filepath.Join(filepath.Dir(f.repo), "wt-b1381")
	f.mustGit(t, f.repo, "worktree", "add", "-q", "--detach", wt)
	if code, text := f.call(t, wt, "status"); code != 0 || strings.Contains(text, "proof skips off") {
		t.Fatalf("status in the worktree = %d with no proof-skip state, want no notice:\n%s", code, text)
	}
	b1381State(t, f, "off", "e9eeeeeeeeeeeeee")
	want := "proof skips off for all files (escape e9eeeeeeeeeeeeee named by the proof-skip state has no ledger row)"
	if code, text := f.call(t, wt, "status"); code != 0 || strings.Count(text, want) != 1 {
		t.Fatalf("status in the worktree = %d, want the one notice line %q:\n%s", code, want, text)
	}
}

// Without a proof-skip state file the notice says what the staged review's
// skip decision does: an escape row (a deleted state) prints it, and a ledger
// that cannot be parsed, with or without the escape text, turns every skip
// off and prints it; a clean ledger with no escape row prints nothing.
func TestB1381NoticeWithoutStateFile(t *testing.T) {
	f := b1381Setup(t, b1381Escape("e8abababcdcdcdcd", "src/a.txt", "warning"))
	// decision is the staged review's switch for the current ledger.
	decision := func() proofSkipSwitch {
		t.Helper()
		t.Setenv("HOME", f.home)
		cfg, _, _ := review.ProofConfig(f.repo, reviewCommitOf("HEAD", f.repo))
		return stagedSkipSwitchWithLedger(f.repo, stagedLoadProofLedger(f.repo, cfg))
	}
	check := func(name, want string) {
		t.Helper()
		sw, text := decision(), f.statusText(t)
		if want == "" {
			if sw.any() || strings.Contains(text, "proof skips off") {
				t.Fatalf("%s: decision off=%v, want skips on and no notice:\n%s", name, sw.any(), text)
			}
			return
		}
		if !sw.any() || !strings.Contains(text, want) {
			t.Fatalf("%s: decision off=%v, want skips off and the notice %q:\n%s", name, sw.any(), want, text)
		}
	}
	check("escape row, no state", "proof skips off for src/a.txt (escape e8abababcdcdcdcd, warning)")
	escape, err := json.Marshal(b1381Escape("e8abababcdcdcdcd", "src/a.txt", "warning"))
	if err != nil {
		t.Fatal(err)
	}
	path := f.ledgerPath("rvb553")
	b460Write(t, path, "{bad\n"+string(escape)+"\n")
	check("broken line next to an escape row", "proof skips off for all files (the ledger cannot be read (")
	// The broken line is not the last one (a torn last line is skipped).
	b460Write(t, path, "{bad\n{\"event\":\"session\",\"ts\":\"2026-12-05T00:00:00.000Z\"}\n")
	check("broken ledger without escape text", "proof skips off for all files (the ledger cannot be read (")
	if _, doctor := f.call(t, f.repo, "doctor"); !strings.Contains(doctor, "proof skips off for all files (the ledger cannot be read (") {
		t.Fatalf("doctor lacks the proof-skips row for a ledger that cannot be read:\n%s", doctor)
	}
	b460Write(t, path, "")
	check("clean ledger without escape rows", "")
}

// A folder reached through a symlink finds its repository's state file.
func TestB1381NoticeFromSymlinkedFolder(t *testing.T) {
	f := b1381Setup(t) // no escape row: only the state file can turn skips off
	link := filepath.Join(filepath.Dir(f.repo), "src-link-b1381")
	if err := os.Symlink(filepath.Join(f.repo, "src"), link); err != nil {
		t.Fatal(err)
	}
	b1381State(t, f, "off", "e9eeeeeeeeeeeeee")
	want := "proof skips off for all files (escape e9eeeeeeeeeeeeee named by the proof-skip state has no ledger row)"
	// PWD names the link, as a shell does, so the command sees the link path.
	code, out, errText := b969Exec(t, link, append(append([]string{}, f.env...), "PWD="+link), f.binary, "status")
	if text := out + errText; code != 0 || strings.Count(text, want) != 1 {
		t.Fatalf("status in a symlinked folder = %d, want the one notice line %q:\n%s", code, want, text)
	}
}

func TestB1381NoEscapeNoNotice(t *testing.T) {
	f := b1381Setup(t)
	start := f.cf(t, "run", "start", "--cwd", ".", "--run", "r-b1381-quiet")
	f.cf(t, "run", "end", "--run", "r-b1381-quiet")
	_, doctor := f.call(t, f.repo, "doctor")
	if !strings.Contains(doctor, "native daemon") {
		t.Fatalf("doctor did not print its checks (no native daemon row):\n%s", doctor)
	}
	code, out, _ := b969Exec(t, f.repo, f.env, f.binary, "status", "--json")
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); code != 0 || err != nil {
		t.Fatalf("status --json = %d (JSON error %v), want 0 and a JSON object:\n%s", code, err, out)
	}
	if _, ok := doc["proof_skips"]; ok {
		t.Fatalf("status --json has proof_skips with no active escape:\n%s", out)
	}
	for name, text := range map[string]string{"run start": start, "status": f.statusText(t), "doctor": doctor} {
		if strings.Contains(text, "proof skips off") {
			t.Fatalf("%s prints a skips-off notice with no active escape:\n%s", name, text)
		}
	}
	// An escape the owner's signed on state names is not active either.
	f.writeLedger(t, "rvb553", b1381Escape("e5ffffffffffffff", "src/a.txt", "warning"))
	b1381State(t, f, "on", "e5ffffffffffffff")
	if text := f.statusText(t); strings.Contains(text, "proof skips off") {
		t.Fatalf("status prints a notice for an accepted escape:\n%s", text)
	}
	// Boundary: one active escape prints the line.
	f.writeLedger(t, "rvb553", b1381Escape("e5ffffffffffffff", "src/a.txt", "warning"), b1381Escape("e6ababababababab", "src/a.txt", "nit"))
	if text := f.statusText(t); !strings.Contains(text, "proof skips off for src/a.txt (escape e6ababababababab, nit)") {
		t.Fatalf("status lacks the notice for an active nit escape:\n%s", text)
	}
}

// b1381Grant writes an open run of the fixture repository; active gives it
// a live autopilot grant.
func b1381Grant(t *testing.T, f b1235Fix, run string, active bool) {
	t.Helper()
	record := map[string]any{"run_id": run, "workspace": f.repo, "status": "active", "blocks": map[string]any{}}
	if active {
		record["autopilot"] = map[string]any{"grant_id": "g-1", "status": "active", "scopes": []any{"close:routine"}, "deny": []any{}, "delegate": "L2", "until": time.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"), "caps": map[string]any{}, "stop_at": 0.8, "started_at": "2019-01-01T00:00:00.000Z"}
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	b460Write(t, filepath.Join(f.home, ".code-forge", "runs", run+".json"), string(data))
}

// b1381InRepo runs the hook verb in this process from the fixture repo with
// the fixture HOME.
func b1381InRepo(t *testing.T, f b1235Fix, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("HOME", f.home)
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(f.repo); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	return runCapturedRoute(t, runHookVerb, args...)
}

func TestB1381HookSkipsOnRefusals(t *testing.T) {
	f := b1381Setup(t, b1381Escape("d6414c6ec588ccaf", "src/a.txt", "warning"))
	b1381State(t, f, "off", "d6414c6ec588ccaf")
	state, err := os.ReadFile(f.stateFile())
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func(when string) {
		t.Helper()
		if now, _ := os.ReadFile(f.stateFile()); string(now) != string(state) {
			t.Fatalf("%s: the proof-skip state changed:\n%s", when, now)
		}
	}
	// No terminal (a child process has none).
	code, text := f.call(t, f.repo, "hook", "skips", "on")
	if code != 2 || !strings.Contains(text, "hook skips on: needs the human at a terminal to confirm; nothing was written (there is no --yes)") {
		t.Fatalf("no terminal: exit %d, want 2 and the terminal refusal:\n%s", code, text)
	}
	unchanged("no terminal")
	// --yes is refused as an unknown flag.
	code, text = f.call(t, f.repo, "hook", "skips", "on", "--yes")
	if code != 2 || !strings.Contains(text, "there is no --yes") || !strings.Contains(text, "usage: code-forge hook skips on") {
		t.Fatalf("--yes: exit %d, want 2, the refusal and the usage:\n%s", code, text)
	}
	unchanged("--yes")
	// An active autopilot grant on a run of this repository refuses it,
	// before any question.
	asked := b493HumanSeam(t, true, humanask.Confirmed)
	b1381Grant(t, f, "r-b1381-other", false)
	b1381Grant(t, f, "r-b1381-grant", true)
	code, out, errText := b1381InRepo(t, f, "skips", "on")
	if code != 1 || !strings.Contains(errText, "hook skips on: refused while an autopilot grant is active on run r-b1381-grant; nothing was written") || len(*asked) != 0 {
		t.Fatalf("active grant: exit %d, asked %d; want 1, no question and the grant refusal\nout=%s\nerr=%s", code, len(*asked), out, errText)
	}
	unchanged("active grant")
	// Without the grant a cancelled confirmation writes nothing.
	b1381Grant(t, f, "r-b1381-grant", false)
	b493HumanSeam(t, true, humanask.Cancelled)
	code, out, errText = b1381InRepo(t, f, "skips", "on")
	if code != 1 || !strings.Contains(errText, "cancelled; nothing was written") || !strings.Contains(out, "escape d6414c6ec588ccaf · warning · src/a.txt · a bug") {
		t.Fatalf("cancelled: exit %d, want 1, the escape list and the cancel line\nout=%s\nerr=%s", code, out, errText)
	}
	unchanged("cancelled")
}

func TestB1381HookSkipsOnWritesAcceptedState(t *testing.T) {
	f := b1381Setup(t, b1381Escape("e1aaaaaaaaaaaaaa", "src/a.txt", "warning"), b1381Escape("e2bbbbbbbbbbbbbb", "src/b.txt", "critical"))
	// The state names one more id the ledger lacks (fail closed until on).
	b1381State(t, f, "off", "e1aaaaaaaaaaaaaa", "e3cccccccccccccc")
	asked := b493HumanSeam(t, true, humanask.Confirmed)
	code, out, errText := b1381InRepo(t, f, "skips", "on")
	if code != 0 || len(*asked) != 1 {
		t.Fatalf("hook skips on = %d, asked %d; want 0 and one question\nout=%s\nerr=%s", code, len(*asked), out, errText)
	}
	for _, want := range []string{"escape e1aaaaaaaaaaaaaa · warning · src/a.txt · a bug", "escape e2bbbbbbbbbbbbbb · critical · src/b.txt · a bug", "proof skips on (3 escape(s) named: e1aaaaaaaaaaaaaa, e2bbbbbbbbbbbbbb, e3cccccccccccccc)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("hook skips on output lacks %q:\n%s", want, out)
		}
	}
	data, err := os.ReadFile(f.stateFile())
	if err != nil {
		t.Fatal(err)
	}
	if body := string(data); !strings.HasPrefix(body, "code-forge proof skip v1\nstate on\nescape e1aaaaaaaaaaaaaa\nescape e2bbbbbbbbbbbbbb\nescape e3cccccccccccccc\nmac ") {
		t.Fatalf("written state is not a signed on naming every escape:\n%s", body)
	}
	if text := f.statusText(t); strings.Contains(text, "proof skips off") {
		t.Fatalf("status still prints a notice after skips on:\n%s", text)
	}
	f.stage(t, "src/a.txt", b1381A)
	f.stage(t, "src/b.txt", b1381B)
	if skipped, calls := f.stagedFiles(t); strings.Join(skipped, ",") != "src/a.txt,src/b.txt" || len(calls) != 0 {
		t.Fatalf("after skips on: skipped %v, %d call(s); want both skipped, no call", skipped, len(calls))
	}
	// A later escape (the audit signs off first, then writes its row) turns
	// skips off again.
	t.Setenv("HOME", f.home)
	if err := hookProofSkipOff(f.repo, f.home, []hookAuditEscape{{ID: "e7abcdefabcdefab", Commit: "0123456789abcdef0123456789abcdef01234567", File: "src/a.txt", Finding: "a bug", Severity: "warning"}}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(f.ledgerPath("rvb553"))
	line, _ := json.Marshal(b1381Escape("e7abcdefabcdefab", "src/a.txt", "warning"))
	b460Write(t, f.ledgerPath("rvb553"), string(data)+string(line)+"\n")
	if skipped, calls := f.stagedFiles(t); !strings.Contains(strings.Join(calls, "\n"), "PROVEN-A-B1381") || strings.Contains(strings.Join(skipped, ","), "src/a.txt") {
		t.Fatalf("after a later escape: skipped %v, %d call(s); want src/a.txt reviewed again", skipped, len(calls))
	}
}

func TestB1381EscapeTextStaysOneLine(t *testing.T) {
	forged := "\n  escape ffffffffffffffff · warning · src/z.txt · forged\x1b[2K"
	row := b1381Escape("e1aaaaaaaaaaaaaa", "src/a.txt"+forged, "warning")
	row["finding"] = "a bug" + forged
	f := b1381Setup(t, row)
	b1381State(t, f, "off", "e1aaaaaaaaaaaaaa")
	b493HumanSeam(t, true, humanask.Cancelled)
	_, out, _ := b1381InRepo(t, f, "skips", "on")
	status := f.statusText(t)
	for name, text := range map[string]string{"hook skips on": out, "status": status} {
		escapes, notices := 0, 0
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "escape ") {
				escapes++
			}
			if strings.Contains(line, "proof skips off for src/a.txt") && strings.Contains(line, "(escape e1aaaaaaaaaaaaaa, warning)") {
				notices++
			}
		}
		wantEscapes := 0
		if name == "hook skips on" {
			wantEscapes = 1
		}
		if strings.Contains(text, "\x1b") || escapes != wantEscapes || notices != 1 {
			t.Fatalf("%s: %d escape line(s) (want %d), %d one-line notice(s) (want 1), raw ESC %v:\n%q", name, escapes, wantEscapes, notices, strings.Contains(text, "\x1b"), text)
		}
	}
}

func TestB1381HookSkipsOnRefusesMalformedID(t *testing.T) {
	f := b1381Setup(t, b1381Escape("e1aaaaaaaaaaaaaa\nescape e9", "src/a.txt", "warning"))
	b1381State(t, f, "off", "e1aaaaaaaaaaaaaa")
	asked := b493HumanSeam(t, true, humanask.Confirmed)
	before, _ := os.ReadFile(f.stateFile())
	code, out, errText := b1381InRepo(t, f, "skips", "on")
	after, _ := os.ReadFile(f.stateFile())
	if code != 1 || len(*asked) != 0 || string(after) != string(before) || !strings.Contains(errText, `escape id "e1aaaaaaaaaaaaaa\nescape e9" is not one word`) {
		t.Fatalf("hook skips on with a malformed id = %d, asked %d, state changed %v; want 1, no question, unchanged\nout=%s\nerr=%s", code, len(*asked), string(after) != string(before), out, errText)
	}
}

func TestB1381ClearedEscapeStaysClearedAfterLaterEscape(t *testing.T) {
	f := b1381Setup(t, b1381Escape("e2bbbbbbbbbbbbbb", "src/c.txt", "critical"))
	b493HumanSeam(t, true, humanask.Confirmed)
	if code, out, errText := b1381InRepo(t, f, "skips", "on"); code != 0 {
		t.Fatalf("hook skips on = %d\nout=%s\nerr=%s", code, out, errText)
	}
	// A later nit escape on src/a.txt, through the audit's write path: the
	// signed off state first, then its ledger row.
	if err := hookProofSkipOff(f.repo, f.home, []hookAuditEscape{{ID: "e8cdcdcdcdcdcdcd", Commit: "0123456789abcdef0123456789abcdef01234567", File: "src/a.txt", Finding: "a nit", Severity: "nit"}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(f.ledgerPath("rvb553"))
	line, _ := json.Marshal(b1381Escape("e8cdcdcdcdcdcdcd", "src/a.txt", "nit"))
	b460Write(t, f.ledgerPath("rvb553"), string(data)+string(line)+"\n")
	f.stage(t, "src/a.txt", b1381A)
	f.stage(t, "src/b.txt", b1381B)
	skipped, calls := f.stagedFiles(t)
	if strings.Join(skipped, ",") != "src/b.txt" || len(calls) != 1 || !strings.Contains(calls[0], "PROVEN-A-B1381") || strings.Contains(calls[0], "PROVEN-B-B1381") {
		t.Fatalf("after a nit escape on src/a.txt: skipped %v, %d call(s); want only src/b.txt skipped and 1 call carrying src/a.txt only", skipped, len(calls))
	}
	if text := f.statusText(t); !strings.Contains(text, "proof skips off for src/a.txt (escape e8cdcdcdcdcdcdcd, nit)") || strings.Contains(text, "e2bbbbbbbbbbbbbb") {
		t.Fatalf("status notice should name only the nit escape on src/a.txt:\n%s", text)
	}
}

func TestB1381LaterEscapeKeepsUnledgeredOffID(t *testing.T) {
	// The signed off state names an escape the ledger lacks: all skips off.
	f := b1381Setup(t)
	b1381State(t, f, "off", "e4dedededededede")
	if err := hookProofSkipOff(f.repo, f.home, []hookAuditEscape{{ID: "e8cdcdcdcdcdcdcd", Commit: "0123456789abcdef0123456789abcdef01234567", File: "src/a.txt", Finding: "a nit", Severity: "nit"}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(f.ledgerPath("rvb553"))
	line, _ := json.Marshal(b1381Escape("e8cdcdcdcdcdcdcd", "src/a.txt", "nit"))
	b460Write(t, f.ledgerPath("rvb553"), string(data)+string(line)+"\n")
	f.stage(t, "src/b.txt", b1381B)
	if skipped, calls := f.stagedFiles(t); len(skipped) != 0 || len(calls) != 1 || !strings.Contains(calls[0], "PROVEN-B-B1381") {
		t.Fatalf("after a later nit escape on src/a.txt: skipped %v, %d call(s); want src/b.txt reviewed (the unledgered escape keeps all skips off)", skipped, len(calls))
	}
}

func TestB1381EscapeTextHidesC1AndBidi(t *testing.T) {
	const hidden = "\u009b2K\u202e\x7f"
	row := b1381Escape("e1aaaaaaaaaaaaaa", "src/a.txt"+hidden, "warning")
	row["finding"] = "a bug" + hidden
	f := b1381Setup(t, row)
	b1381State(t, f, "off", "e1aaaaaaaaaaaaaa")
	b493HumanSeam(t, true, humanask.Cancelled)
	_, out, _ := b1381InRepo(t, f, "skips", "on")
	for name, text := range map[string]string{"hook skips on": out, "status": f.statusText(t)} {
		if !strings.Contains(text, `proof skips off for src/a.txt\u009B2K\u202E\u007F (escape e1aaaaaaaaaaaaaa, warning)`) || strings.ContainsAny(text, "\u009b\u202e\x7f") {
			t.Fatalf("%s: want the notice with U+009B, U+202E and DEL escaped, none raw:\n%q", name, text)
		}
	}
	if !strings.Contains(out, `· a bug\u009B2K\u202E\u007F`) {
		t.Fatalf("hook skips on: the finding is not shown escaped:\n%q", out)
	}
}
