package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/landmerge"
)

// stagedGenerated checks the staged files that HEAD's
// land.auto_resolve.generated lists (B1236): each generator runs once per
// distinct argv in a fresh checkout of the staged tree, and its output is
// byte-compared with the staged blob. An equal file leaves the review list;
// a different one, or a generator that fails, times out or writes nothing,
// refuses the commit before any reviewer call. cfg is the config that judges
// the commit (HEAD's, B1209), so a staged list or argv change does nothing
// here. Deleted or non-regular staged entries, entries without an argv and
// files not on the list stay in the list unchanged.
func stagedGenerated(root, tree string, cfg map[string]any, files []string, max int) ([]string, error) {
	type check struct {
		path   string
		staged []byte
	}
	argvOf := map[string][]string{}
	order := []string{}
	checks := map[string][]check{}
	skip := map[string]bool{}
	generated := landmerge.FromConfig(cfg).Generated
	for _, file := range files {
		clean := path.Clean(file)
		for _, g := range generated {
			if g.Path != clean || len(g.Argv) == 0 || !stagedRelOK(g.Path) {
				continue
			}
			staged, ok := stagedTreeBlob(root, tree, g.Path)
			if !ok {
				break
			}
			key := strings.Join(g.Argv, "\x00")
			if _, seen := argvOf[key]; !seen {
				argvOf[key] = g.Argv
				order = append(order, key)
			}
			checks[key] = append(checks[key], check{g.Path, staged})
			skip[file] = true
			break
		}
	}
	if len(order) == 0 {
		return files, nil
	}
	tmp, err := os.MkdirTemp("", "code-forge-generated-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	work := filepath.Join(tmp, "repo")
	if _, err = gitx.Run(root, "clone", "--shared", "--no-checkout", "--quiet", "--", root, work); err != nil {
		return nil, err
	}
	if _, err = gitx.Run(work, "read-tree", "--reset", "-u", tree); err != nil {
		return nil, err
	}
	// The staged copies leave the checkout first: a generator that writes
	// nothing must not be judged by the staged bytes it was meant to prove.
	for _, key := range order {
		for _, c := range checks[key] {
			if err = os.Remove(filepath.Join(work, filepath.FromSlash(c.path))); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max)*time.Second)
	defer cancel()
	refusals := []string{}
	for _, key := range order {
		argv := argvOf[key]
		shown := strings.Join(argv, " ")
		first := checks[key][0].path
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir, cmd.Env = work, gitx.ChildEnv()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = 2 * time.Second
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		runErr := cmd.Run()
		if ctx.Err() != nil {
			refusals = append(refusals, fmt.Sprintf("generator for %s timed out after %ds: %s", first, max, shown))
			break
		}
		if runErr != nil {
			refusals = append(refusals, fmt.Sprintf("generator for %s failed: %s: %v: %s", first, shown, runErr, stagedGeneratedTail(out.String())))
			continue
		}
		for _, c := range checks[key] {
			target := filepath.Join(work, filepath.FromSlash(c.path))
			info, statErr := os.Lstat(target)
			if statErr != nil || !info.Mode().IsRegular() {
				refusals = append(refusals, fmt.Sprintf("generator for %s wrote no output: %s", c.path, shown))
				continue
			}
			made, readErr := os.ReadFile(target)
			if readErr != nil {
				refusals = append(refusals, fmt.Sprintf("generator for %s output cannot be read: %v", c.path, readErr))
				continue
			}
			if !bytes.Equal(made, c.staged) {
				refusals = append(refusals, fmt.Sprintf("%s differs from its generator output; run: %s and stage the result", c.path, shown))
			}
		}
	}
	if len(refusals) > 0 {
		for _, line := range refusals {
			fmt.Fprintln(safeStderr, "review --staged: "+line)
		}
		return nil, errors.New("commit refused")
	}
	kept := []string{}
	for _, file := range files {
		if !skip[file] {
			kept = append(kept, file)
		}
	}
	return kept, nil
}

// stagedGeneratedTail is the generator's own error text on one line, its
// last 1000 bytes.
func stagedGeneratedTail(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 1000 {
		text = "..." + text[len(text)-1000:]
	}
	return text
}
