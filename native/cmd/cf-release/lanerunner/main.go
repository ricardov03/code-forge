// Command lanerunner sets up one queued maintainer lane before starting Codex.
// run-lane.sh builds this helper; it never reads or changes run registries.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var laneName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--ledger-rules" {
		os.Exit(ledgerRules(os.Stdin, os.Stdout, os.Stderr))
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(runLane(os.Args[1:], root, os.Stderr))
}

func runLane(args []string, root string, stderr io.Writer) int {
	if len(args) != 3 || !laneName.MatchString(args[0]) {
		fmt.Fprintln(stderr, "usage: lanerunner <lane> <worktree> <prompt-file>")
		return 2
	}
	lane, wt, pf := args[0], args[1], args[2]
	out := filepath.Join(root, "plans", "tools", "forge", "p4", "codex", "out")
	if err := os.MkdirAll(out, 0755); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	log, err := os.OpenFile(filepath.Join(out, lane+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	defer log.Close()
	fail := func(err error) int { fmt.Fprintln(io.MultiWriter(stderr, log), "lane setup:", err); return 2 }
	prompt, err := os.ReadFile(laneAbs(root, pf))
	if err != nil {
		return fail(err)
	}
	selected, err := laneWorktree(root, laneAbs(root, wt), string(prompt))
	if err != nil {
		return fail(err)
	}
	fmt.Fprintln(log, "lane worktree:", selected)
	// Close already accepts --transcript. Preserve pure Codex JSONL separately
	// from setup/diagnostics so its scanner sees commands, not quoted prompts.
	transcriptPath := filepath.Join(out, lane+".jsonl")
	// The worktree, rather than the queue name, identifies a continued lane.
	// Keep the original path so a renamed continuation and close retries scan
	// the earlier commands as well as the new stream, without changing run state.
	canonical, err := filepath.EvalSymlinks(selected)
	if err != nil {
		return fail(err)
	}
	pointer := filepath.Join(canonical, ".code-forge", "lane-transcript")
	if data, err := os.ReadFile(pointer); err == nil {
		transcriptPath = strings.TrimSpace(string(data))
		if !filepath.IsAbs(transcriptPath) {
			return fail(fmt.Errorf("lane transcript pointer must name an absolute path"))
		}
	} else if !os.IsNotExist(err) {
		return fail(err)
	}
	transcript, err := os.OpenFile(transcriptPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fail(err)
	}
	defer transcript.Close()
	if err := os.MkdirAll(filepath.Dir(pointer), 0755); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(pointer, []byte(transcriptPath+"\n"), 0600); err != nil {
		return fail(err)
	}
	quotedPath := "'" + strings.ReplaceAll(transcriptPath, "'", "'\"'\"'") + "'"
	prompt = append(prompt, []byte("\n\nLane coder transcript: "+transcriptPath+
		"\nFor every block close (including retries), pass --transcript "+quotedPath+
		". This is the live Codex command transcript accepted by close; keep it intact.\n")...)
	cmd := exec.Command("codex", "exec", "--json", "-s", "danger-full-access", "-m", "gpt-6.1-sol", "-c", "model_reasoning_effort=high", "-C", selected, "-o", filepath.Join(out, lane+".last.md"), "-")
	cmd.Stdin = strings.NewReader(string(prompt))
	cmd.Dir, cmd.Env = root, append(laneChildEnv(), "CODE_FORGE_TRANSCRIPT="+transcriptPath)
	cmd.Stdout, cmd.Stderr = io.MultiWriter(transcript, log), log
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(log, "codex:", err)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 2
	}
	return 0
}

func laneAbs(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}

// Parent CLI run ids and Git hook repository selectors must not leak into a
// child lane, including the git commands that register its worktree.
func laneChildEnv() []string {
	drop := map[string]bool{"CODE_FORGE_RUN_ID": true, "CODE_FORGE_TRANSCRIPT": true, "GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_PREFIX": true, "GIT_OBJECT_DIRECTORY": true, "GIT_COMMON_DIR": true, "GIT_ALTERNATE_OBJECT_DIRECTORIES": true, "GIT_IMPLICIT_WORK_TREE": true, "GIT_TERMINAL_PROMPT": true}
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !drop[k] {
			env = append(env, e)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0")
}

func laneGit(root string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir, c.Env = root, laneChildEnv()
	out, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func laneWorktree(root, wt, prompt string) (string, error) {
	fields := map[string]string{}
header:
	for _, line := range strings.Split(prompt, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if strings.TrimSpace(line) == "" && len(fields) == 0 {
			continue
		}
		if !ok {
			break
		}
		switch key {
		case "base", "branch", "worktree", "continue-run":
		default:
			break header
		}
		if _, dup := fields[key]; dup {
			return "", fmt.Errorf("duplicate %s: line", key)
		}
		value = strings.TrimSpace(value)
		if value == "" {
			return "", fmt.Errorf("empty %s: line", key)
		}
		fields[key] = value
	}
	if path := fields["worktree"]; path != "" {
		wt = laneAbs(root, path)
	}
	if source := fields["continue-run"]; source != "" {
		if fields["base"] != "" || fields["branch"] != "" {
			return "", fmt.Errorf("continue-run: cannot combine with base: or branch:")
		}
		source, err := filepath.EvalSymlinks(laneAbs(root, source))
		if err != nil {
			return "", err
		}
		top, err := laneGit(source, "rev-parse", "--show-toplevel")
		if err != nil {
			return "", err
		}
		canonicalTop, err := filepath.EvalSymlinks(top)
		if err != nil {
			return "", err
		}
		if canonicalTop != source {
			return "", fmt.Errorf("continue-run: must name a Git worktree root")
		}
		common, err := laneCommon(root)
		if err != nil {
			return "", err
		}
		other, err := laneCommon(source)
		if err != nil {
			return "", err
		}
		if common != other {
			return "", fmt.Errorf("continue-run: belongs to a different repository")
		}
		if _, err := os.Lstat(wt); err == nil {
			resolved, err := filepath.EvalSymlinks(wt)
			if err != nil {
				return "", err
			}
			if resolved != source {
				return "", fmt.Errorf("continuation path %s already exists for another worktree", wt)
			}
		} else if !os.IsNotExist(err) {
			return "", err
		} else {
			if err := os.MkdirAll(filepath.Dir(wt), 0755); err != nil {
				return "", err
			}
			if err := os.Symlink(source, wt); err != nil {
				return "", err
			}
		}
		return wt, nil
	}
	if fields["base"] == "" || fields["branch"] == "" {
		return "", fmt.Errorf("new run requires base: and branch:; same-run continuation requires continue-run:")
	}
	if _, err := os.Lstat(wt); err == nil {
		return "", fmt.Errorf("new-run worktree path %s already exists; use an unused path", wt)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	branch, base := fields["branch"], fields["base"]
	if branch == "main" {
		return "", fmt.Errorf("new-run branch must not be main")
	}
	if _, err := laneGit(root, "check-ref-format", "--branch", branch); err != nil {
		return "", err
	}
	if strings.HasPrefix(base, "-") {
		return "", fmt.Errorf("invalid base: %s", base)
	}
	sha, err := laneGit(root, "rev-parse", "--verify", base+"^{commit}")
	if err != nil {
		return "", err
	}
	if _, err := laneGit(root, "worktree", "add", "-b", branch, wt, sha); err != nil {
		return "", err
	}
	return wt, nil
}

func laneCommon(root string) (string, error) {
	path, err := laneGit(root, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(laneAbs(root, path))
}
