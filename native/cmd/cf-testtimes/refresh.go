package main

import (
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
	out, run := "", ""
	f.StringVar(&out, "out", "../scripts/ci-shard-times.tsv", "times TSV")
	f.StringVar(&run, "run", "", "GitHub full CI run ID")
	if err := f.Parse(args); err != nil {
		return err
	}
	if out == "" || (run == "" && f.NArg() != 1) || (run != "" && f.NArg() != 0) {
		return errors.New("refresh requires --out and either --run ID or a record directory")
	}
	dir := ""
	if run != "" {
		var err error
		dir, err = os.MkdirTemp("", "b1319-test-times-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		cmd := exec.Command("gh", "run", "download", run, "--pattern", "test-times-*-shard-*", "--dir", dir)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err = cmd.Run(); err != nil {
			return err
		}
	} else {
		dir = f.Arg(0)
	}
	rows, _, problems := checkedRecords(dir, map[string]int{"linux-race": 6, "linux-go1.22": 6, "macos": 6}, map[string]bool{})
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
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
		if row, ok := values[name]["macos"]; ok && row.shard == 1 {
			table.WriteString("\tyes\n")
		} else {
			table.WriteString("\t-\n")
		}
	}
	temp, err := os.CreateTemp(filepath.Dir(out), ".b1319-times-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err = temp.Chmod(0644); err == nil {
		_, err = temp.WriteString(table.String())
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
	fmt.Printf("test-times: refreshed %d tests in %s\n", len(names), out)
	return nil
}
