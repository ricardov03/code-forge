package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func b1319Records(t *testing.T) string {
	t.Helper()
	dir := b1320Records(t, false)
	list := []string{"TestA", "TestB", "TestC", "TestD", "TestE", "TestF", "TestG", "TestB1071Journey"}
	for _, lane := range []string{"linux-race", "linux-go1.22"} {
		for i := 1; i <= 6; i++ {
			selected := []string{list[i-1]}
			if i == 6 {
				selected = list[5:]
			}
			var tests []string
			for _, n := range selected {
				tests = append(tests, b1318Entry(n, b1320FixtureSeconds[lane][n], "pass"))
			}
			b1318Record(t, dir, lane, i, 6, false, list, selected, "["+strings.Join(tests, ",")+"]")
		}
	}
	return dir
}
func TestB1319RefreshWritesTimesFile(t *testing.T) {
	dir := b1319Records(t)
	out := filepath.Join(t.TempDir(), "b1319-times.tsv")
	want := "test\tlinux-race\tlinux-go1.22\tmacos\tmacos-race\n"
	for _, n := range []string{"TestA", "TestB", "TestB1071Journey", "TestC", "TestD", "TestE", "TestF", "TestG"} {
		mark := "-"
		if n == "TestA" || n == "TestB" {
			mark = "yes"
		}
		want += fmt.Sprintf("%s\t%.2f\t%.2f\t%.2f\t%s\n", n, b1320FixtureSeconds["linux-race"][n], b1320FixtureSeconds["linux-go1.22"][n], b1320FixtureSeconds["macos"][n], mark)
	}
	for i := 0; i < 2; i++ {
		code, log := b1318Command(t, "", "refresh", "--out", out, dir)
		data, err := os.ReadFile(out)
		if code != 0 || err != nil || string(data) != want {
			t.Fatalf("refresh %d exit=%d err=%v data=%s log=%s", i, code, err, data, log)
		}
	}
	// Exercise missing lane values and skipped results without relaxing full-lane coverage.
	p := filepath.Join(dir, "linux-race-6.json")
	data, _ := os.ReadFile(p)
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	r.List = append(r.List[:7], "TestOnlyLinux")
	r.Selected = []string{"TestF", "TestG", "TestOnlyLinux"}
	r.Tests = []testTime{{"TestF", b1320FixtureSeconds["linux-race"]["TestF"], "pass"}, {"TestG", b1320FixtureSeconds["linux-race"]["TestG"], "pass"}, {"TestOnlyLinux", 0, "skip"}}
	data, _ = json.Marshal(r)
	b1318Write(t, p, string(data))
	for i := 1; i < 6; i++ {
		p := filepath.Join(dir, fmt.Sprintf("linux-race-%d.json", i))
		data, _ := os.ReadFile(p)
		data = []byte(strings.ReplaceAll(string(data), "TestB1071Journey", "TestOnlyLinux"))
		b1318Write(t, p, string(data))
	}
	code, log := b1318Command(t, "", "refresh", "--out", out, dir)
	data, _ = os.ReadFile(out)
	if code != 0 || !strings.Contains(string(data), "TestOnlyLinux\t0.00\t-\t-\t-\n") || !strings.Contains(string(data), fmt.Sprintf("TestB1071Journey\t-\t%.2f\t%.2f\t-\n", b1320FixtureSeconds["linux-go1.22"]["TestB1071Journey"], b1320FixtureSeconds["macos"]["TestB1071Journey"])) {
		t.Fatalf("lane-specific refresh exit=%d %s %s", code, log, data)
	}
	// Fake gh proves exact download args and that the owned temporary download is removed.
	bin := t.TempDir()
	ghlog := filepath.Join(bin, "b1319-gh-log")
	b1318Write(t, filepath.Join(bin, "gh"), `#!/bin/sh
printf '%s\n' "$@" > "$B1319_GH_LOG"
[ "$1 $2 $3 $4 $5 $6" = 'run download 123 --pattern test-times-*-shard-* --dir' ] || exit 9
cp "$B1319_RECORDS"/*.json "$7/"
`)
	if err := os.Chmod(filepath.Join(bin, "gh"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("B1319_GH_LOG", ghlog)
	t.Setenv("B1319_RECORDS", dir)
	before, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	b1318Write(t, out, "STALE BYTES\n")
	code, log = b1318Command(t, "", "refresh", "--out", out, "--run", "123")
	data, err = os.ReadFile(out)
	if code != 0 || err != nil || string(data) != string(before) {
		t.Fatalf("download refresh exit=%d err=%v data=%q want=%q %s", code, err, data, before, log)
	}
	args, err := os.ReadFile(ghlog)
	if err != nil {
		t.Fatal(err)
	}
	download := strings.TrimSpace(strings.Split(string(args), "\n")[6])
	if _, err := os.Stat(download); !os.IsNotExist(err) {
		t.Fatalf("download directory not removed: %s %v", download, err)
	}
	if code, log := b1318Command(t, "", "refresh", "--out", out, "--run", "123", dir); code == 0 || !strings.Contains(log, "either --run") {
		t.Fatalf("ambiguous input accepted: %d %s", code, log)
	}
}
func TestB1319RefreshRefusesIncompleteRun(t *testing.T) {
	for _, kind := range []string{"lost", "doubled", "failed", "incomplete", "missing-shard", "reduced", "failure-metadata", "duplicate-shard", "bad-json"} {
		t.Run(kind, func(t *testing.T) {
			dir := b1319Records(t)
			out := filepath.Join(t.TempDir(), "b1319-old.tsv")
			b1318Write(t, out, "OLD BYTES\n")
			p := filepath.Join(dir, "macos-1-true.json")
			data, _ := os.ReadFile(p)
			var r record
			if err := json.Unmarshal(data, &r); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "lost":
				r.Tests = []testTime{}
			case "doubled":
				r.Tests = append(r.Tests, r.Tests[0])
			case "failed":
				r.Tests[0].Result = "fail"
			case "incomplete":
				r.Tests[0].Result = "incomplete"
			case "reduced":
				r.Reduced = true
			case "failure-metadata":
				r.Failure = "package race"
			}
			data, _ = json.Marshal(r)
			b1318Write(t, p, string(data))
			if kind == "missing-shard" {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "duplicate-shard" {
				b1318Write(t, filepath.Join(dir, "duplicate.json"), string(data))
			}
			if kind == "bad-json" {
				b1318Write(t, p, "{")
			}
			code, log := b1318Command(t, "", "refresh", "--out", out, dir)
			data, err := os.ReadFile(out)
			if code == 0 || err != nil || string(data) != "OLD BYTES\n" {
				t.Fatalf("%s exit=%d err=%v data=%q %s", kind, code, err, data, log)
			}
			if !strings.Contains(log, "macos") && !strings.Contains(log, p) {
				t.Fatalf("refusal lacks record identity: %s", log)
			}
		})
	}
}
