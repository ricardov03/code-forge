package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each row and lane has its own cost, so refresh cannot swap rows or columns unnoticed.
var b1320FixtureSeconds = map[string]map[string]float64{
	"linux-race":   {"TestA": 1.11, "TestB": 2.12, "TestC": 3.13, "TestD": 4.14, "TestE": 5.15, "TestF": 6.16, "TestG": 7.17, "TestB1071Journey": 8.18},
	"linux-go1.22": {"TestA": 11.21, "TestB": 12.22, "TestC": 13.23, "TestD": 14.24, "TestE": 15.25, "TestF": 16.26, "TestG": 17.27, "TestB1071Journey": 18.28},
	"macos":        {"TestA": 21.31, "TestB": 22.32, "TestC": 23.33, "TestD": 24.34, "TestE": 25.35, "TestF": 26.36, "TestG": 27.37, "TestB1071Journey": 28.38},
}

// Raw JSON also exercises the base command, which does not yet know the new fields.
func b1320Records(t *testing.T, reduced bool) string {
	t.Helper()
	dir := t.TempDir()
	list := []string{"TestA", "TestB", "TestC", "TestD", "TestE", "TestF", "TestG", "TestB1071Journey"}
	for shard := 1; shard <= 5; shard++ {
		if reduced && shard > 2 {
			continue
		}
		for _, race := range []bool{true, false} {
			if race && shard > 2 || !race && reduced {
				continue
			}
			selected := []string{}
			if race {
				selected = []string{list[shard-1]}
				if reduced && shard == 1 {
					selected = append(selected, "TestB1071Journey")
				}
			} else {
				selected = []string{list[shard+1]}
				if shard == 5 {
					selected = append(selected, "TestB1071Journey")
				}
			}
			tests := []map[string]any{}
			for _, n := range selected {
				tests = append(tests, map[string]any{"test": n, "seconds": b1320FixtureSeconds["macos"][n], "result": "pass"})
			}
			r := map[string]any{"lane": "macos", "shard": shard, "of": 5, "reduced": reduced, "list": list, "selected": selected, "tests": tests, "race": race, "race_set": []string{"TestA", "TestB"}}
			b, _ := json.Marshal(r)
			b1318Write(t, filepath.Join(dir, fmt.Sprintf("macos-%d-%t.json", shard, race)), string(b))
		}
	}
	return dir
}
func b1320Mutate(t *testing.T, p string, fn func(map[string]any)) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]any
	if err = json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	fn(r)
	b, _ = json.Marshal(r)
	b1318Write(t, p, string(b))
}
func TestB1320CheckProvesParts(t *testing.T) {

	for _, red := range []bool{false, true} {
		args := []string{"--lane", "macos=5"}
		if red {
			args = []string{"--lane", "macos=2", "--reduced", "macos"}
		}
		dir := b1320Records(t, red)
		if code, log, _ := b1318Check(t, dir, args...); code != 0 {
			t.Fatalf("valid parts reduced=%t refused: %d %s", red, code, log)
		}
		for _, tc := range []struct{ kind, want string }{
			{"race-off", "TestA ran with race=false, race set=true"},
			{"lost", "lost test TestA"},
			{"doubled", "doubled test TestA"},
			{"failed", "TestA fail"},
			{"missing-shard", "macos: missing shard 2 in"},
			{"missing-part", "macos: missing shard 1 race part"},
			{"duplicate-part", "macos: duplicate shard 1 part 1/race"},
			{"different-set", "different race set"},
			{"not-listed", "race set test TestUnknown not listed"},
			{"plain-race", "TestA ran with race=false, race set=true"},
			{"extra-reduced", "unexpected reduced test TestC"},
			{"lost-journey", "macos: lost test TestB1071Journey across parts"},
		} {
			if red && tc.kind == "plain-race" || !red && (tc.kind == "extra-reduced" || tc.kind == "lost-journey") {
				continue
			}
			t.Run(fmt.Sprintf("%t/%s", red, tc.kind), func(t *testing.T) {
				dir := b1320Records(t, red)
				p := filepath.Join(dir, "macos-1-true.json")
				switch tc.kind {
				case "missing-shard":
					for _, kind := range []string{"true", "false"} {
						q := filepath.Join(dir, "macos-2-"+kind+".json")
						if _, err := os.Stat(q); err == nil {
							if err = os.Remove(q); err != nil {
								t.Fatal(err)
							}
						}
					}
				case "missing-part":
					if red {
						if err := os.Remove(p); err != nil {
							t.Fatal(err)
						}
					} else {
						if err := os.Remove(filepath.Join(dir, "macos-1-false.json")); err != nil {
							t.Fatal(err)
						}
					}
				case "duplicate-part":
					b, _ := os.ReadFile(p)
					b1318Write(t, filepath.Join(dir, "duplicate.json"), string(b))
				default:
					if tc.kind == "plain-race" {
						p = filepath.Join(dir, "macos-1-false.json")
					}
					b1320Mutate(t, p, func(r map[string]any) {
						tests := r["tests"].([]any)
						switch tc.kind {
						case "race-off":
							r["race"] = false
						case "lost":
							r["tests"] = []any{}
						case "doubled":
							r["tests"] = append(tests, tests[0])
						case "failed":
							tests[0].(map[string]any)["result"] = "fail"
						case "different-set":
							r["race_set"] = []string{"TestA"}
						case "not-listed":
							r["race_set"] = []string{"TestUnknown"}
						case "plain-race":
							r["selected"] = []string{"TestA"}
							r["tests"] = []map[string]any{{"test": "TestA", "seconds": 1, "result": "pass"}}
						case "extra-reduced":
							r["selected"] = append(r["selected"].([]any), "TestC")
							r["tests"] = append(tests, map[string]any{"test": "TestC", "seconds": 1, "result": "pass"})
						case "lost-journey":
							r["selected"] = []string{"TestA"}
							r["tests"] = tests[:1]
						}
					})
				}
				code, log, _ := b1318Check(t, dir, args...)
				want := tc.want
				if tc.kind == "missing-part" && !red {
					want = "macos: missing shard 1 plain part"
				}
				if code != 1 || !strings.Contains(log, want) {
					t.Fatalf("%s wrong refusal: code=%d want=%s %s", tc.kind, code, want, log)
				}
			})
		}
	}
	// Record the actual command mode, including an explicit -race=false override.
	for _, mode := range []string{"-race", "-race=false"} {
		dir := t.TempDir()
		list := filepath.Join(dir, "b1320-list.txt")
		b1318Write(t, list, "TestOne\n")
		out := filepath.Join(dir, "b1320-record.json")
		_, log := b1318Command(t, "", "record", "--lane", "macos", "--shard", "1", "--of", "5", "--list", list, "--race-list", list, "--out", out, "--", os.Args[0], "b1318-stream", mode)
		data, err := os.ReadFile(out)
		var r map[string]any
		if err != nil {
			t.Fatalf("record not written: %v %s", err, log)
		}
		if err = json.Unmarshal(data, &r); err != nil {
			t.Fatal(err)
		}
		if r["race"] != (mode == "-race") {
			t.Fatalf("command %s recorded race=%v", mode, r["race"])
		}
	}

}

func TestB1320RefreshReadsFiveJobs(t *testing.T) {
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
	out := filepath.Join(t.TempDir(), "b1320-times.tsv")
	code, log := b1318Command(t, "", "refresh", "--out", out, dir)
	b, _ := os.ReadFile(out)
	if code != 0 {
		t.Fatalf("five-job refresh refused: %d %s", code, log)
	}
	for _, n := range list {
		marker := "-"
		if n == "TestA" || n == "TestB" {
			marker = "yes"
		}
		want := fmt.Sprintf("%s\t%.2f\t%.2f\t%.2f\t%s\n", n, b1320FixtureSeconds["linux-race"][n], b1320FixtureSeconds["linux-go1.22"][n], b1320FixtureSeconds["macos"][n], marker)
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %q in %s", want, b)
		}
	}
}
