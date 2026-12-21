// cf-testtimes records the existing CI test run and checks its coverage across shards.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type testTime struct {
	Test    string  `json:"test"`
	Seconds float64 `json:"seconds"`
	Result  string  `json:"result"`
}
type record struct {
	Race     bool       `json:"race"`
	RaceSet  []string   `json:"race_set,omitempty"`
	Lane     string     `json:"lane"`
	Shard    int        `json:"shard"`
	Of       int        `json:"of"`
	Reduced  bool       `json:"reduced"`
	List     []string   `json:"list"`
	Selected []string   `json:"selected"`
	Tests    []testTime `json:"tests"`
	Failure  string     `json:"failure,omitempty"`
}
type event struct {
	Action, Package, Test, Output string
	Elapsed                       float64
}
type stringsFlag []string

func (s *stringsFlag) String() string     { return strings.Join(*s, ",") }
func (s *stringsFlag) Set(v string) error { *s = append(*s, v); return nil }
func main()                               { os.Exit(run(os.Args[1:])) }
func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: cf-testtimes record|check|refresh|verify")
		return 2
	}
	var err error
	switch args[0] {
	case "record":
		err = recordCommand(args[1:])
	case "check":
		err = checkCommand(args[1:])
	case "verify":
		err = verifyCommand(args[1:])
	case "refresh":
		err = refreshCommand(args[1:])
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "test-times:", err)
		var e *exec.ExitError
		if errors.As(err, &e) && e.ExitCode() > 0 {
			return e.ExitCode()
		}
		return 1
	}
	return 0
}

// Only the first component of each Go -run alternative selects top-level tests.
// Slashes and bars inside character classes, parentheses or escapes are regex literals.
func selection(args []string, names []string) ([]string, error) {
	pattern := ""
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, value, equal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name != "run" && name != "test.run" {
			continue
		}
		if equal {
			pattern = value
		} else {
			if i+1 >= len(args) {
				return nil, errors.New("-run needs a regex")
			}
			pattern = args[i+1]
		}
	}
	alternatives := []string{}
	start, firstSlash, brackets, parens := 0, -1, 0, 0
	appendAlternative := func(end int) {
		if firstSlash >= 0 {
			end = firstSlash
		}
		alternatives = append(alternatives, pattern[start:end])
	}
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '[':
			brackets++
		case ']':
			brackets--
			if brackets < 0 {
				brackets = 0
			}
		case '(':
			if brackets == 0 {
				parens++
			}
		case ')':
			if brackets == 0 {
				parens--
			}
		case '/':
			if brackets == 0 && parens == 0 && firstSlash < 0 {
				firstSlash = i
			}
		case '|':
			if brackets == 0 && parens == 0 {
				appendAlternative(i)
				start = i + 1
				firstSlash = -1
			}
		}
	}
	appendAlternative(len(pattern))
	matchers := []*regexp.Regexp{}
	for _, p := range alternatives {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, err
		}
		matchers = append(matchers, re)
	}
	selected := []string{}
	for _, n := range names {
		for _, re := range matchers {
			if re.MatchString(n) {
				selected = append(selected, n)
				break
			}
		}
	}
	return selected, nil
}

func recordCommand(args []string) error {
	f := flag.NewFlagSet("record", flag.ContinueOnError)
	r := record{Tests: []testTime{}}
	f.StringVar(&r.Lane, "lane", "", "lane")
	f.IntVar(&r.Shard, "shard", 0, "1-based shard")
	f.IntVar(&r.Of, "of", 0, "full shard count")
	f.BoolVar(&r.Reduced, "reduced", false, "reduced lane")
	list, out, raceList := "", "", ""
	f.StringVar(&list, "list", "", "full sorted list")
	f.StringVar(&out, "out", "", "record JSON")
	f.StringVar(&raceList, "race-list", "", "full macOS race set")
	if err := f.Parse(args); err != nil {
		return err
	}
	if r.Lane == "" || r.Shard < 1 || r.Of < r.Shard || list == "" || out == "" || f.NArg() == 0 {
		return errors.New("record requires lane, shard, of, list, out and a command after --")
	}
	data, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	r.List = strings.Fields(string(data))
	if !validNames(r.List) {
		return fmt.Errorf("%s: bad or empty test list", list)
	}
	// Derive the detector mode from the executed command, including an explicit false.
	for _, a := range f.Args()[1:] {
		if a == "-args" || a == "--" {
			break
		}
		if a == "-race" {
			r.Race = true
		}
		if strings.HasPrefix(a, "-race=") {
			r.Race, err = strconv.ParseBool(strings.TrimPrefix(a, "-race="))
			if err != nil {
				return err
			}
		}
	}
	if r.Lane == "macos" {
		data, err := os.ReadFile(raceList)
		if err != nil {
			return fmt.Errorf("macos race set: %w", err)
		}
		r.RaceSet = strings.Fields(string(data))
		if !validNames(r.RaceSet) {
			return errors.New("macos: bad or empty race set")
		}
		for _, n := range r.RaceSet {
			if !hasName(r.List, n) {
				return fmt.Errorf("macos: race set test %s not listed", n)
			}
		}
	}
	r.Selected, err = selection(f.Args(), r.List)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := exec.CommandContext(ctx, f.Arg(0), f.Args()[1:]...)
	// The command owns a separate group: cancellation stops the Go driver and its test binary.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	start := time.Now()
	startErr := cmd.Start()
	type activeTest struct {
		index  int
		output strings.Builder
		failed bool
	}
	active := map[string]*activeTest{}
	streamFailed := false
	if startErr == nil {
		reader := bufio.NewReader(stdout)
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				var e event
				if json.Unmarshal([]byte(line), &e) != nil || e.Action == "" {
					fmt.Print(line)
				} else if e.Test == "" {
					if e.Output != "" {
						fmt.Print(e.Output)
					}
					if e.Action == "fail" || e.Action == "build-fail" {
						streamFailed = true
					}
				} else {
					if e.Action == "fail" {
						streamFailed = true
					}
					root := strings.SplitN(e.Test, "/", 2)[0]
					key := e.Package + "\x00" + root
					a := active[key]
					if e.Action == "run" && e.Test == root {
						if a != nil {
							fmt.Print(a.output.String())
						}
						r.Tests = append(r.Tests, testTime{Test: root, Result: "incomplete"})
						a = &activeTest{index: len(r.Tests) - 1}
						active[key] = a
					}
					if a != nil {
						if e.Action == "output" {
							a.output.WriteString(e.Output)
						}
						if e.Action == "fail" {
							a.failed = true
							streamFailed = true
						}
						if e.Test == root && (e.Action == "pass" || e.Action == "fail" || e.Action == "skip") {
							r.Tests[a.index].Seconds = e.Elapsed
							r.Tests[a.index].Result = e.Action
							if a.failed {
								fmt.Print(a.output.String())
							}
							delete(active, key)
						}
					} else if e.Output != "" {
						fmt.Print(e.Output)
					}
				}
			}
			if readErr != nil {
				if readErr != io.EOF {
					err = readErr
				}
				break
			}
		}
		// Drain output before Wait: StdoutPipe must not be closed by Wait while it is being read.
		startErr = cmd.Wait()
	}
	for _, a := range active {
		fmt.Print(a.output.String())
	}
	// A cancelled record may kill the command before its run events reach the reader:
	// every selected test without a row is then incomplete, not silently absent.
	if ctx.Err() != nil {
		for _, n := range r.Selected {
			seen := false
			for _, t := range r.Tests {
				if t.Test == n {
					seen = true
					break
				}
			}
			if !seen {
				r.Tests = append(r.Tests, testTime{Test: n, Result: "incomplete"})
			}
		}
	}
	failed, skipped := 0, 0
	for _, t := range r.Tests {
		if t.Result == "fail" || t.Result == "incomplete" {
			failed++
		}
		if t.Result == "skip" {
			skipped++
		}
	}
	if startErr != nil {
		r.Failure = startErr.Error()
	} else if err != nil {
		r.Failure = err.Error()
	} else if streamFailed || failed > 0 {
		r.Failure = "test stream failed or incomplete"
	} else if len(r.Tests) == 0 {
		r.Failure = "no tests ran"
	}
	encoded, encodeErr := json.MarshalIndent(r, "", "  ")
	if encodeErr != nil {
		return encodeErr
	}
	if writeErr := os.WriteFile(out, append(encoded, '\n'), 0644); writeErr != nil {
		return writeErr
	}
	fmt.Printf("test-times: tests=%d failed=%d skipped=%d seconds=%.3f\n", len(r.Tests), failed, skipped, time.Since(start).Seconds())
	slow := append([]testTime(nil), r.Tests...)
	sort.SliceStable(slow, func(i, j int) bool {
		if slow[i].Seconds != slow[j].Seconds {
			return slow[i].Seconds > slow[j].Seconds
		}
		return slow[i].Test < slow[j].Test
	})
	for i, t := range slow {
		if i == 10 {
			break
		}
		fmt.Printf("  %.3fs %s %s\n", t.Seconds, t.Test, t.Result)
	}
	if startErr != nil {
		return startErr
	}
	if err != nil {
		return err
	}
	if streamFailed || failed > 0 {
		return errors.New("test stream failed or incomplete")
	}
	if len(r.Tests) == 0 {
		return errors.New("no tests ran")
	}
	return nil
}
func validNames(names []string) bool {
	if len(names) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" || strings.ContainsAny(n, "/\t\r\n ") || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}
func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func hasName(a []string, n string) bool {
	for _, v := range a {
		if v == n {
			return true
		}
	}
	return false
}

type tableRow struct {
	testTime
	lane  string
	shard int
	race  bool
}

func checkCommand(args []string) error {
	f := flag.NewFlagSet("check", flag.ContinueOnError)
	var lanes, reduced stringsFlag
	out := ""
	f.Var(&lanes, "lane", "name=number of expected shards")
	f.Var(&reduced, "reduced", "reduced lane name")
	f.StringVar(&out, "out", "", "TSV output")
	if err := f.Parse(args); err != nil {
		return err
	}
	if len(lanes) == 0 || out == "" || f.NArg() != 1 {
		return errors.New("check requires --lane name=count, --out and a record directory")
	}
	expected := map[string]int{}
	red := map[string]bool{}
	for _, l := range lanes {
		n, c, ok := strings.Cut(l, "=")
		count, err := strconv.Atoi(c)
		if !ok || n == "" || err != nil || count < 1 || expected[n] != 0 {
			return fmt.Errorf("bad lane %q", l)
		}
		expected[n] = count
	}
	for _, l := range reduced {
		if expected[l] == 0 {
			return fmt.Errorf("unknown reduced lane %s", l)
		}
		red[l] = true
	}
	rows, summaries, problems := checkedRecords(f.Arg(0), expected, red)
	var table strings.Builder
	table.WriteString("test\tlane\tseconds\tresult\n")
	for _, r := range rows {
		fmt.Fprintf(&table, "%s\t%s\t%.3f\t%s\n", r.Test, r.lane, r.Seconds, r.Result)
	}
	fmt.Print(table.String())
	for _, s := range summaries {
		fmt.Println(s)
	}
	if err := os.WriteFile(out, []byte(table.String()), 0644); err != nil {
		problems = append(problems, fmt.Sprintf("%s: %v", out, err))
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

// checkedRecords is the coverage proof shared by check and refresh.
func checkedRecords(dir string, expected map[string]int, red map[string]bool) ([]tableRow, []string, []string) {
	problems := []string{}
	problem := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	type shardRecord struct {
		record
		file string
	}
	records := map[string][]shardRecord{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			problem("%s: %v", path, err)
			return nil
		}
		if d.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		data, e := os.ReadFile(path)
		var r record
		if e == nil {
			e = json.Unmarshal(data, &r)
		}
		if e != nil {
			problem("%s: bad record: %v", path, e)
			return nil
		}
		if expected[r.Lane] == 0 {
			problem("%s: unknown lane %q", path, r.Lane)
			return nil
		}
		if r.Shard < 1 || r.Of < r.Shard || !validNames(r.List) || r.Selected == nil || r.Tests == nil || r.Reduced != red[r.Lane] || (!r.Reduced && r.Of != expected[r.Lane]) {
			problem("%s: bad or empty record for lane %s", path, r.Lane)
			return nil
		}
		if len(r.Selected) == 0 || len(r.Tests) == 0 {
			problem("%s: empty selection or run for lane %s", path, r.Lane)
		}
		if r.Failure != "" {
			problem("%s: failed run for lane %s: %s", path, r.Lane, r.Failure)
		}
		seen := map[string]bool{}
		for _, n := range r.Selected {
			if seen[n] || !hasName(r.List, n) {
				problem("%s: bad selection %s", path, n)
			}
			seen[n] = true
		}
		records[r.Lane] = append(records[r.Lane], shardRecord{r, path})
		return nil
	})
	if err != nil {
		problem("%s: %v", dir, err)
	}
	rows := []tableRow{}
	laneNames := make([]string, 0, len(expected))
	for l := range expected {
		laneNames = append(laneNames, l)
	}
	sort.Strings(laneNames)
	summaries := []string{}
	for _, lane := range laneNames {
		rs := records[lane]
		if len(rs) == 0 {
			problem("%s: missing lane in %s", lane, dir)
		}
		shards := map[int]string{}
		parts := map[string]string{}
		var raceSet []string
		if lane == "macos" && ((!red[lane] && expected[lane] != 5) || (red[lane] && expected[lane] != 2)) {
			problem("macos: expected five full shards or two reduced race shards")
		}
		ran := map[string][]int{}
		var list []string
		of := 0
		skipped := 0
		seconds := 0.0
		for _, r := range rs {
			key := fmt.Sprintf("%d", r.Shard)
			if lane == "macos" {
				kind := "plain"
				if r.Race {
					kind = "race"
				}
				key += "/" + kind
				if r.Of != 5 {
					problem("macos shard %d: full shard count must be 5", r.Shard)
				}
				if !validNames(r.RaceSet) {
					problem("macos shard %d: missing or bad race set", r.Shard)
				}
				if raceSet == nil {
					raceSet = r.RaceSet
				} else if !sameNames(raceSet, r.RaceSet) {
					problem("macos shard %d: different race set", r.Shard)
				}
				for _, n := range r.RaceSet {
					if !hasName(r.List, n) {
						problem("macos shard %d: race set test %s not listed", r.Shard, n)
					}
				}
				if r.Race && r.Shard > 2 || !r.Race && red[lane] {
					problem("macos shard %d: unexpected %s part", r.Shard, kind)
				}
			}
			if prev := parts[key]; prev != "" {
				problem("%s: duplicate shard %d part %s in %s and %s", lane, r.Shard, key, prev, r.file)
			}
			parts[key] = r.file
			shards[r.Shard] = r.file
			if r.Shard > expected[lane] {
				problem("%s: unexpected shard %d in %s", lane, r.Shard, r.file)
			}
			if list == nil {
				list = r.List
				of = r.Of
			} else if !sameNames(list, r.List) || of != r.Of {
				problem("%s: different full list or shard count in %s", lane, r.file)
			}
			local := map[string]int{}
			for _, t := range r.Tests {
				if t.Test == "" || strings.ContainsAny(t.Test, "/\t\n\r") || math.IsNaN(t.Seconds) || math.IsInf(t.Seconds, 0) || t.Seconds < 0 {
					problem("%s: bad test entry %q", r.file, t.Test)
					continue
				}
				if t.Result != "pass" && t.Result != "skip" && t.Result != "fail" && t.Result != "incomplete" {
					problem("%s: bad result for %s: %q", r.file, t.Test, t.Result)
				}
				if !hasName(r.List, t.Test) || !hasName(r.Selected, t.Test) {
					problem("%s shard %d: unexpected test %s in %s", lane, r.Shard, t.Test, r.file)
				}
				if t.Result == "fail" || t.Result == "incomplete" {
					problem("%s shard %d: %s %s", lane, r.Shard, t.Test, t.Result)
				}
				if lane == "macos" {
					inRace := hasName(r.RaceSet, t.Test)
					journey := red[lane] && t.Test == "TestB1071Journey" && !inRace && r.Shard == 1
					if r.Race != inRace && !journey {
						problem("macos shard %d: %s ran with race=%t, race set=%t", r.Shard, t.Test, r.Race, inRace)
					}
					if red[lane] && !inRace && !journey {
						problem("macos shard %d: unexpected reduced test %s", r.Shard, t.Test)
					}
				}
				local[t.Test]++
				ran[t.Test] = append(ran[t.Test], r.Shard)
				seconds += t.Seconds
				if t.Result == "skip" {
					skipped++
				}
				rows = append(rows, tableRow{t, lane, r.Shard, r.Race})
			}
			for _, n := range r.Selected {
				if local[n] == 0 {
					problem("%s shard %d: lost test %s (%s)", lane, r.Shard, n, r.file)
				}
			}
		}
		missing := []string{}
		for i := 1; i <= expected[lane]; i++ {
			if shards[i] == "" {
				missing = append(missing, strconv.Itoa(i))
				problem("%s: missing shard %d in %s", lane, i, dir)
			}
		}
		if lane == "macos" {
			for i := 1; i <= expected[lane]; i++ {
				kinds := []string{}
				if i <= 2 {
					kinds = append(kinds, "race")
				}
				if !red[lane] {
					kinds = append(kinds, "plain")
				}
				for _, kind := range kinds {
					if parts[fmt.Sprintf("%d/%s", i, kind)] == "" {
						problem("macos: missing shard %d %s part", i, kind)
					}
				}
			}
			for _, n := range list {
				if len(missing) == 0 && (!red[lane] || hasName(raceSet, n) || n == "TestB1071Journey") && len(ran[n]) == 0 {
					problem("macos: lost test %s across parts", n)
				}
			}
		}
		if len(missing) > 0 {
			lost := 0
			for _, n := range list {
				if len(ran[n]) == 0 && (!red[lane] || lane == "macos" && (hasName(raceSet, n) || n == "TestB1071Journey")) {
					lost++
				}
			}
			if lost > 0 {
				problem("%s: %d tests not run (missing shard %s)", lane, lost, strings.Join(missing, ","))
			}
		} else if !red[lane] {
			for _, n := range list {
				if len(ran[n]) == 0 {
					problem("%s: lost test %s across shards", lane, n)
				}
			}
		}
		names := make([]string, 0, len(ran))
		for n := range ran {
			names = append(names, n)
		}
		sort.Strings(names)
		count := 0
		for _, n := range names {
			count += len(ran[n])
			limit := 1
			if lane != "macos" && red[lane] && n == "TestB1071Journey" {
				limit = 2
			}
			if len(ran[n]) > limit {
				problem("%s: doubled test %s in shards %v", lane, n, ran[n])
			}
		}
		summaries = append(summaries, fmt.Sprintf("%s: listed=%d run=%d skipped=%d seconds=%.3f", lane, len(list), count, skipped, seconds))
	}
	// The reduced journey exception still gets one table row per lane, with its total seconds.
	merged := []tableRow{}
	indexes := map[string]int{}
	for _, row := range rows {
		key := row.lane + "\x00" + row.Test
		if index, ok := indexes[key]; ok {
			merged[index].Seconds += row.Seconds
			if row.Result == "fail" || row.Result == "incomplete" || (merged[index].Result == "skip" && row.Result == "pass") {
				merged[index].Result = row.Result
			}
		} else {
			indexes[key] = len(merged)
			merged = append(merged, row)
		}
	}
	rows = merged
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Seconds != b.Seconds {
			return a.Seconds > b.Seconds
		}
		if a.Test != b.Test {
			return a.Test < b.Test
		}
		if a.lane != b.lane {
			return a.lane < b.lane
		}
		return a.shard < b.shard
	})
	return rows, summaries, problems
}
