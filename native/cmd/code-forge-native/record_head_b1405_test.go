package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/state"
)

// B1405: the full doctor and `hook skips on` pass over an ended run (and
// `hook skips on` over another repository's run) by the head of its record.

const b1405Escape = "d6414c6ec588ccaf"

// b1405Big is a field that puts whatever follows it past the 64 KB head.
var b1405Big = `"body":"` + strings.Repeat("x", 70*1024) + `"`

// b1405Decodes returns the full record parses of scan. The record cache keeps
// one record per process, so an earlier scan could leave the record of this
// one in it and hide a parse: a decoy record of another home takes the place.
func b1405Decodes(t *testing.T, scan func()) uint64 {
	t.Helper()
	decoy := t.TempDir()
	b1398Raw(t, decoy, "r-decoy", `{"run_id":"r-decoy"}`)
	if _, err := state.ReadRun(decoy, "r-decoy"); err != nil {
		t.Fatal(err)
	}
	before := state.RecordParses()
	scan()
	return state.RecordParses() - before
}

// b1405Pin is a worker pin field: this process when live, else a dead worker.
func b1405Pin(live bool) string {
	self := float64(os.Getpid())
	started := "Thu Jan  1 00:00:00 1970"
	if live {
		started = fmt.Sprint(statusStart(self))
	}
	pin := fmt.Sprintf(`{"pid":%d,"started_at":%q}`, os.Getpid(), started)
	return `"worker":` + pin + `,"workers":[` + pin + `]`
}

// b1405Grant is an active autopilot grant field.
func b1405Grant() string {
	until := time.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	return `"autopilot":{"grant_id":"g-1","status":"active","scopes":["close:routine"],"deny":[],"delegate":"L2","until":"` + until + `","caps":{},"stop_at":0.8,"started_at":"2019-01-01T00:00:00.000Z"}`
}

// b1405Key gives the run a key and returns it as doctor's secret.
func b1405Key(t *testing.T, home, id string) string {
	t.Helper()
	key := (id + strings.Repeat("-", 32))[:32]
	b452Write(t, filepath.Join(home, ".code-forge", "runs", id+".key"), key)
	return hex.EncodeToString([]byte(key))
}

// b1405Ledger gives every run an unsigned review.state anchor, so doctor has
// one review-state row for each run it checks.
func b1405Ledger(t *testing.T, home string, ids ...string) {
	t.Helper()
	text := ""
	for _, id := range ids {
		text += `{"event":"review.state","run":"` + id + `","block":"B1","file":"src/a.go","seq":1,"mac":"0"}` + "\n"
	}
	b452Write(t, filepath.Join(home, ".code-forge", "ledger", "proj.jsonl"), text)
}

func b1405WorkerRow(id string) doctorRow {
	return doctorRow{"run-worker", "WARN", "run worker", "run " + id + ": no live worker; fix: code-forge run start --add-worker --run " + id}
}

func b1405ReviewRow(id string) doctorRow {
	return doctorRow{"review-state", "WARN", "review state", "run " + id + ": review.state anchors do not verify; review state not checked"}
}

// b1405Doctor runs both doctor scans and checks their rows, the run keys and
// the full parses of each scan.
func b1405Doctor(t *testing.T, home string, workerRows, reviewRows []doctorRow, keys []string, parses uint64) {
	t.Helper()
	var rows []doctorRow
	if n := b1405Decodes(t, func() { rows = rwlDoctorRows(home) }); n != parses {
		t.Errorf("run-worker: full record parses = %d, want %d", n, parses)
	}
	if len(rows) != len(workerRows) || len(rows) > 0 && !reflect.DeepEqual(rows, workerRows) {
		t.Errorf("run-worker rows = %v, want %v", rows, workerRows)
	}
	var secrets []string
	var reason handoverReason
	n := b1405Decodes(t, func() { rows, secrets, reason = dfReviewStateRows(home, "", false, t.TempDir()) })
	if n != parses {
		t.Errorf("review-state: full record parses = %d, want %d", n, parses)
	}
	if len(rows) != len(reviewRows) || len(rows) > 0 && !reflect.DeepEqual(rows, reviewRows) {
		t.Errorf("review-state rows = %v, want %v", rows, reviewRows)
	}
	if strings.Join(secrets, " ") != strings.Join(keys, " ") || reason != 0 {
		t.Errorf("review-state keys = %v, reason %v; want %v and 0", secrets, reason, keys)
	}
}

func TestB1405DoctorDecodesActiveOnly(t *testing.T) {
	home := t.TempDir()
	ws := b1398Quote(t, t.TempDir())
	ids := []string{"r-dead-a", "r-dead-b", "r-live"}
	for i := range 40 {
		id := fmt.Sprintf("r-ended-%02d", i)
		ids = append(ids, id)
		body := `"body":""`
		if i%10 == 0 {
			body = b1405Big
		}
		b1398Raw(t, home, id, `{"run_id":"`+id+`","workspace":`+ws+`,"project":"proj","status":"ended",`+b1405Pin(false)+`,"blocks":{},`+body+`}`)
		b1405Key(t, home, id)
	}
	b1405Ledger(t, home, ids...)
	active := func(id string, live bool) string {
		b1398Raw(t, home, id, `{"run_id":"`+id+`","workspace":`+ws+`,"project":"proj","status":"active",`+b1405Pin(live)+`,"blocks":{}}`)
		return b1405Key(t, home, id)
	}
	a := active("r-dead-a", false)
	b1405Doctor(t, home, []doctorRow{b1405WorkerRow("r-dead-a")}, []doctorRow{b1405ReviewRow("r-dead-a")}, []string{a}, 1)

	// A live worker gives no run-worker row; two dead ones keep their order.
	live, b := active("r-live", true), active("r-dead-b", false)
	b1405Doctor(t, home,
		[]doctorRow{b1405WorkerRow("r-dead-a"), b1405WorkerRow("r-dead-b")},
		[]doctorRow{b1405ReviewRow("r-dead-a"), b1405ReviewRow("r-dead-b"), b1405ReviewRow("r-live")},
		[]string{a, b, live}, 3)
}

// b1405Skips runs `hook skips on` in the repository; the owner's answer is
// "cancelled". grant is the refusal's run text, "" when no grant may refuse.
func b1405Skips(t *testing.T, f b1235Fix, grant string) {
	t.Helper()
	asked := b493HumanSeam(t, true, humanask.Cancelled)
	code, out, errText := b1381InRepo(t, f, "skips", "on")
	want, questions := "hook skips on: cancelled; nothing was written\n", 1
	if grant != "" {
		want, questions = "hook skips on: refused while an autopilot grant is active on run "+grant+"; nothing was written\n", 0
	}
	if code != 1 || errText != want || len(*asked) != questions {
		t.Errorf("hook skips on: exit %d, asked %d; want 1, %d and %q\nout=%s\nerr=%s", code, len(*asked), questions, want, out, errText)
	}
}

func b1405SkipsFixture(t *testing.T) b1235Fix {
	t.Helper()
	f := b1381Setup(t, b1381Escape(b1405Escape, "src/a.txt", "warning"))
	b1381State(t, f, "off", b1405Escape)
	return f
}

func TestB1405SkipsGrantStillFound(t *testing.T) {
	f := b1405SkipsFixture(t)
	own := b1398Quote(t, f.repo)
	tree := b1398Quote(t, b1393Worktree(t, f.repo, "linked"))
	otherDir := t.TempDir()
	b460Git(t, otherDir, "init", "-q")
	other := b1398Quote(t, otherDir)
	record := func(id, workspace, status, field string) {
		b1398Raw(t, f.home, id, `{"run_id":"`+id+`","workspace":`+workspace+`,"project":"proj","status":"`+status+`",`+field+`,"blocks":{}}`)
	}
	// None of these may refuse: ended runs of this repository and active runs
	// of another one, all with an active grant or one that cannot be read.
	for i := range 20 {
		field := b1405Grant()
		if i%2 == 1 {
			field = `"autopilot":7`
		}
		record(fmt.Sprintf("r-ended-%02d", i), own, "ended", field)
		record(fmt.Sprintf("r-foreign-%02d", i), other, "active", field)
	}
	record("r-own", own, "active", `"autopilot":null`)
	var run string
	var err error
	parses := b1405Decodes(t, func() { run, err = hookSkipsGrant(f.home, f.repo, time.Now()) })
	if run != "" || err != nil {
		t.Errorf("no grant: got run %q, error %v; want none", run, err)
	}
	if parses != 1 {
		t.Errorf("full record parses = %d, want 1 (r-own)", parses)
	}
	b1405Skips(t, f, "")

	record("r-own", own, "active", b1405Grant())
	b1405Skips(t, f, "r-own")
	record("r-own", own, "active", `"autopilot":7`)
	b1405Skips(t, f, "r-own (its grant cannot be read)")
	record("r-own", own, "active", `"autopilot":null`)
	record("r-tree", tree, "active", b1405Grant())
	b1405Skips(t, f, "r-tree")
}

func TestB1405UnclearHeadReadsFull(t *testing.T) {
	const id = "r-odd"
	f := b1405SkipsFixture(t)
	key := b1405Key(t, f.home, id)
	b1405Ledger(t, f.home, id)
	otherDir := t.TempDir()
	b460Git(t, otherDir, "init", "-q")
	// $WS is this repository, $OTHER another one, $BIG over 64 KB of data and
	// $RUN a dead worker and an active grant.
	for _, c := range []struct {
		name, record string
		row, refuse  bool
	}{
		{"status past the head, active", `{"run_id":"r-odd","workspace":$WS,"project":"proj",$BIG,"status":"active",$RUN}`, true, true},
		{"status past the head, ended", `{"run_id":"r-odd","workspace":$WS,"project":"proj",$BIG,"status":"ended",$RUN}`, false, false},
		{"workspace past the head", `{"run_id":"r-odd","project":"proj","status":"active",$BIG,"workspace":$WS,$RUN}`, true, true},
		{"foreign workspace past the head", `{"run_id":"r-odd","project":"proj","status":"active",$BIG,"workspace":$OTHER,$RUN}`, true, false},
		{"nested ended before the real status", `{"run_id":"r-odd","note":{"status":"ended","workspace":$OTHER},"workspace":$WS,"project":"proj","status":"active",$RUN}`, true, true},
		{"status missing", `{"run_id":"r-odd","workspace":$WS,"project":"proj",$RUN}`, false, false},
		{"broken", `{"run_id":"r-odd","workspace":$WS,"project":"proj",$RUN,"status":"act`, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			b1398Raw(t, f.home, id, strings.NewReplacer("$WS", b1398Quote(t, f.repo), "$OTHER", b1398Quote(t, otherDir), "$BIG", b1405Big, "$RUN", b1405Pin(false)+","+b1405Grant()).Replace(c.record))
			var workerRows, reviewRows []doctorRow
			var keys []string
			if c.row {
				workerRows, reviewRows, keys = []doctorRow{b1405WorkerRow(id)}, []doctorRow{b1405ReviewRow(id)}, []string{key}
			}
			b1405Doctor(t, f.home, workerRows, reviewRows, keys, 1)
			grant := ""
			if c.refuse {
				grant = id
			}
			b1405Skips(t, f, grant)
			parses := b1405Decodes(t, func() { _, _ = hookSkipsGrant(f.home, f.repo, time.Now()) })
			if parses != 1 {
				t.Errorf("hook skips on: full record parses = %d, want 1", parses)
			}
		})
	}
}
