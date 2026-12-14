package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

// runProcesses preserves CI's environment. Only the old unselected shard path
// uses CleanTestEnv; changing HOME here would invalidate the measured trial.
func runProcesses(o options, pkgs []string, all bool, stdout, stderr io.Writer) int {
	if all {
		pkgs = []string{shardDefaultPkg}
	}
	if len(pkgs) != 1 {
		fmt.Fprintln(stderr, "cf-gotest: --shards runs one package")
		return 2
	}
	re, err := regexp.Compile(o.run)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	env := testslot.HeldEnv(goEnv(os.Environ()))
	goOutput := func(args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "go", args...)
		c.Dir = nativeDir
		c.Env = env
		c.Stderr = stderr
		return c.Output()
	}
	root, err := goOutput("env", "GOROOT")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	// Like go test, supply GOROOT and its tools for a -trimpath binary.
	env = append(env, "GOROOT="+strings.TrimSpace(string(root)), "PATH="+filepath.Join(strings.TrimSpace(string(root)), "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	meta, err := goOutput("list", "-f", "{{.ImportPath}}\n{{.Dir}}", pkgs[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fields := strings.Split(strings.TrimSpace(string(meta)), "\n")
	if len(fields) != 2 {
		fmt.Fprintf(stderr, "cf-gotest: bad package metadata %q\n", meta)
		return 1
	}
	tmp, err := os.MkdirTemp("", "b1321-cf-gotest-")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, "pkg.test")
	args := []string{"test", "-c", "-o", bin, "-p", strconv.Itoa(o.p)}
	if o.race {
		args = append(args, "-race")
	}
	args = append(args, pkgs[0])
	build := exec.CommandContext(ctx, "go", args...)
	build.Dir = nativeDir
	build.Env = env
	build.Stdout = stderr
	build.Stderr = stderr
	if err = build.Run(); err != nil {
		return exitCode(err, stderr)
	}
	list := exec.CommandContext(ctx, bin, "-test.list", ".*")
	list.Dir = fields[1]
	list.Env = env
	list.Stderr = stderr
	data, err := list.Output()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	names := []string{}
	valid := regexp.MustCompile(`^(Test|Example|Fuzz)[A-Za-z0-9_]*$`)
	for _, n := range strings.Split(string(data), "\n") {
		if re.MatchString(n) && (strings.HasPrefix(n, "Test") || strings.HasPrefix(n, "Example") || strings.HasPrefix(n, "Fuzz")) && !valid.MatchString(n) {
			fmt.Fprintf(stderr, "cf-gotest: selected test name cannot be split: %q\n", n)
			return 1
		}
		if valid.MatchString(n) && re.MatchString(n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		fmt.Fprintln(stderr, "cf-gotest: empty selection")
		return 1
	}
	count := min(o.shards, len(names))
	groups := make([][]string, count)
	seen := map[string]int{}
	for i := range groups {
		split := exec.CommandContext(ctx, "sh", shardScript, "processes", strconv.Itoa(i), strconv.Itoa(count))
		split.Stdin = strings.NewReader(strings.Join(names, "\n") + "\n")
		split.Env = env
		split.Stderr = stderr
		b, e := split.Output()
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		groups[i] = strings.Fields(string(b))
		for _, n := range groups[i] {
			seen[n]++
		}
	}
	for _, n := range names {
		if seen[n] != 1 {
			fmt.Fprintf(stderr, "cf-gotest: split has %s %d times, want 1\n", n, seen[n])
			return 1
		}
	}
	if len(seen) != len(names) {
		fmt.Fprintln(stderr, "cf-gotest: split includes unexpected names")
		return 1
	}
	fmt.Fprintf(stderr, "cf-gotest: %d tests in %d processes\n", len(names), count)
	// The lock covers complete lines, including streaming JSON from different converters.
	var outputMu sync.Mutex
	writeLine := func(w io.Writer, line string) { outputMu.Lock(); defer outputMu.Unlock(); fmt.Fprint(w, line) }
	results := make([]string, count)
	var wg sync.WaitGroup
	for i, group := range groups {
		wg.Add(1)
		go func(i int, group []string) {
			defer wg.Done()
			quoted := make([]string, len(group))
			for j, n := range group {
				quoted[j] = regexp.QuoteMeta(n)
			}
			child := exec.CommandContext(ctx, bin, "-test.paniconexit0", "-test.v=test2json", "-test.count=1", "-test.timeout="+o.timeout.String(), "-test.run=^("+strings.Join(quoted, "|")+")$")
			child.Dir = fields[1]
			child.Env = env
			child.WaitDelay = 10 * time.Second
			convert := exec.CommandContext(ctx, "go", "tool", "test2json", "-t", "-p", fields[0])
			convert.Env = env
			convert.WaitDelay = 10 * time.Second
			input, e := convert.StdinPipe()
			if e != nil {
				results[i] = e.Error()
				return
			}
			output, e := convert.StdoutPipe()
			if e != nil {
				input.Close()
				results[i] = e.Error()
				return
			}
			// Conversion errors also go through the line lock.
			var converterErr strings.Builder
			convert.Stderr = &converterErr
			if e = convert.Start(); e != nil {
				input.Close()
				results[i] = e.Error()
				return
			}
			// Hide the file descriptor so os/exec owns a copy pipe. WaitDelay
			// then bounds a descendant that keeps stdout open after the test exits.
			// All children stay in the record command's process group.
			child.Stdout = struct{ io.Writer }{input}
			child.Stderr = child.Stdout
			childDone := make(chan error, 1)
			go func() { e := child.Run(); input.Close(); childDone <- e }()
			runs, ends := map[string]int{}, map[string]int{}
			failed := false
			reader := bufio.NewReader(output)
			for {
				line, readErr := reader.ReadString('\n')
				if len(line) > 0 {
					var event struct{ Action, Test, Output string }
					if e = json.Unmarshal([]byte(line), &event); e != nil {
						failed = true
						writeLine(stderr, "cf-gotest: invalid test2json event: "+line)
					} else {
						if event.Test != "" && !strings.Contains(event.Test, "/") {
							switch event.Action {
							case "run":
								runs[event.Test]++
							case "pass", "skip", "fail":
								ends[event.Test]++
							}
						}
						if event.Action == "fail" {
							failed = true
						}
						if o.json {
							writeLine(stdout, line)
						} else if event.Output != "" {
							writeLine(stdout, event.Output)
						}
					}
				}
				if readErr != nil {
					if readErr != io.EOF {
						failed = true
					}
					break
				}
			}
			childErr := <-childDone
			convertErr := convert.Wait()
			problems := []string{}
			unfinished := []string{}
			for _, n := range group {
				if runs[n] != 1 || ends[n] != 1 {
					unfinished = append(unfinished, fmt.Sprintf("%s (starts=%d ends=%d)", n, runs[n], ends[n]))
				}
			}
			for n := range runs {
				found := false
				for _, want := range group {
					if want == n {
						found = true
						break
					}
				}
				if !found {
					problems = append(problems, "unexpected test "+n)
				}
			}
			if len(unfinished) > 0 {
				problems = append(problems, "unfinished: "+strings.Join(unfinished, ", "))
			}
			if childErr != nil || convertErr != nil || failed || len(problems) > 0 {
				exit := 0
				if childErr != nil {
					exit = exitCode(childErr, io.Discard)
				}
				results[i] = fmt.Sprintf("exit %d (%v); converter=%v; %s", exit, childErr, convertErr, strings.Join(problems, "; "))
				if converterErr.Len() > 0 {
					writeLine(stderr, converterErr.String())
				}
			}
		}(i, group)
	}
	wg.Wait()
	code := 0
	for i, result := range results {
		if result != "" {
			fmt.Fprintf(stderr, "cf-gotest: process %d/%d: %s\n", i+1, count, result)
			code = 1
		}
	}
	if ctx.Err() != nil {
		return 1
	}
	return code
}
