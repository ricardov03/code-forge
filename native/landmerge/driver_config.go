package landmerge

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/pkgroot"
)

// B990b: code-forge sets merge.union.driver itself instead of a manual
// `git config` step. The line names this install's binary and falls back to
// git's own union merge when that binary is gone or does not know
// `land merge-driver` (an older release, a removed dev build), so the line
// preserves real driver refusals (exit 1), including duplicate block entries.
// Missing/unusable binaries (126/127) and older usage refusals (2) use union. The repository's config file is shared by all its linked
// worktrees, so one line serves every lane of the clone.

// unionDriverMark is in every merge.union.driver line code-forge writes, and
// in the manual line docs/releasing.md gave before B990b.
const unionDriverMark = "land merge-driver %O %A %B %P"

// UnionDriverLine is the merge.union.driver value for the binary exe.
func UnionDriverLine(exe string) string {
	return shellQuote(exe) + " " + unionDriverMark + `; cf_merge_status=$?; if [ "$cf_merge_status" -eq 2 ] || [ "$cf_merge_status" -eq 126 ] || [ "$cf_merge_status" -eq 127 ]; then git merge-file --union %A %O %B; else exit "$cf_merge_status"; fi`
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// EnsureUnionDriver installs a stable launcher only when the driver is unset
// or a recognized code-forge command no longer runs. Unknown owner commands
// are preserved without executing them. Linked worktrees share this setting.
func EnsureUnionDriver(dir, exe string) (changed bool, err error) {
	base := filepath.Base(exe)
	if exe == "" || !filepath.IsAbs(exe) || !strings.HasPrefix(base, "code-forge") || strings.HasSuffix(base, ".test") {
		return false, nil
	}
	attr, err := gitx.Run(dir, "check-attr", "merge", "--", "CHANGELOG.md")
	if err != nil || strings.TrimSpace(attr) != "CHANGELOG.md: merge: union" {
		return false, nil
	}
	current, _ := gitx.Run(dir, "config", "--local", "--get", "merge.union.driver")
	current = strings.TrimRight(current, "\n")
	if current != "" {
		binary, known := unionDriverExecutable(current)
		if !known || unionDriverRuns(binary) {
			return false, nil
		}
	}
	installed := unionDriverInstall(exe)
	if installed == "" {
		return false, nil
	}
	if _, err := gitx.Run(dir, "config", "--local", "merge.union.driver", UnionDriverLine(installed)); err != nil {
		return false, err
	}
	return true, nil
}

// Recognize only our generated line or the documented simple manual command.
// Never evaluate a configured shell command to test it.
func unionDriverExecutable(line string) (string, bool) {
	prefix, _, ok := strings.Cut(line, " "+unionDriverMark)
	if !ok {
		return "", false
	}
	binary := prefix
	if strings.HasPrefix(prefix, "'") && strings.HasSuffix(prefix, "'") {
		binary = strings.ReplaceAll(prefix[1:len(prefix)-1], `'\''`, "'")
		if shellQuote(binary) != prefix {
			return "", false
		}
	} else if strings.ContainsAny(prefix, " \t\n;|&$`\\\"") {
		return "", false
	}
	if !strings.HasPrefix(filepath.Base(binary), "code-forge") {
		return "", false
	}
	return binary, line == UnionDriverLine(binary) || line == prefix+" "+unionDriverMark
}

// unionDriverProbeLimit bounds the `land merge-driver --help` run probe.
// B1215: under full-suite machine load, starting even a two-line shell
// script took up to 2.5 s (about 1 start in 300), so the old 2 s limit
// judged a working driver broken and rewrote the owner's line. A hung
// binary still fails the probe, only later.
var unionDriverProbeLimit = 10 * time.Second

func unionDriverRuns(binary string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), unionDriverProbeLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "land", "merge-driver", "--help")
	cmd.Env = gitx.ChildEnv()
	return cmd.Run() == nil
}

// Published installs have package metadata and bin/code-forge. Resolve the
// launcher's symlinks so npm upgrades keep the same stable entry point. A dev
// checkout or arbitrary scratch binary is never registered, even on PATH.
func unionDriverInstall(exe string) string {
	candidates := []string{}
	if path, err := exec.LookPath("code-forge"); err == nil {
		candidates = append(candidates, path)
	}
	candidates = append(candidates, filepath.Join(pkgroot.FromExecutable(exe), "bin", "code-forge"), exe)
	for _, candidate := range candidates {
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil || filepath.Base(real) != "code-forge" || filepath.Base(filepath.Dir(real)) != "bin" {
			continue
		}
		root := filepath.Dir(filepath.Dir(real))
		parts := "/" + filepath.ToSlash(real) + "/"
		if strings.Contains(parts, "/worktrees/") || strings.Contains(parts, "/scratch/") || strings.Contains(parts, "/scratchpad/") || pkgroot.SourceCheckout(root) {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, "package.json"))
		var metadata struct{ Name string }
		if err != nil || json.Unmarshal(data, &metadata) != nil || metadata.Name != pkgroot.MainName {
			continue
		}
		if unionDriverRuns(real) {
			return real
		}
	}
	return ""
}
