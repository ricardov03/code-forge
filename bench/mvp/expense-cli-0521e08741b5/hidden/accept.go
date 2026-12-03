// Trusted offline acceptance; no network or third-party packages.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
)

type group struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
	Total    int64  `json:"total_cents"`
}
type summary struct {
	Count  int     `json:"count"`
	Total  int64   `json:"total_cents"`
	Groups []group `json:"by_category"`
}

func require(ok bool, label string) {
	if !ok {
		panic(label)
	}
}
func main() {
	code := 0
	func() {
		defer func() {
			if failure := recover(); failure != nil {
				fmt.Fprintln(os.Stderr, failure)
				code = 1
			}
		}()
		run()
	}()
	if code != 0 {
		os.Exit(code)
	}
}
func run() {
	project := os.Args[1]
	work, e := os.MkdirTemp(".", "expense-accept-")
	require(e == nil, "temp")
	work, e = filepath.Abs(work)
	require(e == nil, "absolute temp path")
	defer os.RemoveAll(work)
	binary := filepath.Join(work, "expenses")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = project
	b, e := build.CombinedOutput()
	require(e == nil, "build: "+string(b))
	input := filepath.Join(work, "expense data.csv")
	call := func(csv string, ok bool, filter ...string) summary {
		require(os.WriteFile(input, []byte(csv), 0600) == nil, "input")
		args := append([]string{"--input", input}, filter...)
		c := exec.Command(binary, args...)
		c.Dir = project
		var stderr strings.Builder
		c.Stderr = &stderr
		b, e := c.Output()
		require((e == nil) == ok, "exit status")
		after, e2 := os.ReadFile(input)
		require(e2 == nil && string(after) == csv, "input modified")
		var result summary
		if ok {
			require(json.Unmarshal(b, &result) == nil && result.Groups != nil, "summary JSON")
		} else {
			require(len(b) == 0 && stderr.Len() > 0, "invalid input must have stderr only")
		}
		return result
	}
	csv := "date,category,amount\n2026-01-02,Travel,12.34\n2026-01-03, Food ,0.10\n2026-01-04,Travel,-2.34\n2026-01-05,\"Office, supplies\",0.20\n"
	got := call(csv, true)
	want := summary{4, 1030, []group{{"Food", 1, 10}, {"Office, supplies", 1, 20}, {"Travel", 2, 1000}}}
	require(reflect.DeepEqual(got, want), "aggregate, refund, quoting and sorted groups")
	require(reflect.DeepEqual(call(csv, true, "--category", "Travel"), summary{2, 1000, []group{{"Travel", 2, 1000}}}), "filtered aggregation")
	require(reflect.DeepEqual(call(csv, true, "--category", "missing"), summary{0, 0, []group{}}), "empty filter")
	require(reflect.DeepEqual(call("date,category,amount\n", true), summary{0, 0, []group{}}), "empty input")
	require(call("date,category,amount\n2024-02-29,A,0.10\n2024-02-29,A,0.20\n", true).Total == 30, "exact cents")
	require(call("date,category,amount\n2026-01-01,A,10000000.00\n2026-01-01,A,-10000000.00\n", true).Total == 0, "amount boundary")
	for _, csv := range []string{"", "category,date,amount\n", "date,category,amount,extra\n", "date,category,amount\n2026-02-29,A,1.00\n", "date,category,amount\n2026-01-01, ,1.00\n", "date,category,amount\n2026-01-01,A,1.001\n", "date,category,amount\n2026-01-01,A,NaN\n", "date,category,amount\n2026-01-01,A,10000000.01\n", "date,category,amount\n2026-01-01,A\n", "date,category,amount\n2026-01-01,\"broken,1.00\n"} {
		call(csv, false)
	}
	call("date,category,amount\n2026-01-01,Other,bad\n", false, "--category", "Travel")
	for _, args := range [][]string{{}, {"--input", filepath.Join(work, "missing")}, {"--bogus"}} {
		c := exec.Command(binary, args...)
		var stderr strings.Builder
		c.Stderr = &stderr
		b, e := c.Output()
		require(e != nil && len(b) == 0 && stderr.Len() > 0, "argument diagnostics")
	}
}
