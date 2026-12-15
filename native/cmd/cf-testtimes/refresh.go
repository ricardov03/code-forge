package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

func refreshCommand(args []string) error {
	f := flag.NewFlagSet("refresh", flag.ContinueOnError)
	out, run, runOut := "", "", ""
	f.StringVar(&out, "out", "../scripts/ci-shard-times.tsv", "times TSV")
	f.StringVar(&run, "run", "", "GitHub full CI run ID")
	f.StringVar(&runOut, "run-out", "", "source run file (default ci-shard-times.run beside --out)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if out == "" || (run == "" && f.NArg() != 1) || (run != "" && f.NArg() != 0) {
		return errors.New("refresh requires --out and either --run ID or a record directory")
	}
	if run != "" && !sourceRunID(run) {
		return errors.New("refresh requires a digits-only run ID")
	}
	if runOut == "" {
		runOut = filepath.Join(filepath.Dir(out), "ci-shard-times.run")
	}
	table, count, err := refreshTable(run, f.Arg(0))
	if err != nil {
		return err
	}
	if err = writeTimesFile(out, table); err != nil {
		return err
	}
	if run != "" {
		if err = writeTimesFile(runOut, []byte(run+"\n")); err != nil {
			return err
		}
	}
	fmt.Printf("test-times: refreshed %d tests in %s\n", count, out)
	return nil
}

// refreshTable is the single renderer for refresh and its source-run verification.
func refreshTable(run, dir string) ([]byte, int, error) {
	if run != "" {
		var err error
		dir, err = os.MkdirTemp("", "b1339-test-times-*")
		if err != nil {
			return nil, 0, err
		}
		defer os.RemoveAll(dir)
		cmd := exec.Command("gh", "run", "download", run, "--pattern", "test-times-*-shard-*", "--dir", dir)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err = cmd.Run(); err != nil {
			return nil, 0, err
		}
	}
	rows, _, problems := checkedRecords(dir, map[string]int{"linux-race": 6, "linux-go1.22": 6, "macos": 5}, map[string]bool{})
	if len(problems) > 0 {
		return nil, 0, errors.New(strings.Join(problems, "\n"))
	}
	// Each lane's full list is proved independently; the union also retains lane-specific tests.
	values := map[string]map[string]tableRow{}
	for _, row := range rows {
		if values[row.Test] == nil {
			values[row.Test] = map[string]tableRow{}
		}
		values[row.Test][row.lane] = row
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var table strings.Builder
	table.WriteString("test\tlinux-race\tlinux-go1.22\tmacos\tmacos-race\n")
	for _, name := range names {
		table.WriteString(name)
		for _, lane := range []string{"linux-race", "linux-go1.22", "macos"} {
			if row, ok := values[name][lane]; ok {
				fmt.Fprintf(&table, "\t%.2f", row.Seconds)
			} else {
				table.WriteString("\t-")
			}
		}
		if row, ok := values[name]["macos"]; ok && row.race {
			table.WriteString("\tyes\n")
		} else {
			table.WriteString("\t-\n")
		}
	}
	return []byte(table.String()), len(names), nil
}

func writeTimesFile(out string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(out), ".b1319-times-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err = temp.Chmod(0644); err == nil {
		_, err = temp.Write(data)
	}
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(temp.Name(), out); err != nil {
		return err
	}
	return nil
}

func sourceRunID(run string) bool {
	if run == "" {
		return false
	}
	for _, c := range run {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func verifyCommand(args []string) error {
	f := flag.NewFlagSet("verify", flag.ContinueOnError)
	times, source, since := "", "", ""
	f.StringVar(&times, "times", "../scripts/ci-shard-times.tsv", "times TSV")
	f.StringVar(&source, "source", "../scripts/ci-shard-times.run", "source run file")
	f.StringVar(&since, "changed-since", "", "skip when table and source are unchanged since git revision")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || times == "" || source == "" {
		return errors.New("verify requires --times and --source and no positional arguments")
	}
	if since != "" {
		cmd := exec.Command("git", "diff", "--quiet", since, "HEAD", "--", times, source)
		if output, err := cmd.CombinedOutput(); err == nil {
			fmt.Printf("test-times: unchanged since %s, nothing to verify\n", since)
			return nil
		} else {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				return fmt.Errorf("git diff: %v: %s", err, output)
			}
		}
	}
	data, err := os.ReadFile(source)
	run := strings.TrimSpace(string(data))
	if err != nil || !sourceRunID(run) {
		return fmt.Errorf("no source run in %s", source)
	}
	output, err := exec.Command("gh", "run", "view", run, "--json", "conclusion").Output()
	if err != nil {
		return fmt.Errorf("run %s conclusion: %v", run, err)
	}
	var status struct {
		Conclusion string `json:"conclusion"`
	}
	if err = json.Unmarshal(output, &status); err != nil {
		return fmt.Errorf("run %s conclusion: %v", run, err)
	}
	if status.Conclusion != "success" {
		return fmt.Errorf("run %s conclusion %q is not success", run, status.Conclusion)
	}
	expected, _, err := refreshTable(run, "")
	if err != nil {
		return err
	}
	actual, err := os.ReadFile(times)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		a, b := bytes.Split(actual, []byte("\n")), bytes.Split(expected, []byte("\n"))
		line := 0
		for line < len(a) && line < len(b) && bytes.Equal(a[line], b[line]) {
			line++
		}
		row := []byte(nil)
		if line < len(a) {
			row = a[line]
		}
		if len(row) == 0 && line < len(b) {
			row = b[line]
		}
		name := strings.SplitN(string(row), "\t", 2)[0]
		return fmt.Errorf("%s line %d (%s) differs from run %s; regenerate with cf-testtimes refresh --run %s", times, line+1, name, run, run)
	}
	fmt.Printf("test-times: %s equals the refresh of run %s\n", times, run)
	return nil
}
