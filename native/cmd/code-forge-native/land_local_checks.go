package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/landmerge"
	"github.com/ricardov03/code-forge/native/ledger"
)

// Local checks use only the run-start config, even when the merged tree changes it.
func landLocalCommands(cfg map[string]any) []any {
	commands, _ := blockMap(blockMap(cfg["land"])["local_checks"])["commands"].([]any)
	return commands
}

func landLocalChecks(ctx context.Context, cfg map[string]any, main, cwd, tip string, print io.Writer, json bool, emit func(ledger.Object)) error {
	commands := landLocalCommands(cfg)
	if len(commands) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, raw := range commands {
		check := blockMap(raw)
		name := blockString(check["name"])
		valid := name != "" && ((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= '0' && name[0] <= '9'))
		for _, c := range name {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
				valid = false
			}
		}
		if !valid || seen[name] || strings.TrimSpace(blockString(check["run"])) == "" {
			return fmt.Errorf("invalid or duplicate land.local_checks command %q", name)
		}
		seen[name] = true
	}
	parallel := 2
	if n, ok := blockMap(blockMap(cfg["land"])["local_checks"])["parallel"].(float64); ok {
		parallel = int(n)
	}
	if parallel < 1 {
		return fmt.Errorf("land.local_checks.parallel must be at least 1")
	}
	if parallel > len(commands) {
		parallel = len(commands)
	}
	logDir := filepath.Join(main, ".code-forge", "tmp", "land-checks", tip[:12])
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return err
	}
	type result struct {
		name, log string
		exit      int
		seconds   float64
		err       error
	}
	results := make([]result, len(commands))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for w := 0; w < parallel; w++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				check := blockMap(commands[i])
				r := result{name: blockString(check["name"]), exit: -1}
				r.log = filepath.Join(logDir, r.name+".log")
				start := time.Now()
				func() {
					// Append each write so concurrent stdout/stderr writers cannot
					// overwrite output through stale offsets (e.g. Linux splice).
					log, err := os.OpenFile(r.log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, 0600)
					if err != nil {
						r.err = err
						return
					}
					defer log.Close()
					cmd := exec.CommandContext(ctx, "/bin/sh", "-c", blockString(check["run"]))
					cmd.Dir = cwd
					for _, v := range landAfterEnv(nil) {
						if !strings.HasPrefix(v, "CODE_FORGE_LAND_TIP=") {
							cmd.Env = append(cmd.Env, v)
						}
					}
					cmd.Env = append(cmd.Env, "CODE_FORGE_LAND_TIP="+tip)
					cmd.Stdout, cmd.Stderr = log, log
					cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
					// Cancel the complete command group, including shell grandchildren.
					cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
					err = cmd.Run()
					if err == nil {
						r.exit = 0
					} else {
						if e, ok := err.(*exec.ExitError); ok {
							r.exit = e.ExitCode()
						}
						r.err = err
					}
				}()
				r.seconds = time.Since(start).Seconds()
				results[i] = r
			}
		}()
	}
	for i := range commands {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	failed := []string{}
	for _, r := range results {
		status := "ok"
		if r.err != nil {
			status = "FAIL"
			failed = append(failed, fmt.Sprintf("%s exit=%d log=%s (%v)", r.name, r.exit, r.log, r.err))
		}
		if json {
			emit(ledger.Object{{Key: "event", Value: "local_check"}, {Key: "name", Value: r.name}, {Key: "status", Value: status}, {Key: "exit", Value: r.exit}, {Key: "seconds", Value: r.seconds}, {Key: "log", Value: r.log}, {Key: "tip", Value: tip}})
		} else {
			fmt.Fprintf(print, "local check %s: %s exit=%d %.3fs log=%s\n", r.name, status, r.exit, r.seconds, r.log)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("local checks failed: %s; main is unchanged, nothing was pushed", strings.Join(failed, "; "))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

// A single land checks a trial merge commit and later fast-forwards to that
// exact commit, so CODE_FORGE_LAND_TIP is also the SHA that reaches main.
func landLocalTrial(ctx context.Context, cfg map[string]any, main, branch, gatedTree string, auto landmerge.Settings, print io.Writer, json bool, emit func(ledger.Object)) (tip string, resolved []landmerge.File, err error) {
	mainHead, err := gitx.Run(main, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}
	mainBranch, err := gitx.Run(main, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", nil, err
	}
	blockHead, err := gitx.Run(main, "rev-parse", "refs/heads/"+branch)
	if err != nil {
		return "", nil, err
	}
	tmpRoot := filepath.Join(main, ".code-forge", "tmp")
	if err := os.MkdirAll(tmpRoot, 0700); err != nil {
		return "", nil, err
	}
	temporary, err := os.MkdirTemp(tmpRoot, "land-local-")
	if err != nil {
		return "", nil, err
	}
	added := false
	defer func() {
		if added {
			if _, cleanup := gitx.Run(main, "worktree", "remove", "--force", temporary); cleanup != nil && err == nil {
				err = cleanup
			}
		}
		_ = os.RemoveAll(temporary)
	}()
	if _, err = gitx.Run(main, "worktree", "add", "--detach", temporary, strings.TrimSpace(mainHead)); err != nil {
		return "", nil, err
	}
	added = true
	resolved, conflicts, output, err := lcfMerge(temporary, strings.TrimSpace(blockHead), auto, gatedTree, nil)
	if len(conflicts) > 0 {
		return "", nil, fmt.Errorf("%s", lcfReason(conflicts))
	}
	if err != nil {
		return "", nil, fmt.Errorf("trial merge failed: %s: %w", output, err)
	}
	head, err := gitx.Run(temporary, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}
	tip = strings.TrimSpace(head)
	if gatedTree != "" {
		mergedTree, err := gitx.Run(temporary, "rev-parse", "HEAD^{tree}")
		if err != nil || strings.TrimSpace(mergedTree) != gatedTree {
			return "", nil, fmt.Errorf("merge tree changed after the merge gate; main is unchanged")
		}
	}
	if err = landLocalChecks(ctx, cfg, main, temporary, tip, print, json, emit); err != nil {
		return "", nil, err
	}
	currentMain, e1 := gitx.Run(main, "rev-parse", "HEAD")
	currentBlock, e2 := gitx.Run(main, "rev-parse", "refs/heads/"+branch)
	currentBranch, e3 := gitx.Run(main, "symbolic-ref", "-q", "HEAD")
	if e1 != nil || e2 != nil || e3 != nil || currentBranch != mainBranch || currentMain != mainHead || currentBlock != blockHead || gatesCleanTree(main) == "" || !landLocalUnchanged(temporary, tip) {
		return "", nil, fmt.Errorf("merge parents or checked tree changed during local checks; main is unchanged")
	}
	return tip, resolved, nil
}

// Checks may create build artifacts. Only changes to the checked commit or its
// tracked contents invalidate the tree; the disposable worktree owns artifacts.
func landLocalUnchanged(cwd, tip string) bool {
	status, e1 := gitx.Run(cwd, "status", "--porcelain", "--untracked-files=no")
	head, e2 := gitx.Run(cwd, "rev-parse", "HEAD")
	return e1 == nil && e2 == nil && status == "" && strings.TrimSpace(head) == tip
}
