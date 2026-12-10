// Package gitx supplies the Node-compatible git environment and write-kit helpers.
package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/childreg"
)

type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Message }

// ChildEnv removes every inherited GIT_* variable, including hook exports.
func ChildEnv() []string {
	env := []string{}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			env = append(env, v)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
}

// CommandError retains stdout, stderr and status for callers needing Node's
// exec result. Error's text preserves the existing rebase runner's diagnostics.
type CommandError struct {
	Args   []string
	Code   int
	Stderr string
	Cause  error
}

func (e *CommandError) Error() string {
	verb := ""
	if len(e.Args) > 0 {
		verb = e.Args[0]
	}
	return fmt.Sprintf("git %s: %v: %s", verb, e.Cause, e.Stderr)
}
func (e *CommandError) Unwrap() error { return e.Cause }

// Started, when set, is called with each git child's pid right after it
// starts; the func it returns runs once the child is waited for. The doctor
// sets it to record its children in the run root's pid registry like Node's
// exec (B567).
var Started func(pid int, argv0 string) func()

// CommandTimeout bounds ordinary git calls. Tests may shorten it before
// starting any concurrent calls; production keeps the 30-second default.
var CommandTimeout = 30 * time.Second

func WithEnv(tree string, env []string, args ...string) (string, error) {
	return WithInput(tree, env, nil, args...)
}

// WithInput is WithEnv with stdin read from input (B1246: one
// `cat-file --batch` for many objects); a nil input is WithEnv's.
func WithInput(tree string, env []string, input []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	return withInputContext(ctx, tree, env, input, args...)
}

// RunContext runs git under the caller's deadline instead of the ordinary
// per-call cap, for whole-tree operations with their own bounded budget.
func RunContext(ctx context.Context, tree string, args ...string) (string, error) {
	return withInputContext(ctx, tree, ChildEnv(), nil, args...)
}

func withInputContext(ctx context.Context, tree string, env []string, input []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = tree
	cmd.Env = childreg.ChildEnv(env)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Start()
	if err == nil {
		// the doctor's own hook, else the CLI's registry (B573)
		clear := childreg.Begin(Started, cmd.Process.Pid, "git")
		err = cmd.Wait()
		clear()
	}
	out := stdout.String()
	if err != nil {
		code := -1
		if e, ok := err.(*exec.ExitError); ok {
			code = e.ExitCode()
		}
		return out, &CommandError{args, code, stderr.String(), err}
	}
	return out, nil
}

func Run(tree string, args ...string) (string, error) { return WithEnv(tree, ChildEnv(), args...) }

func blockGit(tree string, args ...string) (string, error) {
	out, err := Run(tree, args...)
	if err != nil {
		code := -1
		if e, ok := err.(*CommandError); ok {
			code = e.Code
		}
		return "", &Error{"git-failed", fmt.Sprintf("git %s failed (exit %d)", args[0], code)}
	}
	return out, nil
}

func RepoTop(cwd string) (string, error) {
	out, err := blockGit(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(out))
}
