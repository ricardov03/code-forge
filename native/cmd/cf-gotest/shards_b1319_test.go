package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

const b1319Header = "test\tlinux-race\tlinux-go1.22\tmacos\tmacos-race\n"
const b1319Small = b1319Header + "TestA\t9.00\t9.00\t9.00\t-\nTestB\t8.00\t8.00\t8.00\tyes\nTestC\t7.00\t7.00\t7.00\t-\nTestD\t6.00\t6.00\t6.00\t-\n"

func b1319File(t *testing.T, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "b1319-times.tsv")
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func b1319Script(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("B1319_SCRIPT"); p != "" {
		return p
	}
	p, err := filepath.Abs("../../../scripts/ci-shards.sh")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var b1319PickSlots = make(chan struct{}, 8)

func b1319Pick(t *testing.T, file, lane, names, locale string, i, n int) (string, error) {
	t.Helper()
	b1319PickSlots <- struct{}{}
	defer func() { <-b1319PickSlots }()
	shell := os.Getenv("B1319_SH")
	if shell == "" {
		shell = "sh"
	}
	cmd := testexec.Command(t, shell, b1319Script(t), "pick", strconv.Itoa(i), strconv.Itoa(n))
	cmd.Env = append(os.Environ(), "CI_SHARD_TIMES="+file, "TEST_LANE="+lane, "LC_ALL="+locale)
	cmd.Stdin = strings.NewReader(names)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
func b1319Sets(t *testing.T, file, lane, names, locale string, n int) []string {
	t.Helper()
	sets := make([]string, n)
	errs := make([]error, n)
	// Keep the full coverage matrix; b1319Pick caps concurrent shells at eight.
	var pending sync.WaitGroup
	for i := 0; i < n; i++ {
		pending.Add(1)
		go func(i int) {
			defer pending.Done()
			sets[i], errs[i] = b1319Pick(t, file, lane, names, locale, i, n)
		}(i)
	}
	pending.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("%s shard %d/%d: %v %s", lane, i, n, err, sets[i])
		}
	}
	return sets
}
func TestB1319SplitIsDeterministic(t *testing.T) {
	file := b1319File(t, b1319Small)
	names := "TestA\nTestB\nTestC\nTestD\n"
	for _, tc := range []struct {
		lane string
		want []string
	}{
		{"linux-race", []string{"TestA\nTestD\n", "TestB\nTestC\n"}},
		{"linux-go1.22", []string{"TestA\nTestD\n", "TestB\nTestC\n"}},
		{"", []string{"TestA\nTestD\n", "TestB\nTestC\n"}},
		{"macos", []string{"TestB\n", "TestA\nTestC\nTestD\n"}},
	} {
		got := b1319Sets(t, file, tc.lane, names, "C", 2)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Fatalf("lane %q: shards %q, want %q", tc.lane, got, tc.want)
		}
		lines := strings.Split(strings.TrimSpace(b1319Small), "\n")
		sort.Sort(sort.Reverse(sort.StringSlice(lines[1:])))
		shuffled := b1319File(t, strings.Join(lines, "\n")+"\n")
		again := b1319Sets(t, shuffled, tc.lane, "TestD\nTestB\nTestA\nTestC\n", "en_US.UTF-8", 2)
		if fmt.Sprint(got) != fmt.Sprint(again) {
			t.Fatalf("order/locale changed %q to %q", got, again)
		}
	}
	// Equal fallback weights make the C name order decide the split by hand:
	// TestAC, TestA_b, TestAb, TestB alternate between shards 0 and 1.
	localeFile := b1319File(t, b1319Header)
	for _, lane := range []string{"linux-race", "linux-go1.22", "", "macos"} {
		for _, locale := range []string{"C", "en_US.UTF-8"} {
			got := b1319Sets(t, localeFile, lane, "TestAb\nTestAC\nTestA_b\nTestB\n", locale, 2)
			want := []string{"TestAC\nTestAb\n", "TestA_b\nTestB\n"}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("equal weights lane %q locale %q: shards %q, want %q", lane, locale, got, want)
			}
		}
	}
	// Lower median is 7.00, including entries for removed tests; '-' uses it too.
	median := b1319File(t, b1319Small+"TestE\t-\t-\t-\t-\n")
	for _, unknown := range []string{"TestE", "TestZ"} {
		if got := b1319Sets(t, median, "", "TestA\nTestB\nTestC\n"+unknown+"\n", "C", 2); fmt.Sprint(got) != fmt.Sprint([]string{"TestA\n" + unknown + "\n", "TestB\nTestC\n"}) {
			t.Fatalf("lower median fallback for %s: %q", unknown, got)
		}
	}
}
func TestB1319SplitCoversEveryTestOnce(t *testing.T) {
	started := time.Now()
	t.Cleanup(func() { t.Logf("full coverage matrix elapsed=%s", time.Since(started)) })
	files := []struct{ name, file string }{
		{"empty", b1319File(t, "")},
		{"header", b1319File(t, b1319Header)},
		{"small", b1319File(t, b1319Small+"TestRemoved\t2.00\t-\t1.00\tyes\n")},
	}
	files = append(files, b1319TimesFiles(t)...)
	for _, tc := range files {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			names := []string{"TestA", "TestB", "TestC", "TestD", "TestUnknown", "TestZ", "ExampleA", "FuzzB"}
			if tc.name == "committed" || tc.name == "refreshed" {
				listed, _, _ := b1319Times(t, tc.file)
				names = append(names, listed...)
				// Future refreshes may add one of the synthetic names above.
				sort.Strings(names)
				distinct := names[:0]
				for _, name := range names {
					if len(distinct) == 0 || distinct[len(distinct)-1] != name {
						distinct = append(distinct, name)
					}
				}
				names = distinct
			}
			for _, lane := range []string{"linux-race", "linux-go1.22", "macos"} {
				for _, n := range []int{1, 2, 5, 6, 7} {
					sets := b1319Sets(t, tc.file, lane, strings.Join(names, "\n")+"\n", "C", n)
					seen := map[string]int{}
					for i, s := range sets {
						fields := strings.Fields(s)
						if !sort.StringsAreSorted(fields) {
							t.Fatalf("unsorted shard %d: %q", i, s)
						}
						for _, name := range fields {
							seen[name]++
						}
					}
					if len(seen) != len(names) {
						t.Fatalf("%s N=%d union has %d names, want %d", lane, n, len(seen), len(names))
					}
					for _, name := range names {
						if seen[name] != 1 {
							t.Fatalf("%s N=%d %s count=%d", lane, n, name, seen[name])
						}
					}
					if tc.name == "empty" || tc.name == "header" {
						ordered := append([]string(nil), names...)
						sort.Strings(ordered)
						for i, s := range sets {
							want := []string{}
							for k, name := range ordered {
								if k%n == i {
									want = append(want, name)
								}
							}
							if strings.Join(strings.Fields(s), ",") != strings.Join(want, ",") {
								t.Fatalf("empty file %s N=%d shard %d: %q want %v", lane, n, i, s, want)
							}
						}
					}
				}
			}
		})
	}
}
func b1319TimesFiles(t *testing.T) []struct{ name, file string } {
	t.Helper()
	path, err := filepath.Abs("../../../scripts/ci-shard-times.tsv")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")[1:]
	// Refresh adds a marked front row and an unmarked middle row, and removes a row.
	known := map[string]bool{}
	for _, row := range rows {
		known[strings.Fields(row)[0]] = true
	}
	front := b1319UnusedName("TestAAANew", known)
	middle := b1319UnusedName(strings.Fields(rows[len(rows)/2])[0]+"_B1319Refresh", known)
	rows = append(rows[:1], rows[2:]...)
	rows = append(rows, front+"\t0.10\t0.10\t0.10\tyes", middle+"\t0.10\t0.10\t0.10\t-")
	sort.Strings(rows)
	refreshed := b1319File(t, b1319Header+strings.Join(rows, "\n")+"\n")
	return []struct{ name, file string }{{"committed", path}, {"refreshed", refreshed}}
}
func b1319UnusedName(prefix string, known map[string]bool) string {
	for known[prefix] {
		prefix += "0"
	}
	return prefix
}
func b1319Times(t *testing.T, path string) ([]string, map[string][]int, map[string]bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	weights := map[string][]int{}
	race := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) != 5 {
			t.Fatalf("bad row %q", line)
		}
		names = append(names, f[0])
		race[f[0]] = f[4] == "yes"
		for _, v := range f[1:4] {
			if v == "-" {
				weights[f[0]] = append(weights[f[0]], 0)
				continue
			}
			x, err := strconv.ParseFloat(v, 64)
			if err != nil {
				t.Fatal(err)
			}
			weights[f[0]] = append(weights[f[0]], max(1, int(x*100+0.5)))
		}
	}
	return names, weights, race
}
func TestB1319CommittedTimesBalanceShards(t *testing.T) {
	for _, tc := range b1319TimesFiles(t) {
		t.Run(tc.name, func(t *testing.T) { b1319BalanceShards(t, tc.file) })
	}
}
func b1319BalanceShards(t *testing.T, file string) {
	t.Helper()
	names, weights, _ := b1319Times(t, file)
	for col, lane := range []string{"linux-race", "linux-go1.22", "macos"} {
		listed := []string{}
		for _, name := range names {
			if weights[name][col] > 0 {
				listed = append(listed, name)
			}
		}
		sets := b1319Sets(t, file, lane, strings.Join(listed, "\n")+"\n", "C", 6)
		start := 0
		if lane == "macos" {
			start = 1
		}
		total, heavy, largest := 0, 0, 0
		loads := []int{}
		for _, s := range sets[start:] {
			sum := 0
			for _, name := range strings.Fields(s) {
				w := weights[name][col]
				sum += w
				largest = max(largest, w)
			}
			loads = append(loads, sum)
			total += sum
			heavy = max(heavy, sum)
		}
		t.Logf("%s planned hundredths=%v heaviest/mean=%.6f", lane, loads, float64(heavy*(6-start))/float64(total))
		if total == 0 {
			t.Fatalf("%s loads=%v have zero total weight", lane, loads)
		}
		if largest*(6-start)*100 > total*110 {
			if heavy > largest {
				t.Fatalf("%s loads=%v exceed dominant test weight %d", lane, loads, largest)
			}
		} else if heavy*(6-start)*100 > total*110 {
			t.Fatalf("%s loads=%v exceed 1.10 mean", lane, loads)
		}
	}
}
func TestB1319MacRaceSetStaysPinned(t *testing.T) {
	for _, tc := range b1319TimesFiles(t) {
		t.Run(tc.name, func(t *testing.T) { b1319MacRaceSet(t, tc.file) })
	}
}
func b1319MacRaceSet(t *testing.T, file string) {
	t.Helper()
	names, weights, race := b1319Times(t, file)
	macNames, wantKnown := []string{}, []string{}
	for _, name := range names {
		if weights[name][2] > 0 {
			macNames = append(macNames, name)
			if race[name] {
				wantKnown = append(wantKnown, name)
			}
		}
	}
	// Unknown names sort before, within and after the listed macOS tests.
	middle := "TestM"
	if len(macNames) > 0 {
		middle = macNames[len(macNames)/2]
	}
	unknown := []string{"ExampleAAAA_B1319UnknownA", "ExampleAAAA_B1319UnknownB",
		middle + "_B1319UnknownA", middle + "_B1319UnknownB", middle + "_B1319UnknownC",
		"TestZZZZ_B1319UnknownA", "TestZZZZ_B1319UnknownB"}
	known := map[string]bool{}
	for _, name := range names {
		known[name] = true
	}
	for i, name := range unknown {
		unknown[i] = b1319UnusedName(name, known)
	}
	for _, extra := range [][]string{nil, unknown} {
		listed := append(append([]string(nil), macNames...), extra...)
		got, err := b1319Pick(t, file, "macos", strings.Join(listed, "\n")+"\n", "C", 0, 6)
		if err != nil {
			t.Fatal(err, got)
		}
		want := append([]string(nil), wantKnown...)
		ordered := append([]string(nil), extra...)
		sort.Strings(ordered)
		for i, name := range ordered {
			if i%6 == 0 {
				want = append(want, name)
			}
		}
		sort.Strings(want)
		if strings.Join(strings.Fields(got), "\n") != strings.Join(want, "\n") {
			t.Fatalf("race set with %d unknowns: got %q (%d names), want %q (%d names)", len(extra), got, len(strings.Fields(got)), want, len(want))
		}
	}
}
func TestB1319UnknownMacRaceSetUsesOldRoundRobin(t *testing.T) {
	file := b1319File(t, b1319Small)
	names := []string{}
	for i := 0; i < 13; i++ {
		names = append(names, fmt.Sprintf("TestUnknown%02d", i))
	}
	// Deliberately unsorted input; all names are absent from this synthetic file.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	got, err := b1319Pick(t, file, "macos", strings.Join(names, "\n")+"\n", "C", 0, 6)
	if err != nil {
		t.Fatal(err, got)
	}
	if want := "TestUnknown00\nTestUnknown06\nTestUnknown12\n"; got != want {
		t.Fatalf("unknown race set = %q, want old round-robin shard 1 %q", got, want)
	}
}
func TestB1319SplitRefusesBadInput(t *testing.T) {
	for _, tc := range []struct{ data, lane, want string }{
		{b1319Small, "unknown", "TEST_LANE"}, {"MISSING", "macos", "line 0"},
		{b1319Header + "TestA\t1.00\t2.00\t3.00\n", "", "line 2"},
		{b1319Header + "TestA\tno\t2.00\t3.00\t-\n", "", "line 2"},
		{b1319Header + "TestA\t1.00\t2.00\t3.00\tbad\n", "", "line 2"},
		{b1319Small + "TestA\t1.00\t2.00\t3.00\t-\n", "", "line 6"},
		{"wrong\theader\n", "", "line 1"},
		{"TestA\t1.00\t2.00\t3.00\t-\n", "", "line 1"},
	} {
		file := b1319File(t, tc.data)
		if tc.data == "MISSING" {
			file += ".absent"
		}
		out, err := b1319Pick(t, file, tc.lane, "TestA\n", "C", 0, 1)
		if err == nil || !strings.Contains(out, tc.want) {
			t.Fatalf("accepted bad input %q lane=%s: %v %s", tc.data, tc.lane, err, out)
		}
	}
}
func TestB1319LocalMacShardsUseRaceSet(t *testing.T) {
	// Copy the real scripts into a fixture so shard 1's build never writes into the checkout.
	root := t.TempDir()
	for _, d := range []string{"scripts", "native/bin-ci/darwin-host", "bin"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"ci-local.sh", "ci-shards.sh"} {
		data, err := os.ReadFile("../../../scripts/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "scripts", name), data, 0755); err != nil {
			t.Fatal(err)
		}
	}
	file := b1319File(t, b1319Small+"TestE\t1.00\t1.00\t1.00\tyes\nTestF\t1.00\t1.00\t1.00\t-\nTestG\t1.00\t1.00\t1.00\t-\nTestH\t1.00\t1.00\t1.00\t-\n")
	log := filepath.Join(root, "b1319-runs")
	fake := `#!/bin/sh
case "$*" in *-list*) printf 'TestA\nTestB\nTestC\nTestD\nTestE\nTestF\nTestG\nTestH\n';; test*) printf '%s\n' "$*" >> "$B1319_LOG";; esac
`
	if err := os.WriteFile(filepath.Join(root, "bin/go"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "native/bin-ci/darwin-host/code-forge-native"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for i := 1; i <= 6; i++ {
		cmd := testexec.Command(t, "sh", filepath.Join(root, "scripts/ci-local.sh"), "shard", strconv.Itoa(i))
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":/usr/bin:/bin", "CI_SHARD_TIMES="+file, "TEST_LANE=linux-race", "B1319_LOG="+log)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("shard %d: %v %s", i, err, out)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.Contains(line, "-race") != (i == 0) {
			t.Fatalf("race flag on shard %d: %s", i+1, line)
		}
		_, re, _ := strings.Cut(line, "-run ")
		re, _, _ = strings.Cut(re, " ./")
		re = strings.TrimSuffix(re, "|^TestB1071Journey$")
		names := strings.Split(strings.TrimSuffix(strings.TrimPrefix(re, "^("), ")$"), "|")
		if i == 0 && strings.Join(names, ",") != "TestB,TestE" {
			t.Fatalf("local race set=%v want TestB,TestE", names)
		}
		for _, name := range names {
			seen[name]++
		}
	}
	if len(seen) != 8 {
		t.Fatalf("local union=%v", seen)
	}
	for name, count := range seen {
		if count != 1 {
			t.Fatalf("%s count=%d", name, count)
		}
	}
	if bytes.Count(data, []byte("-run ")) != 6 {
		t.Fatalf("wanted six shard executions: %s", data)
	}
}
