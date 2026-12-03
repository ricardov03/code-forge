package mvp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// ReleaseResult identifies the local delivery and its signed evidence.
type ReleaseResult struct {
	Tag    string   `json:"tag"`
	Commit string   `json:"commit"`
	Blocks []string `json:"blocks"`
}

// Release holds the run lock through validation, the local check and publication.
// stamps are the current full-gate fingerprints resolved by the CLI gate engine.
func Release(home, run, root string, stamps []string, now time.Time) (ReleaseResult, error) {
	result := ReleaseResult{}
	err := state.UpdateRun(home, run, func(record *ledger.Object) error {
		workspace, err := filepath.EvalSymlinks(text(record.Get("workspace")))
		canonical, e := filepath.EvalSymlinks(root)
		if err != nil || e != nil || workspace != canonical || record.Get("status") != "active" {
			return fmt.Errorf("release requires this active run's workspace")
		}
		a, err := Approved(home, run, *record)
		if err != nil {
			return err
		}
		rows, err := SignedRows(home, run, *record)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r["event"] == "mvp.released" {
				return fmt.Errorf("MVP already released")
			}
		}
		for _, story := range a.Scope.In {
			result.Blocks = append(result.Blocks, story.Block)
		}
		// A signed intent binds the prepared commit to this scope. Recover only
		// an exact publication; an unrelated pre-existing tag cannot authorize it.
		for i := len(rows) - 1; i >= 0; i-- {
			r := rows[i]
			if r["event"] != "mvp.release_intent" || r["scope_sha"] != a.ScopeSHA {
				continue
			}
			tag, _ := r["tag"].(string)
			commit, _ := r["commit"].(string)
			if tag == "" || commit == "" {
				continue
			}
			tagged, e := releaseGit(root, nil, nil, "rev-parse", "--verify", "refs/tags/"+tag)
			if e != nil || tagged != commit {
				continue
			}
			if e := releaseClean(root, commit); e != nil {
				return e
			}
			result.Tag, result.Commit = tag, commit
			return releaseRecord(home, run, record, result, a.ScopeSHA, now)
		}
		head, err := releaseGit(root, nil, nil, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		tree, err := releaseGit(root, nil, nil, "rev-parse", "HEAD^{tree}")
		if err != nil {
			return err
		}
		for _, story := range a.Scope.In {
			landed := ""
			for _, r := range rows {
				if r["block"] != story.Block {
					continue
				}
				switch r["event"] {
				case "block.landed":
					landed, _ = r["main"].(string)
				case "dispatch", "block.stopped":
					landed = ""
				}
			}
			if landed == "" {
				return fmt.Errorf("In block %s has not landed", story.Block)
			}
			if _, err := releaseGit(root, nil, nil, "merge-base", "--is-ancestor", landed, head); err != nil {
				return fmt.Errorf("In block %s is not landed in this history", story.Block)
			}
		}
		if err := releaseClean(root, head); err != nil {
			return err
		}
		if !releaseFullGate(rows, tree, stamps) {
			return fmt.Errorf("a current full green gate run is required")
		}
		cfg, ok := Config(*record)
		if !ok {
			c := obj(record.Get("config"))
			cfg = obj(obj(c.Get("snapshots")).Get(text(c.Get("hash"))))
		}
		m := obj(cfg.Get("mvp"))
		tag := text(obj(m.Get("release")).Get("tag"))
		if tag == "" {
			tag = "mvp-1.0.0"
		}
		if _, err := releaseGit(root, nil, nil, "check-ref-format", "refs/tags/"+tag); err != nil {
			return fmt.Errorf("invalid release tag")
		}
		if _, err := releaseGit(root, nil, nil, "show-ref", "--verify", "--quiet", "refs/tags/"+tag); err == nil {
			return fmt.Errorf("release tag %s already exists", tag)
		}
		check := obj(m.Get("run_check"))
		command := text(check.Get("command"))
		timeout := text(check.Get("timeout"))
		if timeout == "" {
			timeout = "2m"
		}
		duration, err := time.ParseDuration(timeout)
		if err != nil || duration <= 0 {
			return fmt.Errorf("mvp.run_check.timeout must be a positive duration")
		}
		if strings.TrimSpace(command) == "" {
			return fmt.Errorf("configure mvp.run_check.command to verify the app runs locally")
		}
		if err := releaseClean(root, head); err != nil {
			return err
		}
		if err := releaseCheck(root, command, duration); err != nil {
			return err
		}
		if err := releaseClean(root, head); err != nil {
			return err
		}
		path := filepath.Join(root, "CHANGELOG.md")
		info, err := os.Lstat(path)
		exists := err == nil
		mode := os.FileMode(0644)
		if exists {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("CHANGELOG.md must be a regular file")
			}
			mode = info.Mode().Perm()
		} else if !os.IsNotExist(err) {
			return err
		}
		old := []byte{}
		if exists {
			old, err = os.ReadFile(path)
			if err != nil {
				return err
			}
		}
		section := fmt.Sprintf("## [%s] - %s\n\n### Added\n\n", tag, now.UTC().Format("2006-01-02"))
		for _, story := range a.Scope.In {
			subject := ""
			for _, r := range rows {
				if r["event"] == "block.landed" && r["block"] == story.Block {
					sha, _ := r["main"].(string)
					subject, err = releaseGit(root, nil, nil, "show", "-s", "--format=%s", sha)
					if err != nil {
						return err
					}
				}
			}
			section += fmt.Sprintf("- %s: %s\n", story.Block, strings.TrimPrefix(subject, story.Block+": "))
		}
		section += "\n"
		content := string(old)
		// Treat headings at byte zero exactly like headings after a title.
		padded := "\n" + content
		at := strings.Index(padded, "\n## ")
		if at >= 0 && strings.HasPrefix(padded[at+1:], "## [Unreleased]") {
			next := strings.Index(padded[at+2:], "\n## ")
			if next < 0 {
				at = len(content)
			} else {
				at = at + 1 + next
			}
		} else if at < 0 {
			at = len(content)
		}
		prefix := strings.TrimRight(content[:at], "\n")
		if prefix != "" {
			prefix += "\n\n"
		}
		content = prefix + section + strings.TrimLeft(content[at:], "\n")
		commit, err := releaseCommit(root, head, tag, []byte(content), old, exists, mode, func(commit string) error {
			_, e := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "mvp.release_intent"}, {Key: "scope_sha", Value: a.ScopeSHA}, {Key: "tag", Value: tag}, {Key: "commit", Value: commit}})
			return e
		})
		if err != nil {
			return err
		}
		result.Tag, result.Commit = tag, commit
		return releaseRecord(home, run, record, result, a.ScopeSHA, now)
	})
	return result, err
}

func releaseRecord(home, run string, record *ledger.Object, result ReleaseResult, scopeSHA string, now time.Time) error {
	row := ledger.Object{{Key: "event", Value: "mvp.released"}, {Key: "ts", Value: now.UTC().Format(time.RFC3339Nano)}, {Key: "tag", Value: result.Tag}, {Key: "commit", Value: result.Commit}, {Key: "scope_sha", Value: scopeSHA}, {Key: "blocks", Value: result.Blocks}}
	if _, err := state.WriteSigned(home, run, row); err != nil {
		return fmt.Errorf("local release %s at %s completed but signing failed; retry to resume: %w", result.Tag, result.Commit, err)
	}
	record.Set("mvp_release", row)
	return nil
}

func releaseFullGate(rows []map[string]any, tree string, stamps []string) bool {
	for _, r := range rows {
		if r["event"] != "gate.done" || r["scope"] != "full" || r["all_ok"] != true || r["cancelled"] == true || r["flaky"] != nil {
			continue
		}
		if t, ok := r["tree"].(string); ok && t != tree {
			continue
		}
		results, _ := r["results"].([]any)
		tests, green := 0, true
		for _, raw := range results {
			result, ok := raw.(map[string]any)
			if !ok || result["ok"] != true || result["timed_out"] == true || result["cancelled"] == true || result["flaky"] != nil {
				green = false
				break
			}
			if result["gate"] == "test" {
				tests++
				match := false
				for _, stamp := range stamps {
					if stamp != "" && result["full_stamp"] == stamp {
						match = true
					}
				}
				green = green && match && result["skipped"] == false
			}
		}
		if green && tests == 1 {
			return true
		}
	}
	return false
}
func releaseClean(root, head string) error {
	status, err := releaseGit(root, nil, nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	current, err := releaseGit(root, nil, nil, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if status != "" || current != head {
		return fmt.Errorf("release requires a clean, unchanged repository")
	}
	return nil
}
func releaseCheck(root, command string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = root
	cmd.Env = gitx.ChildEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	defer func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}()
	// Keep check output off JSON stdout and out of memory; the exit is the contract.
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("mvp.run_check timed out after %s", timeout)
		}
		return fmt.Errorf("mvp.run_check failed: %w", err)
	}
	return nil
}
func releaseGit(root string, env []string, input []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	cmd.Env = append(gitx.ChildEnv(), env...)
	cmd.Stdin = strings.NewReader(string(input))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// Prepare objects in an alternate index, then atomically publish the branch and
// tag together. No release ref exists if the compare-and-swap transaction fails.
func releaseCommit(root, head, tag string, content, old []byte, exists bool, mode os.FileMode, beforePublish func(string) error) (string, error) {
	index, err := releaseGit(root, nil, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(index) {
		index = filepath.Join(root, index)
	}
	lock := index + ".lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	original, err := os.ReadFile(index)
	if err == nil {
		_, err = f.Write(original)
	}
	closeErr := f.Close()
	defer os.Remove(lock)
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	env := []string{"GIT_INDEX_FILE=" + lock}
	blob, err := releaseGit(root, env, content, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	gitMode := "100644"
	if mode&0111 != 0 {
		gitMode = "100755"
	}
	if _, err = releaseGit(root, env, nil, "update-index", "--add", "--cacheinfo", gitMode, blob, "CHANGELOG.md"); err != nil {
		return "", err
	}
	tree, err := releaseGit(root, env, nil, "write-tree")
	if err != nil {
		return "", err
	}
	commit, err := releaseGit(root, env, nil, "commit-tree", tree, "-p", head, "-m", "Release MVP "+tag)
	if err != nil {
		return "", err
	}
	if err := beforePublish(commit); err != nil {
		return "", err
	}
	// Explicit branch ref prevents a concurrent branch switch redirecting HEAD.
	branch, err := releaseGit(root, nil, nil, "symbolic-ref", "HEAD")
	if err != nil {
		return "", fmt.Errorf("release requires a branch: %w", err)
	}
	path := filepath.Join(root, "CHANGELOG.md")
	if err = os.WriteFile(path, content, mode); err != nil {
		return "", err
	}
	transaction := fmt.Sprintf("start\nupdate %s %s %s\ncreate refs/tags/%s %s\nprepare\ncommit\n", branch, commit, head, tag, commit)
	if _, err = releaseGit(root, nil, []byte(transaction), "update-ref", "--stdin"); err != nil {
		var rollback error
		if exists {
			rollback = os.WriteFile(path, old, mode)
		} else {
			rollback = os.Remove(path)
		}
		if rollback != nil {
			return "", fmt.Errorf("%w; restoring CHANGELOG: %v", err, rollback)
		}
		return "", err
	}
	if err = os.Rename(lock, index); err != nil {
		return "", fmt.Errorf("release %s committed at %s; index publication failed: %w", tag, commit, err)
	}
	return commit, nil
}
