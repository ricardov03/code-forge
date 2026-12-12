package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/whatsnew"
)

// Maintenance files append steps at init; only project upgrades execute them.
type firstRunCtx struct {
	ProjectRoot, From, To string
	Stderr                io.Writer
}
type firstRunStep func(firstRunCtx) []string

var firstRunSteps []firstRunStep

type firstRunStamp struct {
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
	At       string `json:"at"`
}

func firstRunSkipped(args []string) bool {
	if version == "dev" || version == "" || os.Getenv("CODE_FORGE_HOOK") != "" || len(args) == 0 {
		return true
	}
	switch args[0] {
	case "internal", "help", "--help", "-h", "version", "--version", "-v":
		return true
	case "hook":
		if len(args) > 1 && (args[1] == "check-changelog" || args[1] == "pre-commit" || args[1] == "pre-push") {
			return true
		}
	case "review":
		for _, arg := range args[1:] {
			if arg == "--staged" || arg == "--staged=true" {
				return true
			}
		}
	}
	for _, arg := range args[1:] {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

// Main checkouts need no subprocess. Linked worktrees resolve their shared
// checkout through git's common dir, never through their own config or stamp.
func firstRunProject(cwd string) (string, error) {
	for dir := cwd; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(filepath.Join(dir, ".git"))
		if err == nil {
			root := dir
			if !info.IsDir() {
				common, err := gitx.Run(cwd, "rev-parse", "--git-common-dir")
				if err != nil {
					return "", err
				}
				common = strings.TrimSpace(common)
				if !filepath.IsAbs(common) {
					common = filepath.Join(cwd, common)
				}
				root = filepath.Dir(filepath.Clean(common))
			}
			if _, err := os.Stat(filepath.Join(root, ".code-forge.yml")); os.IsNotExist(err) {
				return "", nil
			} else if err != nil {
				return "", err
			}
			return root, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", nil
		}
	}
}

func firstRunRead(path string) (firstRunStamp, error) {
	var stamp firstRunStamp
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return stamp, nil
	}
	if err != nil {
		return stamp, err
	}
	err = json.Unmarshal(data, &stamp)
	return stamp, err
}

func firstRunAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".first-run-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func firstRunSave(path, current, previous string) error {
	data, err := json.Marshal(firstRunStamp{current, previous, time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return firstRunAtomic(path, append(data, '\n'))
}

func firstRunGlobal(path string, quiet bool, stderr io.Writer) error {
	return filelock.WithLock("first-run:"+path, func() error {
		old, err := firstRunRead(path)
		if err != nil || old.Version == version {
			return err
		}
		if err := firstRunSave(path, version, old.Version); err != nil {
			return err
		}
		if old.Version != "" && !quiet {
			action := "updated"
			if compareVersions(strings.TrimPrefix(old.Version, "v"), strings.TrimPrefix(version, "v")) > 0 {
				action = "downgraded"
			}
			fmt.Fprintf(stderr, "code-forge %s %s → %s\n", action, old.Version, version)
		}
		return nil
	}, filelock.Options{})
}

// Notice failures are deliberately best effort: the routed verb still runs.
func firstRunNotice(args []string, stderr io.Writer) {
	if firstRunSkipped(args) {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	root, err := firstRunProject(cwd)
	if err != nil {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return
	}
	global := filepath.Join(home, ".code-forge", "last-version.json")
	if root == "" {
		// init records a new project silently after it creates the config.
		old, err := firstRunRead(global)
		if err == nil && old.Version != version {
			_ = firstRunGlobal(global, args[0] == "init", stderr)
		}
		return
	}
	stampPath := filepath.Join(root, ".code-forge", "last-version.json")
	old, err := firstRunRead(stampPath)
	if err != nil || old.Version == version {
		return
	}
	_ = filelock.WithLock("first-run:"+stampPath, func() error {
		old, err := firstRunRead(stampPath)
		if err != nil || old.Version == version {
			return err
		}
		from := old.Version

		// Adopted B1309 brief rules 3 and 5: an existing configured project
		// without a stamp uses global.version (or global.previous when it
		// already equals Y), otherwise X is "unknown". Both an older X and
		// unknown X MUST write the digest, print the notice and run steps.
		// Only init-created projects start silently (rule 8, firstRunInit).
		if from == "" {
			g, err := firstRunRead(global)
			if err != nil {
				return err
			}
			from = g.Version
			if from == version {
				from = g.Previous
			}
		}
		if from == "" {
			from = "unknown"
		}
		if from == version {
			return firstRunSave(stampPath, version, "")
		}
		if from != "unknown" && compareVersions(strings.TrimPrefix(from, "v"), strings.TrimPrefix(version, "v")) > 0 {
			fmt.Fprintf(stderr, "code-forge downgraded %s → %s\n", from, version)
		} else {
			pkg, ok := upgradePackageRoot()
			if !ok {
				return fmt.Errorf("package root unavailable")
			}
			digest, err := whatsnew.DigestFile(filepath.Join(pkg, "CHANGELOG.md"), from, version)
			if err != nil {
				return err
			}
			path := filepath.Join(root, ".code-forge", "whats-new.md")
			if err := firstRunAtomic(path, []byte(digest)); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "code-forge updated %s → %s: read %s\n", from, version, path)
			ctx := firstRunCtx{root, from, version, stderr}
			for _, step := range firstRunSteps {
				for _, line := range step(ctx) {
					fmt.Fprintln(stderr, line)
				}
			}
		}
		if err := firstRunSave(stampPath, version, ""); err != nil {
			return err
		}
		return firstRunGlobal(global, true, stderr)
	}, filelock.Options{})
}

func firstRunInit(configFile string) {
	if version == "dev" || version == "" || os.Getenv("CODE_FORGE_HOOK") != "" || configFile == "" {
		return
	}
	root, err := firstRunProject(filepath.Dir(configFile))
	if err != nil || root == "" {
		return
	}
	path := filepath.Join(root, ".code-forge", "last-version.json")
	_ = filelock.WithLock("first-run:"+path, func() error {
		old, err := firstRunRead(path)
		if err != nil || old.Version == version {
			return err
		}
		return firstRunSave(path, version, "")
	}, filelock.Options{})
}
