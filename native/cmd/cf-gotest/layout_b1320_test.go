package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
	"gopkg.in/yaml.v3"
)

type b1320Call struct {
	Args       []string
	Lane, Race string
}

// The fake Go driver runs the actual workflow shells and splitter, without running shards.
func TestMain(m *testing.M) {
	if os.Getenv("B1320_FAKE_GO") == "1" {
		os.Exit(b1320Go(os.Args[1:]))
	}
	os.Exit(m.Run())
}
func b1320Go(args []string) int {
	if len(args) == 0 {
		return 2
	}

	f, err := os.OpenFile(os.Getenv("B1320_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return 2
	}
	err = json.NewEncoder(f).Encode(b1320Call{Args: args, Lane: os.Getenv("TEST_LANE"), Race: os.Getenv("RACE")})
	_ = f.Close()
	if err != nil {
		return 2
	}

	if args[0] == "test" {
		for i, a := range args {
			if a == "-c" && i+2 < len(args) && args[i+1] == "-o" {
				exe, err := os.Executable()
				if err != nil {
					return 2
				}
				script := "#!/bin/sh\nB1320_FAKE_GO=1 exec '" + exe + "' b1320-lister \"$@\"\n"
				if err = os.WriteFile(args[i+2], []byte(script), 0755); err != nil {
					return 2
				}
				return 0
			}
		}
	}
	if args[0] == "b1320-lister" {
		if len(args) != 3 || args[1] != "-test.list" {
			return 2
		}
		re, err := regexp.Compile(args[2])
		if err != nil {
			return 2
		}
		for _, name := range strings.Fields(os.Getenv("B1320_NAMES")) {
			if re.MatchString(name) {
				fmt.Println(name)
			}
		}
		return 0
	}
	if args[0] == "run" && len(args) > 1 && args[1] == "./cmd/cf-testtimes" {
		if bin := os.Getenv("B1320_TIMES"); bin != "" {
			c := exec.Command(bin, args[2:]...)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return 1
			}
			return 0
		}
		for i, a := range args {
			if a == "--" {
				return b1320Go(args[i+2:])
			}
		}
		return 2
	}
	if args[0] == "run" && len(args) > 1 && args[1] == "./cmd/cf-gotest" {
		translated := []string{"test", "-json", "-b1321-simulated"}
		for i := 2; i < len(args); i++ {
			switch args[i] {
			case "--shards":
				i++
			case "--json":
			case "--count=1":
				translated = append(translated, "-count=1")
			case "--timeout":
				i++
				translated = append(translated, "-timeout", args[i])
			case "--run":
				i++
				translated = append(translated, "-run", args[i])
			default:
				translated = append(translated, args[i])
			}
		}
		translated = append(translated, "./cmd/code-forge-native")
		return b1320Go(translated)
	}
	names := strings.Fields(os.Getenv("B1320_NAMES"))
	if args[0] == "list" {
		fmt.Println("sample/cmd/code-forge-native\nsample/config\nsample/worker")
		return 0
	}
	for _, a := range args {
		if a == "-list" {
			fmt.Println(strings.Join(names, "\n"))
			return 0
		}
	}
	if args[0] != "test" {
		return 0
	}
	re := ""
	race := false
	for i, a := range args {
		if a == "-race" {
			race = true
		}
		if a == "-run" {
			re = args[i+1]
		}
	}
	if re != "" && os.Getenv("B1320_TIMES") != "" {
		r, err := regexp.Compile(re)
		if err != nil {
			return 2
		}
		for _, n := range names {
			if r.MatchString(n) {
				fmt.Printf("{\"Action\":\"run\",\"Package\":\"sample\",\"Test\":%q}\n{\"Action\":\"pass\",\"Package\":\"sample\",\"Test\":%q,\"Elapsed\":1}\n", n, n)
			}
		}
	}
	if (os.Getenv("B1320_FAIL") == "race" && race) || (os.Getenv("B1320_FAIL") == "plain" && !race && re != "") {
		return 1
	}
	return 0
}

type b1320Step struct {
	Run string
	If  any
	Env map[string]string
}
type b1320Job struct {
	RunsOn   string `yaml:"runs-on"`
	Env      map[string]string
	Steps    []b1320Step
	Strategy struct{ Matrix map[string]any }
}
type b1320Harness struct {
	root, log, times string
	names            []string
	race             map[string]bool
	jobs             map[string]b1320Job
}

func b1320HarnessNew(t *testing.T) *b1320Harness {
	t.Helper()
	h := &b1320Harness{root: t.TempDir(), race: map[string]bool{}, jobs: map[string]b1320Job{}}
	h.log = filepath.Join(h.root, "b1320-go.jsonl")
	for _, d := range []string{"scripts", "native/bin-ci/darwin-host", "bin"} {
		if err := os.MkdirAll(filepath.Join(h.root, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"ci-shards.sh", "ci-local.sh", "ci-shard-times.tsv"} {
		p := "../../../scripts/" + n
		if n == "ci-shards.sh" {
			p = b1319Script(t)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(h.root, "scripts", n), b, 0755); err != nil {
			t.Fatal(err)
		}
	}
	names, _, race := b1319Times(t, filepath.Join(h.root, "scripts/ci-shard-times.tsv"))
	h.names = names
	h.race = race
	b, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var w struct{ Jobs map[string]b1320Job }
	if err = yaml.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	h.jobs = w.Jobs
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(h.root, "bin/go"), []byte("#!/bin/sh\nB1320_FAKE_GO=1 exec '"+exe+"' \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(h.root, "native/bin-ci/darwin-host/code-forge-native"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	return h
}
func (h *b1320Harness) env(shard int, full bool) []string {
	matrix := fmt.Sprint(h.jobs["go-native-macos"].Strategy.Matrix["shard"])
	sets := regexp.MustCompile(`\[[0-9, ]+\]`).FindAllString(matrix, -1)
	n := 0
	if len(sets) == 2 {
		index := 1
		if full {
			index = 0
		}
		n = len(strings.Split(sets[index], ","))
	}
	env := append(os.Environ(), "PATH="+filepath.Join(h.root, "bin")+":/usr/bin:/bin", "B1320_LOG="+h.log, "B1320_NAMES="+strings.Join(h.names, " "), "B1320_TIMES="+h.times, "SHARD="+strconv.Itoa(shard), "JOBS="+strconv.Itoa(n), "RACE=", "TEST_LANE=", "MACOS_FULL=", "MACOS_SHARDS=", "CI_LOCAL_RECORDS=", "B1320_FAIL=", "TEST_PROCESSES=")
	for key, value := range h.jobs["go-native-macos"].Env {
		if key == "MACOS_FULL" {
			value = strconv.FormatBool(full)
		}

		env = append(env, key+"="+value)
	}
	return env
}
func (h *b1320Harness) shell(t *testing.T, script string, shard int, full bool, extra ...string) error {
	t.Helper()
	c := testexec.Command(t, "sh", "-eu", "-c", script)
	c.Dir = filepath.Join(h.root, "native")
	c.Env = append(h.env(shard, full), extra...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Logf("shard %d: %v %s", shard, err, out)
	}
	return err
}
func (h *b1320Harness) workflow(t *testing.T, shard int, full bool, fail string) error {
	t.Helper()
	j := h.jobs["go-native-macos"]
	var failed error
	for _, s := range j.Steps {
		if s.Run == "" {
			continue
		}
		cond := fmt.Sprint(s.If)
		if s.If == false || (failed != nil && !strings.Contains(cond, "!cancelled()") && !strings.Contains(cond, "always()") && !strings.Contains(cond, "failure()")) {
			continue
		}
		if strings.Contains(cond, "matrix.shard == 1") && shard != 1 {
			continue
		}
		if strings.Contains(cond, "matrix.shard == 5") && (shard != 5 || !full) {
			continue
		}
		env := []string{"B1320_FAIL=" + fail}
		for key, value := range s.Env {
			if value == "${{ matrix.shard }}" {
				value = strconv.Itoa(shard)
			}
			if value == "${{ strategy.job-total }}" {
				for _, v := range h.env(shard, full) {
					if strings.HasPrefix(v, "JOBS=") {
						value = strings.TrimPrefix(v, "JOBS=")
					}
				}
			}
			env = append(env, key+"="+value)
		}
		if err := h.shell(t, s.Run, shard, full, env...); err != nil {
			failed = err
		}
	}
	return failed
}
func (h *b1320Harness) calls(t *testing.T) []b1320Call {
	t.Helper()
	b, err := os.ReadFile(h.log)
	if err != nil {
		t.Fatal(err)
	}
	var calls []b1320Call
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var a b1320Call
		if err = json.Unmarshal([]byte(line), &a); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, a)
	}
	return calls
}
func (h *b1320Harness) assertCoverage(t *testing.T, full bool) {
	t.Helper()
	seen := map[string]int{}
	build, other := 0, 0
	for _, call := range h.calls(t) {
		a := call.Args
		if a[0] == "build" {
			if call.Lane != "macos" {
				t.Fatalf("native build TEST_LANE=%q want macos", call.Lane)
			}
			if len(a) == 2 && a[1] == "./..." {
				build++
			}
			continue
		}
		if a[0] == "list" && (call.Lane != "" || call.Race != "") {
			t.Fatalf("other package listing inherited TEST_LANE=%q RACE=%q", call.Lane, call.Race)
		}
		if a[0] != "test" {
			continue
		}
		listing := false
		for _, arg := range a {
			if arg == "-list" || arg == "-c" {
				listing = true
			}
		}
		if listing {
			if call.Lane != "macos" {
				t.Fatalf("native listing TEST_LANE=%q want macos", call.Lane)
			}
			continue
		}
		race, re := false, ""
		for i, s := range a {
			if s == "-race" {
				race = true
			}
			if s == "-run" {
				re = a[i+1]
			}
		}
		if re == "" {
			if call.Lane != "" || call.Race != "" {
				t.Fatalf("other packages inherited TEST_LANE=%q RACE=%q", call.Lane, call.Race)
			}
			other++
			if strings.Join(a, " ") != "test -count=1 -timeout 30m sample/config sample/worker" {
				t.Fatalf("other packages: %q", a)
			}
			continue
		}
		if call.Lane != "macos" {
			t.Fatalf("native test TEST_LANE=%q want macos: %v", call.Lane, a)
		}
		r, err := regexp.Compile(re)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range h.names {
			if r.MatchString(n) {
				seen[n]++
				want := h.race[n] || (!full && n == "TestB1071Journey")
				if race != want {
					t.Fatalf("%s race=%t want %t", n, race, want)
				}
			}
		}
	}
	if build != 1 || other != map[bool]int{true: 1, false: 0}[full] {
		t.Fatalf("build=%d other=%d full=%t", build, other, full)
	}
	for _, n := range h.names {
		want := 0
		if full || h.race[n] || n == "TestB1071Journey" {
			want = 1
		}
		if seen[n] != want {
			t.Fatalf("%s selected %d times want %d full=%t", n, seen[n], want, full)
		}
	}
}
func TestB1320FullLayoutRunsEverythingOnce(t *testing.T) {
	h := b1320HarnessNew(t)
	for i := 1; i <= 5; i++ {
		if err := h.workflow(t, i, true, ""); err != nil {
			t.Fatal(err)
		}
	}
	h.assertCoverage(t, true)
}
func TestB1320ReducedLayoutRunsRaceSet(t *testing.T) {
	h := b1320HarnessNew(t)
	for i := 1; i <= 2; i++ {
		if err := h.workflow(t, i, false, ""); err != nil {
			t.Fatal(err)
		}
	}
	h.assertCoverage(t, false)
}
func TestB1320FailedPartKeepsTheOther(t *testing.T) {
	for _, local := range []bool{false, true} {
		for _, part := range []string{"race", "plain"} {
			h := b1320HarnessNew(t)
			var err error
			if local {
				err = h.shell(t, "sh ../scripts/ci-local.sh shard 1", 1, true, "B1320_FAIL="+part)
			} else {
				err = h.workflow(t, 1, true, part)
			}
			if err == nil {
				t.Fatalf("local=%t failed %s accepted", local, part)
			}
			r, p := 0, 0
			for _, call := range h.calls(t) {
				a := call.Args
				if a[0] != "test" {
					continue
				}
				s := strings.Join(a, " ")
				if strings.Contains(s, "-run ") {
					if strings.Contains(s, "-race") {
						r++
					} else {
						p++
					}
				}
			}
			if r != 1 || p != 1 {
				t.Fatalf("local=%t failed=%s race calls=%d plain calls=%d", local, part, r, p)
			}
		}
	}
	for _, local := range []bool{false, true} {
		h := b1320HarnessNew(t)
		var err error
		if local {
			err = h.shell(t, "sh ../scripts/ci-local.sh shard 5", 5, true, "B1320_FAIL=plain")
		} else {
			err = h.workflow(t, 5, true, "plain")
		}
		if err == nil {
			t.Fatalf("local=%t shard 5 failure accepted", local)
		}
		other := 0
		for _, call := range h.calls(t) {
			args := call.Args
			if strings.Join(args, " ") == "test -count=1 -timeout 30m sample/config sample/worker" {
				other++
			}
		}
		if other != 1 {
			t.Fatalf("local=%t shard 5 other packages ran %d times after failure", local, other)
		}
	}

}
func TestB1320FiveJobsBalance(t *testing.T) {
	file := "../../../scripts/ci-shard-times.tsv"
	names, w, race := b1319Times(t, file)
	sets := b1319Sets(t, file, "macos", strings.Join(names, "\n"), "C", 5)
	loads := []int{4000, 4000, 0, 0, 36000}
	halves := []int{0, 0}
	seen := map[string]int{}
	for i, set := range sets {
		for _, n := range strings.Fields(set) {
			loads[i] += w[n][2]
			seen[n]++
			if race[n] {
				if i > 1 {
					t.Fatalf("race test %s on shard %d", n, i+1)
				}
				halves[i] += w[n][2]
			}
		}
	}
	total, heavy := 0, 0
	for _, v := range loads {
		total += v
		heavy = max(heavy, v)
	}
	t.Logf("planned hundredths=%v race halves=%v heaviest/mean=%.6f", loads, halves, float64(heavy*5)/float64(total))
	if heavy*5*100 > total*105 || max(halves[0], halves[1])*100 > min(halves[0], halves[1])*105 {
		t.Fatalf("unbalanced jobs=%v race=%v", loads, halves)
	}
	for _, n := range names {
		if seen[n] != 1 {
			t.Fatalf("%s count=%d", n, seen[n])
		}
	}
	var pinned [2]string
	for _, n := range []int{2, 5, 6} {
		extra := append(append([]string{}, names...), "TestB1320UnknownA", "TestB1320UnknownB")
		sets = b1319Sets(t, file, "macos", strings.Join(extra, "\n"), "C", n)
		for i := 0; i < 2; i++ {
			got := strings.Join(b1320Part(t, file, extra, i, n, "race"), "\n")
			if n == 2 {
				pinned[i] = got
			} else if got != pinned[i] {
				t.Fatalf("race half %d changed with N=%d", i, n)
			}
		}
		if n == 5 && len(b1320Part(t, file, extra, 2, n, "race")) != 0 {
			t.Fatal("plain shard has race tests")
		}

		var all []string
		for _, s := range sets {
			all = append(all, strings.Fields(s)...)
		}
		sort.Strings(all)
		sort.Strings(extra)
		if strings.Join(all, " ") != strings.Join(extra, " ") {
			t.Fatalf("N=%d lost unknown tests", n)
		}
	}
}
func TestB1320LocalShardsRunOnce(t *testing.T) {
	h := b1320HarnessNew(t)
	h.times = filepath.Join(h.root, "bin/cf-testtimes")
	c := testexec.Command(t, "go", "build", "-o", h.times, "../cf-testtimes")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build recorder: %v %s", err, out)
	}
	dir := filepath.Join(h.root, "b1320-records")
	for i := 1; i <= 6; i++ {
		if err := h.shell(t, fmt.Sprintf("sh ../scripts/ci-local.sh shard %d", i), i, true, "CI_LOCAL_RECORDS="+dir); err != nil {
			t.Fatal(err)
		}
	}
	h.assertCoverage(t, true)
	before := len(h.calls(t))
	if err := h.shell(t, "sh ../scripts/ci-local.sh other", 5, true, "RACE=-race"); err != nil {
		t.Fatal(err)
	}
	calls := h.calls(t)
	other := 0
	for _, call := range calls[before:] {
		if call.Lane != "" || call.Race != "" {
			t.Fatalf("standalone other inherited TEST_LANE=%q RACE=%q", call.Lane, call.Race)
		}
		if call.Args[0] == "test" {
			if strings.Join(call.Args, " ") != "test -count=1 -timeout 30m sample/config sample/worker" {
				t.Fatalf("standalone other ran unexpected tests: %v", call.Args)
			}
			other++
		}
	}
	if other != 1 {
		t.Fatalf("standalone other ran %d test calls, want 1", other)
	}
	c = testexec.Command(t, h.times, "check", "--lane", "macos=5", "--out", filepath.Join(h.root, "b1320-times.tsv"), dir)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("local records: %v %s", err, out)
	}
}

// b1320Part runs regex against a fake listing and returns its actual selected names.
func b1320Part(t *testing.T, file string, names []string, i, n int, part string) []string {
	t.Helper()
	h := b1320HarnessNew(t)
	h.names = names
	c := testexec.Command(t, "sh", b1319Script(t), "regex", strconv.Itoa(i), strconv.Itoa(n), part)
	c.Env = append(h.env(i+1, true), "CI_SHARD_TIMES="+file)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %d/%d: %v %s", part, i, n, err, out)
	}
	if strings.TrimSpace(string(out)) == "" {
		return nil
	}
	re, err := regexp.Compile(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, name := range names {
		if re.MatchString(name) {
			got = append(got, name)
		}
	}
	sort.Strings(got)
	return got
}

func TestB1320CheckReportsFixedWork(t *testing.T) {
	h := b1320HarnessNew(t)
	c := testexec.Command(t, "sh", filepath.Join(h.root, "scripts/ci-shards.sh"), "check", "6", "5")
	c.Dir = filepath.Join(h.root, "native/cmd/code-forge-native")
	if err := os.MkdirAll(c.Dir, 0755); err != nil {
		t.Fatal(err)
	}
	c.Dir = filepath.Join(h.root, "native")
	c.Env = h.env(1, true)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("check: %v %s", err, out)
	}
	re := regexp.MustCompile(`(?m)^macos heaviest/mean: ([0-9.]+)`)
	match := re.FindStringSubmatch(string(out))
	if len(match) != 2 {
		t.Fatalf("missing macos ratio: %s", out)
	}
	ratio, err := strconv.ParseFloat(match[1], 64)
	if err != nil || ratio > 1.05 {
		t.Fatalf("macos ratio=%s exceeds 1.05: %s", match[1], out)
	}
	totals := regexp.MustCompile(`(?m)^macos shard ([0-4]): [0-9]+ tests, ([0-9]+)\.([0-9]{2}) planned seconds \(includes ([0-9]+)\.([0-9]{2}) fixed\)$`).FindAllStringSubmatch(string(out), -1)
	if len(totals) != 5 {
		t.Fatalf("want five job totals including fixed work, got %d: %s", len(totals), out)
	}
	fixed := []int{4000, 4000, 0, 0, 36000}
	sum, heavy := 0, 0
	for _, row := range totals {
		index, _ := strconv.Atoi(row[1])
		seconds, _ := strconv.Atoi(row[2])
		hundredths, _ := strconv.Atoi(row[3])
		load := seconds*100 + hundredths
		seconds, _ = strconv.Atoi(row[4])
		hundredths, _ = strconv.Atoi(row[5])
		if seconds*100+hundredths != fixed[index] {
			t.Fatalf("shard %d fixed=%s.%s want %d hundredths", index, row[4], row[5], fixed[index])
		}
		sum += load
		heavy = max(heavy, load)
	}
	want := fmt.Sprintf("%.6f", float64(heavy*5)/float64(sum))
	if match[1] != want {
		t.Fatalf("printed ratio=%s want %s from job totals", match[1], want)
	}
	t.Logf("macos check ratio=%s, fixed hundredths=%v", match[1], fixed)
}
