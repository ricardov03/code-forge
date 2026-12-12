package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/refguard"
)

func init() {
	firstRunSteps = append(firstRunSteps, firstRunHooks, firstRunConfig)
}

// firstRunHookMode reads only the literal commands emitted by our builders;
// never evaluate a hook as shell code to discover its settings.
func firstRunHookMode(script string, push bool) (max string, ok bool) {
	for _, line := range strings.Split(script, "\n") {
		if !push && line == `exec "$cf" hook check-changelog` {
			return "", true
		}
		prefix := `exec "$cf" hook pre-commit --max `
		if push {
			prefix = `exec "$cf" hook pre-push --max `
		} else if strings.HasPrefix(line, `exec "$cf" review --staged --max `) {
			// Hooks installed before deferred review (B1238).
			prefix = `exec "$cf" review --staged --max `
		}
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		value := strings.TrimPrefix(line, prefix)
		if push {
			var found bool
			value, found = strings.CutSuffix(value, ` "$@"`)
			if !found {
				return "", false
			}
		}
		if !reviewMaxRe.MatchString(value) {
			return "", false
		}
		return strings.TrimSuffix(value, "s"), true
	}
	return "", false
}

func firstRunHooks(ctx firstRunCtx) []string {
	root := ctx.ProjectRoot
	// The context resolves to the main checkout. Refuse a linked gitdir even
	// if a future caller accidentally supplies a block checkout here.
	common, err := refguard.CommonDir(root)
	if err != nil {
		return nil
	}
	gitdir, err := hookGitPath(root, "--git-dir")
	if err != nil || gitdir != common {
		return nil
	}
	hooks, err := refguard.HooksDir(root)
	if err != nil {
		return nil
	}
	hooks, err = filepath.EvalSymlinks(hooks)
	if err != nil {
		return nil // No installed hooks directory.
	}
	linked := filepath.Join(common, "worktrees")
	if hooks == linked || strings.HasPrefix(hooks, linked+string(filepath.Separator)) {
		return nil
	}
	binary, err := os.Executable()
	if err == nil {
		binary, err = filepath.EvalSymlinks(binary)
	}
	if err != nil {
		return nil
	}
	var lines []string
	for _, hook := range []struct {
		name, tag string
		push      bool
	}{{"pre-commit", hookTag, false}, {"pre-push", hookPushTag, true}} {
		target := filepath.Join(hooks, hook.name)
		data, err := os.ReadFile(target)
		if err != nil {
			continue
		}
		script := string(data)
		if !strings.Contains("\n"+script, "\n"+hook.tag+"\n") || strings.Contains("\n"+script, "\ncf="+hookQuote(binary)+"\n") {
			continue
		}
		max, ok := firstRunHookMode(script, hook.push)
		if !ok {
			lines = append(lines, "hook: cannot read "+hook.name+" mode; run code-forge hook install to refresh it")
			continue
		}
		script, mode := hookScript(binary, max), "changelog-only"
		if hook.push {
			script = hookPushScript(binary, max)
		}
		if max != "" {
			mode = "max " + max
		}
		if err := hookWriteScript(target, script); err != nil {
			lines = append(lines, "hook: cannot re-pin "+hook.name+"; run code-forge hook install to refresh it")
			continue
		}
		lines = append(lines, fmt.Sprintf("re-pinned %s hook to %s (%s)", hook.name, binary, mode))
	}
	return lines
}

func firstRunConfig(ctx firstRunCtx) (lines []string) {
	defer func() {
		if recover() != nil {
			lines = []string{"config: not checked; check it with: code-forge config fix --dry-run"}
		}
	}()
	var output bytes.Buffer
	// Send both normal results and diagnostic lines to the notice's stderr.
	// A fixer refusal is advisory and must never prevent the requested verb.
	_ = cfxCommand(&output, &output, filepath.Join(ctx.ProjectRoot, config.Filename), true)
	return strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
}
