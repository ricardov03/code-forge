package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func b1339Fixture(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	records := b1319Records(t)
	log := filepath.Join(dir, "b1339-gh.log")
	gh := filepath.Join(dir, "gh")
	b1318Write(t, gh, `#!/bin/sh
printf '%s\n' "$*" >> "$B1339_LOG"
case "$*" in
 'run view 123 --json conclusion') printf '{"conclusion":"%s"}\n' "$B1339_CONCLUSION" ;;
 'run download 123 --pattern test-times-*-shard-* --dir '*) cp "$B1339_RECORDS"/*.json "$7/" ;;
 *) exit 9 ;;
esac
`)
	if err := os.Chmod(gh, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("B1339_LOG", log)
	t.Setenv("B1339_RECORDS", records)
	t.Setenv("B1339_CONCLUSION", "success")
	return filepath.Join(dir, "b1339-times.tsv"), filepath.Join(dir, "ci-shard-times.run"), log
}

func b1339Refresh(t *testing.T, times, source string) {
	t.Helper()
	if code, log := b1318Command(t, "", "refresh", "--out", times, "--run-out", source, "--run", "123"); code != 0 {
		t.Fatalf("refresh exit=%d: %s", code, log)
	}
}

func TestB1339RefreshWritesSourceRun(t *testing.T) {
	times, source, _ := b1339Fixture(t)
	// With a custom table path the default sidecar stays beside it.
	code, log := b1318Command(t, "", "refresh", "--out", times, "--run", "123")
	data, err := os.ReadFile(source)
	table, tableErr := os.ReadFile(times)
	if code != 0 || err != nil || string(data) != "123\n" || tableErr != nil || !strings.Contains(string(table), "TestA\t") {
		t.Fatalf("source=%q err=%v tableErr=%v exit=%d: %s", data, err, tableErr, code, log)
	}
	other := filepath.Join(filepath.Dir(times), "b1339-explicit.run")
	b1339Refresh(t, times, other)
	if data, err := os.ReadFile(other); err != nil || string(data) != "123\n" {
		t.Fatalf("explicit source=%q err=%v", data, err)
	}
	// Directory refresh must leave the source untouched.
	b1318Write(t, other, "KEEP\n")
	code, log = b1318Command(t, "", "refresh", "--out", times, "--run-out", other, os.Getenv("B1339_RECORDS"))
	data, err = os.ReadFile(other)
	if code != 0 || err != nil || string(data) != "KEEP\n" {
		t.Fatalf("directory source=%q err=%v exit=%d: %s", data, err, code, log)
	}
}

func TestB1339VerifyAcceptsRefreshedTable(t *testing.T) {
	times, source, ghlog := b1339Fixture(t)
	b1339Refresh(t, times, source)
	code, log := b1318Command(t, "", "verify", "--times", times, "--source", source)
	want := fmt.Sprintf("test-times: %s equals the refresh of run 123\n", times)
	if code != 0 || log != want {
		t.Fatalf("verify exit=%d log=%q want=%q", code, log, want)
	}
	callsBefore, err := os.ReadFile(ghlog)
	if err != nil {
		t.Fatal(err)
	}
	// Missing, empty and non-digit provenance must refuse before gh.
	for _, value := range []string{"", "12x\n", "123 456\n", "missing"} {
		if value == "missing" {
			if err := os.Remove(source); err != nil {
				t.Fatal(err)
			}
		} else {
			b1318Write(t, source, value)
		}
		code, log = b1318Command(t, "", "verify", "--times", times, "--source", source)
		callsAfter, err := os.ReadFile(ghlog)
		if err != nil || string(callsAfter) != string(callsBefore) {
			t.Fatalf("source %q called gh: before=%q after=%q err=%v", value, callsBefore, callsAfter, err)
		}
		if code != 1 || !strings.Contains(log, "no source run") {
			t.Fatalf("source %q exit=%d: %s", value, code, log)
		}
	}
}

func TestB1339VerifyRefusesHandEditedRow(t *testing.T) {
	times, source, _ := b1339Fixture(t)
	b1339Refresh(t, times, source)
	original, err := os.ReadFile(times)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(original), "\n"), "\n")
	row := strings.Split(lines[1], "\t")
	row[1] = "999.00"
	edited := append([]string(nil), lines...)
	edited[1] = strings.Join(row, "\t")
	for _, tc := range []struct {
		name, data string
		line       int
		test       string
	}{
		{"number", strings.Join(edited, "\n") + "\n", 2, "TestA"},
		{"missing", strings.Join(lines[:len(lines)-1], "\n") + "\n", len(lines), "TestG"},
		{"extra", string(original) + "TestZ\t1\t1\t1\t-\n", len(lines) + 1, "TestZ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b1318Write(t, times, tc.data)
			code, log := b1318Command(t, "", "verify", "--times", times, "--source", source)
			want := fmt.Sprintf("test-times: %s line %d (%s) differs from run 123; regenerate with cf-testtimes refresh --run 123\n", times, tc.line, tc.test)
			if code != 1 || log != want {
				t.Fatalf("verify exit=%d log=%q want=%q", code, log, want)
			}
		})
	}
}

func TestB1339VerifyRefusesRunNotGreen(t *testing.T) {
	times, source, ghlog := b1339Fixture(t)
	b1318Write(t, source, "123\n")
	t.Setenv("B1339_CONCLUSION", "failure")
	code, log := b1318Command(t, "", "verify", "--times", times, "--source", source)
	calls, _ := os.ReadFile(ghlog)
	if code != 1 || !strings.Contains(log, "123") || !strings.Contains(log, "failure") || string(calls) != "run view 123 --json conclusion\n" {
		t.Fatalf("verify exit=%d calls=%q: %s", code, calls, log)
	}
}

func TestB1339VerifyChangedSinceSkipsUnchanged(t *testing.T) {
	times, source, ghlog := b1339Fixture(t)
	dir := filepath.Dir(times)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=B1339", "GIT_AUTHOR_EMAIL=b1339@example.test", "GIT_COMMITTER_NAME=B1339", "GIT_COMMITTER_EMAIL=b1339@example.test")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("-c", "core.hooksPath=/dev/null", "commit", "--allow-empty", "-qm", "b1339 base")
	base := git("rev-parse", "HEAD")
	code, log := b1318Command(t, dir, "verify", "--times", times, "--source", source, "--changed-since", base)
	if code != 0 || log != "test-times: unchanged since "+base+", nothing to verify\n" {
		t.Fatalf("unchanged exit=%d: %s", code, log)
	}
	if data, err := os.ReadFile(ghlog); !os.IsNotExist(err) {
		t.Fatalf("unchanged called gh: %q err=%v", data, err)
	}
	b1339Refresh(t, times, source)
	git("add", filepath.Base(times), filepath.Base(source))
	git("-c", "core.hooksPath=/dev/null", "commit", "-qm", "b1339 times")
	code, log = b1318Command(t, dir, "verify", "--times", times, "--source", source, "--changed-since", base)
	if code != 0 || !strings.Contains(log, "equals the refresh of run 123") {
		t.Fatalf("changed exit=%d: %s", code, log)
	}
	calls, _ := os.ReadFile(ghlog)
	if !strings.Contains(string(calls), "run view 123 --json conclusion\n") {
		t.Fatalf("changed did not check run: %s", calls)
	}
	base = git("rev-parse", "HEAD")
	code, log = b1318Command(t, dir, "verify", "--times", times, "--source", source, "--changed-since", base)
	after, err := os.ReadFile(ghlog)
	if code != 0 || log != "test-times: unchanged since "+base+", nothing to verify\n" || err != nil || string(after) != string(calls) {
		t.Fatalf("tracked unchanged exit=%d calls=%q before=%q err=%v: %s", code, after, calls, err, log)
	}
}
