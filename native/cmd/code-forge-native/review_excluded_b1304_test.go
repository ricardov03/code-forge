package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1304ExcludedFileSkippedInStagedReview(t *testing.T) {
	for _, normal := range []bool{true, false} {
		name := "batch"
		if !normal {
			name = "serial"
		}
		t.Run(name, func(t *testing.T) {
			f := b1235Setup(t)
			cfg := strings.Replace(b553Config, "review:\n", "review:\n  exclude: [npm-shrinkwrap.json]\n", 1)
			b460Write(t, filepath.Join(f.repo, ".code-forge.yml"), cfg)
			f.mustGit(t, f.repo, "add", ".code-forge.yml")
			f.mustGit(t, f.repo, "commit", "-qm", "configure excluded lock file")
			f.stage(t, "npm-shrinkwrap.json", "{\"lockfileVersion\":3}\n")
			if normal {
				f.stage(t, "src/a.txt", "hello\nB1304\nthree\n")
			}
			code, text := f.call(t, f.repo, "review", "--staged", "--json", "--max", "300")
			if code != 0 {
				t.Fatalf("excluded lock file must not refuse staged review: exit=%d\n%s", code, text)
			}
			var result struct {
				OK      bool `json:"ok"`
				Files   []struct{ File, Result string }
				Skipped []struct{ File, Reason string }
				Totals  struct{ Files, Approved, Unavailable int }
			}
			if err := json.Unmarshal([]byte(b1304ResultLine(text)), &result); err != nil {
				t.Fatal(err, text)
			}
			want := 0
			if normal {
				want = 1
			}
			if !result.OK || len(result.Skipped) != 1 || result.Skipped[0].File != "npm-shrinkwrap.json" || result.Skipped[0].Reason != "review.exclude npm-shrinkwrap.json" || len(result.Files) != want || result.Totals.Files != want || result.Totals.Approved != want || result.Totals.Unavailable != 0 {
				t.Fatalf("excluded file must appear only in skipped; normal file approved: %+v\n%s", result, text)
			}
			if normal && (result.Files[0].File != "src/a.txt" || result.Files[0].Result != "approved") {
				t.Fatalf("normal file not approved: %+v", result.Files)
			}
			if calls := len(f.callPackets(t)); calls != want {
				t.Fatalf("reviewer calls=%d, want %d (lock file never reviewed)", calls, want)
			}
			if !strings.Contains(text, "skipped npm-shrinkwrap.json (review.exclude npm-shrinkwrap.json)") {
				t.Fatalf("missing skipped note:\n%s", text)
			}
		})
	}
}

func TestB1304NoTicketAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, answer, reason string
		code                 int
	}{
		{"excluded_reason", `{"status":"excluded","reason":"review.exclude *.lock"}`, "review.exclude *.lock", 0},
		{"excluded_rule", `{"status":"excluded","rule":"*.lock"}`, "review.exclude *.lock", 0},
		{"refused", `{"status":"refused","reason":"blocked"}`, "blocked", 1},
		{"missing", ``, "not queued", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			self := filepath.Join(dir, "b1304-child")
			b460Write(t, self, "#!/bin/sh\ncase \"$1\" in review-file) printf '%s\\n' '"+tc.answer+"';; esac\n")
			if err := os.Chmod(self, 0755); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			oldOut, oldErr := safeStdout, safeStderr
			safeStdout, safeStderr = &stdout, &stderr
			defer func() { safeStdout, safeStderr = oldOut, oldErr }()
			out := &runOut{}
			code := rvfRun(rvfInput{home: dir, root: dir, cwd: dir, base: strings.Repeat("a", 40), files: []string{"app.lock"}, json: true, keepRun: true, reuse: true, runID: "r-b1304", tmp: dir, self: self, maxS: 10}, out)
			if code != tc.code || !strings.Contains(stdout.String(), tc.reason) {
				t.Fatalf("no-ticket %s: code=%d, want %d; stdout=%s stderr=%s", tc.name, code, tc.code, stdout.String(), stderr.String())
			}
			if tc.code == 0 && (!strings.Contains(stdout.String(), `"files":[]`) || !strings.Contains(stdout.String(), `"skipped":[{"file":"app.lock","reason":"`+tc.reason+`"}]`)) {
				t.Fatalf("excluded answer must be skipped: %s", stdout.String())
			}
			if tc.code == 1 && !strings.Contains(stdout.String(), `"result":"unavailable"`) {
				t.Fatalf("other no-ticket answer must fail closed: %s", stdout.String())
			}
		})
	}
}

func b1304ResultLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "{") && strings.Contains(line, `"ok":`) {
			return line
		}
	}
	return ""
}

func TestB1304ExcludedFilePassesPrePush(t *testing.T) {
	f, remote := b1237Setup(t)
	cfg := strings.Replace(b553Config, "review:\n", "review:\n  exclude: [npm-shrinkwrap.json]\n", 1)
	f.stage(t, ".code-forge.yml", cfg)
	f.mustGit(t, f.repo, "commit", "-qm", "configure excluded lock file")
	f.mustGit(t, f.repo, "push", "-q", "origin", "main")
	f.cf(t, "hook", "install", "--pre-push", "--max", "300")
	f.stage(t, "npm-shrinkwrap.json", "{\"lockfileVersion\":3}\n")
	f.stage(t, "src/a.txt", "hello\nB1304 push\nthree\n")
	f.mustGit(t, f.repo, "commit", "-qm", "lock file and normal file")
	want := f.mustGit(t, f.repo, "rev-parse", "HEAD")
	if code, text := f.git(t, f.repo, "push", "origin", "main"); code != 0 {
		t.Fatalf("excluded lock file must not refuse pre-push: exit=%d\n%s", code, text)
	}
	if got := f.remoteMain(t, remote); got != want {
		t.Fatalf("remote tip=%s, want %s", got, want)
	}
	if packets := f.callPackets(t); len(packets) != 1 || !strings.Contains(packets[0], "\nfile: src/a.txt\n") {
		t.Fatalf("want exactly one normal-file review: %v", packets)
	}
}
