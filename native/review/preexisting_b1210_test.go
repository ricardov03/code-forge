package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1210: a finding whose cited lines are all unchanged against the block's
// base and true_at_base: true is pre-existing: no fix round, no waiver, one review.pre_existing row
// (the backlog source). A finding on a changed line, or with no line ref,
// keeps today's behaviour.

func b1210Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// b1210Repo: app.go has 10 lines at the base; the block changes line 5 and
// adds a line after line 8 (new line 9). Lines 1-4, 6-8 and 10-11 are
// unchanged.
func b1210Repo(t *testing.T) (root, base string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b1210Git(t, root, "init", "-q")
	lines := []string{"package app", "", "func A() int {", "\tx := 1", "\ty := 2", "\treturn x + y", "}", "", "func B() {}", "// end"}
	write := func(ls []string) {
		if err := os.WriteFile(filepath.Join(root, "app.go"), []byte(strings.Join(ls, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(lines)
	if err := os.WriteFile(filepath.Join(root, "old.go"), []byte("package app\n\nvar Old = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b1210Git(t, root, "add", ".")
	b1210Git(t, root, "commit", "-q", "-m", "base")
	base = b1210Git(t, root, "rev-parse", "HEAD")
	changed := append([]string{}, lines...)
	changed[4] = "\ty := 3"
	changed = append(changed[:8], append([]string{"func C() {}"}, changed[8:]...)...)
	write(changed)
	b1210Git(t, root, "commit", "-q", "-am", "block work")
	return root, base
}

func b1210Finding(id, file string, start, end int, severity string) ledger.Object {
	return ledger.Object{{Key: "id", Value: id}, {Key: "file", Value: file}, {Key: "line_start", Value: float64(start)}, {Key: "line_end", Value: float64(end)},
		{Key: "severity", Value: severity}, {Key: "category", Value: "correctness"}, {Key: "claim", Value: "claim " + id},
		{Key: "evidence", Value: "evidence " + id}, {Key: "fix", Value: "fix " + id}, {Key: "true_at_base", Value: true}}
}

func b1210Round(t *testing.T, root, base string, findings ...any) (ledger.Object, []ledger.Object) {
	t.Helper()
	rows := []ledger.Object{}
	result := ledger.Object{{Key: "status", Value: "reviewed"}, {Key: "approved", Value: len(findings) == 0}, {Key: "findings", Value: findings}, {Key: "sessions", Value: []any{}}}
	state, err := RunRound(NewFileState("app.go", "L2", false), LoopDeps{RepoRoot: root,
		Input:    Input{RepoRoot: root, File: "app.go", Base: base},
		WriteRow: func(row ledger.Object) error { rows = append(rows, row); return nil },
		Review:   func() (ledger.Object, error) { return result, nil },
	}, "full")
	if err != nil {
		t.Fatal(err)
	}
	return state, rows
}

func b1210Events(rows []ledger.Object, event string) []ledger.Object {
	out := []ledger.Object{}
	for _, r := range rows {
		if r.Get("event") == event {
			out = append(out, r)
		}
	}
	return out
}

func b1210OpenIDs(state ledger.Object) []string {
	ids := []string{}
	open, _ := state.Get("open").([]any)
	for _, f := range open {
		id, _ := asObject(f).Get("id").(string)
		ids = append(ids, id)
	}
	return ids
}

func TestB1210OnlyPreExistingFindingsApproveWithBacklogRows(t *testing.T) {
	root, base := b1210Repo(t)
	state, rows := b1210Round(t, root, base,
		b1210Finding("F1", "app.go", 3, 4, "warning"),    // unchanged lines
		b1210Finding("F2", "app.go", 10, 11, "critical"), // unchanged (shifted) lines
		b1210Finding("F3", "old.go", 3, 3, "warning"),    // another file the block never touched
	)
	if state.Get("status") != "complete" || len(b1210OpenIDs(state)) != 0 {
		t.Fatalf("pre-existing findings opened a fix round: status=%v open=%v", state.Get("status"), b1210OpenIDs(state))
	}
	if len(b1210Events(rows, "review.approved")) != 1 {
		t.Fatalf("no approval: %v", rows)
	}
	if n := len(b1210Events(rows, "review.triage")); n != 0 {
		t.Fatalf("pre-existing findings were triaged (%d rows)", n)
	}
	pre := b1210Events(rows, "review.pre_existing")
	if len(pre) != 3 {
		t.Fatalf("want 3 review.pre_existing rows, got %d: %v", len(pre), rows)
	}
	got := map[string]ledger.Object{}
	for _, r := range pre {
		got[r.Get("finding").(string)] = r
	}
	if got["F2"].Get("severity") != "critical" || got["F2"].Get("pre_existing") != true || got["F2"].Get("claim") != "claim F2" {
		t.Fatalf("critical pre-existing row lost its facts: %v", got["F2"])
	}
	if got["F3"].Get("finding_file") != "old.go" || got["F1"].Get("line_start") != 3.0 {
		t.Fatalf("rows lost the cited place: %v %v", got["F3"], got["F1"])
	}
	if round := b1210Events(rows, "review.round"); len(round) != 1 || round[0].Get("pre_existing") != 3.0 {
		t.Fatalf("round row does not count the pre-existing findings: %v", round)
	}
}

func TestB1210ChangedOrUnplacedFindingsKeepTodaysBehaviour(t *testing.T) {
	root, base := b1210Repo(t)
	madeStale := b1210Finding("F5", "app.go", 3, 4, "warning") // unchanged, but not true at base
	madeStale.Set("true_at_base", false)
	state, rows := b1210Round(t, root, base,
		b1210Finding("F1", "app.go", 3, 4, "warning"), // unchanged: backlog
		b1210Finding("F2", "app.go", 5, 5, "warning"), // the changed line
		b1210Finding("F3", "app.go", 8, 9, "warning"), // spans the added line 9
		b1210Finding("F4", "app.go", 0, 0, "warning"), // no line ref
		madeStale,
	)
	open := strings.Join(b1210OpenIDs(state), ",")
	if open != "F2,F3,F4,F5" {
		t.Fatalf("open = %q, want F2,F3,F4,F5", open)
	}
	if state.Get("status") == "complete" || len(b1210Events(rows, "review.approved")) != 0 {
		t.Fatalf("changed-line findings were approved away: %v", state)
	}
	pre := b1210Events(rows, "review.pre_existing")
	if len(pre) != 1 || pre[0].Get("finding") != "F1" {
		t.Fatalf("want one pre-existing row for F1, got %v", pre)
	}
	if n := len(b1210Events(rows, "review.triage")); n != 4 {
		t.Fatalf("want 4 triage rows (F2-F5), got %d", n)
	}
}

func TestB1210NoBaseKeepsTodaysBehaviour(t *testing.T) {
	root, _ := b1210Repo(t)
	state, rows := b1210Round(t, root, "", b1210Finding("F1", "app.go", 3, 4, "warning"))
	if strings.Join(b1210OpenIDs(state), ",") != "F1" || len(b1210Events(rows, "review.pre_existing")) != 0 {
		t.Fatalf("with no block base the finding must stay open: %v %v", state, rows)
	}
}

func TestB1210NewFileHasNoPreExistingLines(t *testing.T) {
	root, base := b1210Repo(t)
	if err := os.WriteFile(filepath.Join(root, "new.go"), []byte("package app\n\nvar N = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b1210Git(t, root, "add", "new.go")
	b1210Git(t, root, "commit", "-q", "-m", "new file")
	_, rows := b1210Round(t, root, base, b1210Finding("F1", "new.go", 3, 3, "warning"))
	if len(b1210Events(rows, "review.pre_existing")) != 0 || len(b1210Events(rows, "review.triage")) != 1 {
		t.Fatalf("a finding in a file the block added is not pre-existing: %v", rows)
	}
}

func TestB1210DeletionMarksNeighbourLinesChanged(t *testing.T) {
	root, base := b1210Repo(t)
	// drop the base's line 2 (blank) from old.go: new lines 1 and 2 border the cut
	if err := os.WriteFile(filepath.Join(root, "old.go"), []byte("package app\nvar Old = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b1210Git(t, root, "commit", "-q", "-am", "cut")
	_, rows := b1210Round(t, root, base, b1210Finding("F1", "old.go", 2, 2, "warning"))
	if len(b1210Events(rows, "review.pre_existing")) != 0 {
		t.Fatalf("a finding next to a deletion is on changed code: %v", rows)
	}
}
