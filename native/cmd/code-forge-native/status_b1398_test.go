package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/state"
)

// B1398: `status` without --run reads only the head of a record that is ended
// or belongs to another project. Same fixtures as B1393, temp HOME.

// b1398Raw writes a record as given, so the key order is the test's own.
func b1398Raw(t *testing.T, home, id, text string) string {
	t.Helper()
	path := filepath.Join(home, ".code-forge", "runs", id+".json")
	b452Write(t, path, text)
	return path
}

func b1398Quote(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// b1398Parsed runs one status call in dir and returns its full record parses.
func b1398Parsed(t *testing.T, dir, want string, args ...string) uint64 {
	t.Helper()
	before := state.RecordParses()
	b1393Status(t, dir, want, args...)
	return state.RecordParses() - before
}

func TestB1398StatusDecodesOnlyShownRuns(t *testing.T) {
	home, ws := b1393Fixture(t)
	tree := b1393Worktree(t, ws, "linked")
	other := t.TempDir()
	b460Git(t, other, "init", "-q")
	for i := range 60 {
		workspace := ws
		if i%2 == 1 {
			workspace = tree
		}
		size := 2048
		if i%20 == 0 {
			size = 300 * 1024
		}
		id := fmt.Sprintf("r-ended-%02d", i)
		b1398Raw(t, home, id, `{"run_id":"`+id+`","workspace":`+b1398Quote(t, workspace)+`,"project":"proj","status":"ended","started_at":"2025-01-01T00:00:00Z","blocks":{},"body":"`+strings.Repeat("x", size)+`"}`)
	}
	for i := range 10 {
		b1393Run(t, home, fmt.Sprintf("r-foreign-%02d", i), other, "active", "2026-02-01T00:00:00Z")
	}
	b1393Run(t, home, "r-own-old", ws, "active", "2026-01-01T00:00:00Z")
	b1393Run(t, home, "r-own-new", ws, "active", "2026-01-02T00:00:00Z")
	b1393Run(t, home, "r-tree", tree, "active", "2026-01-03T00:00:00Z")

	parses := b1398Parsed(t, ws, strings.Join([]string{b1393Line("r-own-new", ""), b1393Line("r-own-old", ""), b1393Line("r-tree", tree)}, "\n"))
	t.Logf("full record parses for 73 records: %d", parses)
	if parses != 3 {
		t.Errorf("full record parses = %d, want 3 (one per shown run)", parses)
	}
	b1393Status(t, ws, `{"runs":[`+strings.Join([]string{b1393JSON("r-own-new", ""), b1393JSON("r-own-old", ""), b1393JSON("r-tree", tree)}, ",")+"]}\n", "--json")
}

func TestB1398StatusOddRecords(t *testing.T) {
	const id = "r-odd"
	big := `"body":"` + strings.Repeat("x", 70*1024) + `"`
	shown := b1393Line(id, "")
	hidden := "no active run\n"
	// $WS is this checkout, $OTHER a folder outside its repository.
	cases := []struct {
		name, record, want string
		parses             uint64
	}{
		{"status before workspace", `{"run_id":"r-odd","status":"active","project":"proj","workspace":$WS,"blocks":{}}`, shown, 1},
		{"compact one line", `{"run_id":"r-odd","workspace":$WS,"project":"proj","status":"active","blocks":{}}`, shown, 1},
		{"nested ended before the real status", `{"run_id":"r-odd","note":{"status":"ended","workspace":$OTHER,"list":[{"status":"ended"}]},"workspace":$WS,"project":"proj","status":"active","blocks":{}}`, shown, 1},
		{"nested active before the real ended", `{"run_id":"r-odd","note":{"status":"active"},"workspace":$WS,"project":"proj","status":"ended","blocks":{}}`, hidden, 0},
		{"nested foreign workspace before the real one", `{"run_id":"r-odd","note":[{"workspace":$OTHER}],"workspace":$WS,"project":"proj","status":"active","blocks":{}}`, shown, 1},
		{"keys past the head, active", `{"run_id":"r-odd",` + big + `,"workspace":$WS,"project":"proj","status":"active","blocks":{}}`, shown, 1},
		{"keys past the head, ended", `{"run_id":"r-odd",` + big + `,"workspace":$WS,"project":"proj","status":"ended","blocks":{}}`, hidden, 1},
		{"status missing", `{"run_id":"r-odd","workspace":$WS,"project":"proj","blocks":{}}`, strings.Replace(shown, "· active ·", "· - ·", 1), 1},
		{"status a number", `{"run_id":"r-odd","workspace":$WS,"project":"proj","status":7,"blocks":{}}`, strings.Replace(shown, "· active ·", "· - ·", 1), 1},
		{"workspace missing", `{"run_id":"r-odd","project":"proj","status":"active","blocks":{}}`, hidden, 1},
		{"workspace a number", `{"run_id":"r-odd","workspace":7,"project":"proj","status":"active","blocks":{}}`, hidden, 1},
		{"workspace with a lone surrogate", `{"run_id":"r-odd","workspace":"/nowhere/\ud800","project":"proj","status":"active","blocks":{}}`, hidden, 1},
		{"ended", `{"run_id":"r-odd","workspace":$WS,"project":"proj","status":"ended","blocks":{}}`, hidden, 0},
		{"ended, status first", `{"status":"ended","run_id":"r-odd","workspace":$WS,"project":"proj","blocks":{}}`, hidden, 0},
		{"another project", `{"run_id":"r-odd","workspace":$OTHER,"project":"proj","status":"active","blocks":{}}`, hidden, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home, ws := b1393Fixture(t)
			record := strings.ReplaceAll(c.record, "$WS", b1398Quote(t, ws))
			record = strings.ReplaceAll(record, "$OTHER", b1398Quote(t, t.TempDir()))
			b1398Raw(t, home, id, record)
			if parses := b1398Parsed(t, ws, c.want); parses != c.parses {
				t.Errorf("full record parses = %d, want %d", parses, c.parses)
			}
		})
	}
}

func TestB1398StatusNamesUnreadableRecords(t *testing.T) {
	home, ws := b1393Fixture(t)
	mine, other := b1398Quote(t, ws), b1398Quote(t, t.TempDir())
	b1393Run(t, home, "r-good", ws, "active", "2026-01-01T00:00:00Z")
	b1398Raw(t, home, "r-array", `["active"]`)
	b1398Raw(t, home, "r-cut", `{"run_id":"r-cut","workspace":`+mine+`,"status":"active","blocks":{`)
	b1398Raw(t, home, "r-empty", "")
	locked := b1398Raw(t, home, "r-locked", `{"run_id":"r-locked","workspace":`+mine+`,"status":"active","blocks":{}}`)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	// Silent: the head already hides these, or the name is no run id.
	b1398Raw(t, home, "r-cut-ended", `{"run_id":"r-cut-ended","workspace":`+mine+`,"status":"ended","blocks":{`)
	b1398Raw(t, home, "r-cut-foreign", `{"run_id":"r-cut-foreign","workspace":`+other+`,"status":"active","blocks":{`)
	b1398Raw(t, home, "r-cut-nostatus", `{"run_id":"r-cut-nostatus","workspace":`+other+`,"blocks":{`)
	b452Write(t, filepath.Join(home, ".code-forge", "runs", "Bad.ID.json"), "{")

	type line struct{ id, cause string } // cause "" = any non-empty cause
	want := []line{{"r-array", "expected a JSON object"}, {"r-cut", ""}, {"r-empty", ""}}
	// Root, and some systems, read a mode 0000 file.
	if f, err := os.Open(locked); err != nil {
		want = append(want, line{"r-locked", "EACCES: permission denied, open '" + locked + "'"})
	} else {
		f.Close()
		t.Log("a mode 0000 file stays readable here: that case is skipped")
	}
	for _, c := range []struct {
		args []string
		out  string
	}{
		{nil, b1393Line("r-good", "")},
		{[]string{"--json"}, `{"runs":[` + b1393JSON("r-good", "") + "]}\n"},
	} {
		code, out, errText := runCaptured(t, append([]string{"status"}, c.args...)...)
		if code != 0 || out != c.out {
			t.Errorf("status %v: code=%d stdout=%q want %q", c.args, code, out, c.out)
		}
		got := strings.Split(strings.TrimSuffix(errText, "\n"), "\n")
		if len(got) != len(want) {
			t.Fatalf("status %v: %d stderr lines, want %d:\n%s", c.args, len(got), len(want), errText)
		}
		for i, w := range want {
			head := "warning: run " + w.id + ": its record cannot be read ("
			const tail = "); status leaves it out"
			ok := strings.HasPrefix(got[i], head) && strings.HasSuffix(got[i], tail) && len(got[i]) > len(head)+len(tail)
			if w.cause != "" {
				ok = got[i] == head+w.cause+tail
			}
			if !ok {
				t.Errorf("status %v: stderr line %d = %q, want run %s (cause %q)", c.args, i, got[i], w.id, w.cause)
			}
		}
	}
}
