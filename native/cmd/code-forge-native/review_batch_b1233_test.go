package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// b1233Sample is the research sample: the B1077 hook repo with n new Go
// files staged, an isolated HOME, the instant fake reviewer behind a wrapper
// that logs each call, and a git wrapper that logs each git call with the
// pid of the process that ran it.
type b1233Sample struct {
	b1077Fixture
	calls, gitLog string
	files         []string
}

func b1233Setup(t *testing.T, n int) b1233Sample {
	t.Helper()
	return b1233SetupWith(t, n, false)
}

// b1233SetupWith is b1233Setup; traced also logs, for each git call, the
// command line of the process that ran it (one ps per call, so speed
// measurements leave tracing off).
func b1233SetupWith(t *testing.T, n int, traced bool) b1233Sample {
	t.Helper()
	f := b1077Setup(t)
	s := b1233Sample{b1077Fixture: f, calls: filepath.Join(f.dir, "calls"), gitLog: filepath.Join(f.dir, "git.log")}
	approve := filepath.Join(f.dir, "approve")
	findings := filepath.Join(f.dir, "findings")
	for dir, mode := range map[string]string{approve: "approve", findings: "findings"} {
		b460Write(t, filepath.Join(dir, "claude"), b553Claude)
		b460Write(t, filepath.Join(dir, "mode"), mode)
		if err := os.Chmod(filepath.Join(dir, "claude"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	// A packet that carries the marker goes to the findings fake.
	f.reviewer(t, "#!/bin/sh\nin=$(cat)\necho call >> '"+s.calls+"'\ncase \"$in\" in\n*B1233-FINDING*) printf '%s' \"$in\" | '"+findings+"/claude' ;;\n*) printf '%s' \"$in\" | '"+approve+"/claude' ;;\nesac\n")
	real, err := b1233RealGit()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\necho \"$PPID $*\" >> '" + s.gitLog + "'\nexec '" + real + "' \"$@\"\n"
	if traced {
		wrapper = "#!/bin/sh\nparent=$(ps -ww -o args= -p $PPID | tr -d '\\n')\nprintf '%s\\t%s\\t%s\\n' \"$PPID\" \"$parent\" \"$*\" >> '" + s.gitLog + "'\nexec '" + real + "' \"$@\"\n"
	}
	b460Write(t, filepath.Join(f.bin, "git"), wrapper)
	if err := os.Chmod(filepath.Join(f.bin, "git"), 0755); err != nil {
		t.Fatal(err)
	}
	add := []string{"add", "--"}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("src/f%02d.go", i)
		b460Write(t, filepath.Join(f.repo, name), fmt.Sprintf("package src\n\nconst F%02d = %d\n", i, i))
		add = append(add, name)
		s.files = append(s.files, name)
	}
	f.mustGit(t, f.repo, add...)
	return s
}

// b1233RealGit is the first git on PATH, found before the wrapper goes in.
func b1233RealGit() (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path := filepath.Join(dir, "git")
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("git not on PATH")
}

func (s b1233Sample) reviewerCalls(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(s.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(data), "call\n")
}

// b1233Trace is a traced sample's git log read back: the distinct
// `review-file` child processes that ran git, split into the ones that
// queue files and the ones that wait on a ticket, and the number of
// `git rev-parse --show-toplevel` calls made by the review flow itself
// (the `review --base` process and its review-file children) and by every
// process of the review.
type b1233Trace struct {
	enqueuers, waiters map[string]bool
	flowTopCalls       int
	topCalls           int
}

func (s b1233Sample) trace(t *testing.T) b1233Trace {
	t.Helper()
	data, err := os.ReadFile(s.gitLog)
	if err != nil {
		t.Fatal(err)
	}
	tr := b1233Trace{enqueuers: map[string]bool{}, waiters: map[string]bool{}}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		pid, parent, argv := fields[0], " "+fields[1]+" ", fields[2]
		top := strings.HasPrefix(argv, "rev-parse --show-toplevel")
		if top {
			tr.topCalls++
		}
		flow := strings.Contains(parent, " review-file ") || strings.Contains(parent, " review --base ")
		if top && flow {
			tr.flowTopCalls++
		}
		if !strings.Contains(parent, " review-file ") {
			continue
		}
		if strings.Contains(parent, " --wait") {
			tr.waiters[pid] = true
		} else {
			tr.enqueuers[pid] = true
		}
	}
	return tr
}

var b1233Line = regexp.MustCompile(`(?m)^review: (\S+)  (.+)$`)

// b1233Labels is each file's `review: <file>  <label>` line.
func b1233Labels(text string) map[string]string {
	out := map[string]string{}
	for _, m := range b1233Line.FindAllStringSubmatch(text, -1) {
		out[m[1]] = m[2]
	}
	return out
}

func (s b1233Sample) approved(labels map[string]string) int {
	n := 0
	for _, file := range s.files {
		if labels[file] == "approved" {
			n++
		}
	}
	return n
}

// Clause 1: the 50-file sample batches all files and overlaps reviewers,
// with 50 approvals and 50 reviewer calls. Wall time is diagnostic in CI.
func TestB1233BatchQueue50Files(t *testing.T) {
	s := b1233SetupWith(t, 50, true)
	counts := b1279OverlapReviewer(t, s)
	start := time.Now()
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	elapsed := time.Since(start)
	if approved := s.approved(b1233Labels(text)); code != 0 || approved != 50 {
		t.Fatalf("review --staged = %d, approved %d of 50 files\n%s", code, approved, text)
	}
	if calls := s.reviewerCalls(t); calls != 50 {
		t.Fatalf("reviewer calls = %d, want 50", calls)
	}
	if tr := s.trace(t); len(tr.enqueuers) != 1 {
		t.Fatalf("review-file processes that queued files = %d, want exactly 1 for the 50 files", len(tr.enqueuers))
	}
	data, err := os.ReadFile(counts)
	if err != nil {
		t.Fatal(err)
	}
	maxInFlight := 0
	for _, line := range strings.Fields(string(data)) {
		var n int
		if _, err := fmt.Sscanf(line, "%d", &n); err != nil {
			t.Fatalf("invalid in-flight count %q: %v", line, err)
		}
		maxInFlight = max(maxInFlight, n)
	}
	t.Logf("50-file review: %s; max reviewer calls in flight=%d", elapsed, maxInFlight)
	if maxInFlight < 2 {
		t.Fatalf("max reviewer calls in flight=%d, want >= 2", maxInFlight)
	}
}

// The product's 10 s promise is measured only on an opt-in quiet machine.
func TestB1233SpeedCheck50Files(t *testing.T) {
	if os.Getenv("CODE_FORGE_SPEED_CHECK") != "1" {
		t.Skip("50-file timing requires a quiet machine; set CODE_FORGE_SPEED_CHECK=1")
	}
	s := b1233Setup(t, 50)
	start := time.Now()
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	elapsed := time.Since(start)
	t.Logf("50-file speed check: %s; limit=10s", elapsed)
	if approved := s.approved(b1233Labels(text)); code != 0 || approved != 50 {
		t.Fatalf("review --staged = %d, approved %d of 50 files\n%s", code, approved, text)
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("review --staged of 50 files took %s, want under 10s", elapsed.Round(time.Millisecond))
	}
}

// Clause 2: the batched result JSON is the serial document: the same keys in
// the same order, one approved entry per file in path order, the same
// skipped list, totals and ok; and exactly one review-file child process
// queued every file.
func TestB1233BatchSameResultJSON(t *testing.T) {
	s := b1233SetupWith(t, 10, true)
	code, text := s.call(t, s.repo, "review", "--json", "--max", "300")
	if code != 0 {
		t.Fatalf("review --json = %d\n%s", code, text)
	}
	line := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, `{"ok":`) {
			line = l
		}
	}
	entries := []string{}
	for _, file := range append([]string{".gitignore", "src/a.txt", "src/b.txt"}, s.files...) {
		entries = append(entries, regexp.QuoteMeta(`{"file":"`+file+`","result":"approved","reason":null,"findings":[]}`))
	}
	want := regexp.MustCompile(`^\{"ok":true,"base":"[0-9a-f]{40}","base_from":"HEAD \(uncommitted changes\)","run":"r-[0-9a-z-]+","block":"R-[0-9a-z-]+","files":\[` +
		strings.Join(entries, ",") +
		regexp.QuoteMeta(`],"skipped":[{"file":".env","reason":"secret-like name, never sent to a reviewer"}],"totals":{"files":13,"approved":13,"unchanged":0,"with_findings":0,"findings":0,"stopped":0,"unavailable":0}}`) + `$`)
	if !want.MatchString(line) {
		t.Fatalf("result JSON differs from the serial document:\n%s", line)
	}
	if calls := s.reviewerCalls(t); calls != 13 {
		t.Fatalf("reviewer calls = %d, want 13", calls)
	}
	if tr := s.trace(t); len(tr.enqueuers) != 1 {
		t.Fatalf("review-file processes that queued files = %d, want exactly 1 for the 13 files", len(tr.enqueuers))
	}
}

// Clause 3: a finding on one file of a 10-file batch still refuses the
// review (the file and its finding named); the other 9 files are approved.
func TestB1233BatchFindingStillRefuses(t *testing.T) {
	s := b1233Setup(t, 9)
	b460Write(t, filepath.Join(s.repo, "src", "a.txt"), "hello\nWORLD B1233-FINDING\nthree\n")
	s.mustGit(t, s.repo, "add", "--", "src/a.txt")
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	if code == 0 {
		t.Fatalf("review --staged with a finding = 0\n%s", text)
	}
	labels := b1233Labels(text)
	if labels["src/a.txt"] != "1 finding" {
		t.Fatalf("src/a.txt label = %q, want \"1 finding\"\n%s", labels["src/a.txt"], text)
	}
	if !strings.Contains(text, "a bug") {
		t.Fatalf("the finding's claim \"a bug\" is not named\n%s", text)
	}
	if approved := s.approved(labels); approved != 9 {
		t.Fatalf("approved = %d of the 9 other files\n%s", approved, text)
	}
	if calls := s.reviewerCalls(t); calls < 10 {
		t.Fatalf("reviewer calls = %d, want at least 10", calls)
	}
}

// Clause 4: a file the queue refuses (go.sum, a default review.exclude rule)
// is reported as not queued, and the other files are queued and reviewed.
// For an excluded file the queue prints `not reviewed (review.exclude …)`
// and no JSON answer, so `review` reports status refused shown as result
// `unavailable` with reason `not queued`: the reason the serial path gave
// too (rvfClassify is unchanged). The exclude rule text never reached the
// report on either path, so the test pins the reported reason, not the rule.
func TestB1233BatchNotQueuedFileReported(t *testing.T) {
	s := b1233Setup(t, 5)
	b460Write(t, filepath.Join(s.repo, "go.sum"), "example.com/x v1.0.0 h1:abc=\n")
	s.mustGit(t, s.repo, "add", "--", "go.sum")
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	labels := b1233Labels(text)
	if labels["go.sum"] != "unavailable: not queued" {
		t.Fatalf("go.sum label = %q, want \"unavailable: not queued\"\n%s", labels["go.sum"], text)
	}
	if approved := s.approved(labels); approved != 5 {
		t.Fatalf("approved = %d of the 5 other files\n%s", approved, text)
	}
	if calls := s.reviewerCalls(t); calls != 5 {
		t.Fatalf("reviewer calls = %d, want 5 (go.sum is never sent)", calls)
	}
	if code == 0 {
		t.Fatalf("review --staged with a not-queued file = 0; want a refusal\n%s", text)
	}
	// The result JSON names the refused file's status and reason, as before.
	code, text = s.call(t, s.repo, "review", "--json", "--max", "300")
	entry := `{"file":"go.sum","result":"unavailable","reason":"not queued","findings":[]}`
	if code == 0 || strings.Count(text, entry) != 1 || !strings.Contains(text, `"unavailable":1}`) {
		t.Fatalf("review --json = %d; want one %s entry and unavailable 1 in totals\n%s", code, entry, text)
	}
}

// Fix round 1 (F1, F2): a 10-file staged review waits for its tickets inside
// the review process. At most 1 review-file child process runs (the one that
// queues the batch; no `review-file --wait` child per ticket), and the review
// flow (the `review --base` process and its review-file children) asks git
// for the repository top at most 3 times, whatever the number of files.
func TestB1233WaitInProcess(t *testing.T) {
	s := b1233SetupWith(t, 10, true)
	code, text := s.call(t, s.repo, "review", "--staged", "--max", "300")
	if approved := s.approved(b1233Labels(text)); code != 0 || approved != 10 {
		t.Fatalf("review --staged = %d, approved %d of 10 files\n%s", code, approved, text)
	}
	tr := s.trace(t)
	// The trace must see the batch child and the flow's own top lookup, or
	// the bounds below would pass on a broken trace.
	if len(tr.enqueuers) != 1 || tr.flowTopCalls < 1 {
		t.Fatalf("trace saw %d queueing review-file processes and %d flow top lookups, want 1 and at least 1", len(tr.enqueuers), tr.flowTopCalls)
	}
	if children := len(tr.enqueuers) + len(tr.waiters); children > 1 {
		t.Fatalf("review-file child processes = %d (%d queueing, %d waiting), want at most 1", children, len(tr.enqueuers), len(tr.waiters))
	}
	if tr.flowTopCalls > 3 {
		t.Fatalf("git rev-parse --show-toplevel calls by the review flow = %d (all processes %d), want at most 3", tr.flowTopCalls, tr.topCalls)
	}
}
