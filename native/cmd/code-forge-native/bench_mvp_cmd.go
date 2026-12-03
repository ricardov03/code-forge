package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	benchmvp "github.com/ricardov03/code-forge/native/bench/mvp"
)

const benchMVPUsage = "usage: code-forge bench mvp [--corpus bench/mvp] [--id <id>|--list] --driver <executable> --version <version> [--out bench/results/<version>.json] [--timeout 24h] [--json]\n"

func init() {
	benchSubs["mvp"] = runBenchMVP
	helpCommands = append(helpCommands, helpEntry{name: "bench mvp", summary: "Run the frozen MVP benchmark through a trusted driver", options: []helpOption{{"--corpus <dir>", "Frozen MVP corpus directory"}, {"--id <id>", "Run one brief"}, {"--list", "List the frozen briefs"}, {"--driver <executable>", "Trusted workflow driver"}, {"--version <version>", "Release version for the result file"}, {"--out <file>", "Result file (never replaced)"}, {"--timeout <duration>", "Coding deadline per attempt"}, helpJSONOption}})
	helpRefs["bench mvp"] = helpRef{when: "Measure a release on frozen MVP briefs with hidden acceptance.", examples: []helpRefExample{helpRefEx("none", "bench mvp --help")}, related: []string{"bench", "bench review"}, flags: map[string]string{"--corpus": "Frozen MVP corpus directory", "--id": "One brief id", "--list": "List brief ids", "--driver": "Absolute path of the trusted driver", "--version": "Release version", "--out": "Result JSON path", "--timeout": "Coding deadline"}, noJSONRun: "A full run drives real coders for hours; tests use a scripted driver."}
}

func runBenchMVP(args []string) int {
	p, bad := cliParseFlags(args, cliSpec{values: []string{"corpus", "id", "driver", "version", "out", "timeout"}, booleans: []string{"list", "help", "json"}})
	fail := func(s string) int {
		fmt.Fprintln(safeStderr, "bench mvp: "+s)
		fmt.Fprint(safeStderr, benchMVPUsage)
		return 2
	}
	if bad != "" {
		return fail(bad)
	}
	if len(p.positionals) > 0 {
		return fail("unexpected positional argument")
	}
	if p.booleans["help"] {
		fmt.Fprint(os.Stdout, benchMVPUsage)
		return 0
	}
	corpus := p.values["corpus"]
	if corpus == "" {
		corpus = "bench/mvp"
	}
	ids, err := benchmvp.IDs(corpus)
	if err != nil {
		return fail(err.Error())
	}
	if p.booleans["list"] {
		b, _ := json.Marshal(map[string]any{"ids": ids})
		fmt.Fprintln(os.Stdout, string(b))
		return 0
	}
	if id := p.values["id"]; id != "" {
		found := false
		for _, i := range ids {
			found = found || i == id
		}
		if !found {
			return fail("unknown brief id")
		}
		ids = []string{id}
	}
	driver, version := p.values["driver"], p.values["version"]
	// Validate before any paid work. NewDocument also validates the version syntax.
	if _, err = benchmvp.NewDocument(version, driver, []benchmvp.Result{{}}); err != nil {
		return fail(err.Error())
	}
	timeout := 24 * time.Hour
	if v := p.values["timeout"]; v != "" {
		timeout, err = time.ParseDuration(v)
		if err != nil {
			return fail("invalid --timeout")
		}
	}
	if timeout <= 0 || timeout > 48*time.Hour {
		return fail("--timeout must be positive and at most 48h")
	}
	out := p.values["out"]
	if out == "" {
		out = filepath.Join("bench", "results", version+".json")
	}
	if filepath.Base(out) != version+".json" {
		return fail("results filename must be <version>.json")
	}
	if _, err = os.Lstat(out); !os.IsNotExist(err) {
		return fail("results file already exists or cannot be inspected")
	}
	runs := []benchmvp.Result{}
	exit := 0
	for _, id := range ids {
		r, e := benchmvp.Run(context.Background(), benchmvp.Options{Corpus: corpus, ID: id, Driver: driver, Timeout: timeout})
		if e != nil {
			fmt.Fprintln(os.Stderr, "bench mvp: "+e.Error())
			return 1
		}
		runs = append(runs, r)
		if r.Outcome != "passed" {
			exit = 1
		}
	}
	d, err := benchmvp.NewDocument(version, driver, runs)
	if err != nil {
		return fail(err.Error())
	}
	if err = benchmvp.Write(out, d); err != nil {
		fmt.Fprintln(os.Stderr, "bench mvp: "+err.Error())
		return 1
	}
	b, _ := json.Marshal(d)
	fmt.Fprintln(os.Stdout, string(b))
	return exit
}
