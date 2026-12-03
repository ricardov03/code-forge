package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func b848Git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := gitx.Run(repo, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}
func b848Setup(t *testing.T, command string) (string, string, string) {
	t.Helper()
	home, repo, _ := b844Setup(t)
	if c, o, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 0 {
		t.Fatalf("approve %d %s %s", c, o, e)
	}
	cfg := ledger.Object{{Key: "mvp", Value: ledger.Object{{Key: "release", Value: ledger.Object{{Key: "tag", Value: "mvp-test"}}}, {Key: "run_check", Value: ledger.Object{{Key: "command", Value: command}, {Key: "timeout", Value: "1s"}}}}}, {Key: "gates", Value: ledger.Object{{Key: "test", Value: []any{"sh", "-c", "true"}}}}}
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Set("config", ledger.Object{{Key: "hash", Value: "test"}, {Key: "snapshots", Value: ledger.Object{{Key: "test", Value: cfg}}}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	b848Git(t, repo, "init", "-q")
	b848Git(t, repo, "config", "user.name", "Fixture")
	b848Git(t, repo, "config", "user.email", "fixture@example.invalid")
	writeHomeFile(t, repo, "CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- Existing item.\n")
	writeHomeFile(t, repo, ".gitignore", ".code-forge/\n")
	b848Git(t, repo, "add", ".")
	b848Git(t, repo, "commit", "-qm", "B1: working application")
	head := b848Git(t, repo, "rev-parse", "HEAD")
	if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "block.landed"}, {Key: "block", Value: "B1"}, {Key: "main", Value: head}}); err != nil {
		t.Fatal(err)
	}
	configured := map[string]any{"test": []any{"sh", "-c", "true"}}
	p, _ := gates.Resolve(repo, configured)
	stamp := gatesFullStamp(gates.TreeStamp(repo), p, configured, nil)
	if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "scope", Value: "full"}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: "test"}, {Key: "ok", Value: true}, {Key: "skipped", Value: false}, {Key: "full_stamp", Value: stamp}}}}}); err != nil {
		t.Fatal(err)
	}
	return home, repo, head
}
func TestB848Release(t *testing.T) {
	fakeBin := t.TempDir()
	deployMarker := filepath.Join(fakeBin, "deployed")
	if err := os.WriteFile(filepath.Join(fakeBin, "deploy"), []byte("#!/bin/sh\ntouch '"+deployMarker+"'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := exec.LookPath("deploy"); err != nil {
		t.Fatal(err)
	}
	home, repo, head := b848Setup(t, "test -f CHANGELOG.md")
	// A local remote has a receive hook that records any attempted push.
	remote := t.TempDir()
	b848Git(t, remote, "init", "--bare", "-q")
	marker := filepath.Join(remote, "pushed")
	if err := os.WriteFile(filepath.Join(remote, "hooks/pre-receive"), []byte("#!/bin/sh\ntouch '"+marker+"'\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	b848Git(t, repo, "remote", "add", "origin", remote)
	b1066Grant(t, home) // The delegate may release under an active grant.
	c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design", "--json")
	if c != 0 {
		t.Fatalf("release %d %s %s", c, o, e)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(o), &result); err != nil {
		t.Fatal(err)
	}
	tip := b848Git(t, repo, "rev-parse", "HEAD")
	if tip == head || result["tag"] != "mvp-test" || result["commit"] != tip || b848Git(t, repo, "rev-parse", "mvp-test") != tip {
		t.Fatalf("release result %s", o)
	}
	body, err := os.ReadFile(filepath.Join(repo, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "## [mvp-test]") || strings.Count(string(body), "B1: working application") != 1 || !strings.Contains(string(body), "Existing item.") {
		t.Fatalf("changelog %s", body)
	}
	if b848Git(t, repo, "status", "--porcelain") != "" || b848Git(t, repo, "show", "--format=", "--name-only", "HEAD") != "CHANGELOG.md" {
		t.Fatalf("release status=%q files=%q", b848Git(t, repo, "status", "--porcelain"), b848Git(t, repo, "show", "--format=", "--name-only", "HEAD"))
	}
	rows := b844Rows(t, home, "mvp.released")
	if len(rows) != 1 || rows[0]["commit"] != tip || rows[0]["tag"] != "mvp-test" {
		t.Fatalf("signed release %v", rows)
	}
	if _, err := os.Stat(deployMarker); !os.IsNotExist(err) {
		t.Fatal("release deployed")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("release pushed")
	}
	// Simulate interruption after publication, before the released row persists.
	ledgerPath := filepath.Join(home, ".code-forge/ledger/repo.jsonl")
	data, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	kept := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		var row map[string]any
		_ = json.Unmarshal([]byte(line), &row)
		if row["event"] != "mvp.released" {
			kept = append(kept, line)
		}
	}
	writeHomeFile(t, home, ".code-forge/ledger/repo.jsonl", strings.Join(kept, "\n"))
	if c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design"); c != 0 || b848Git(t, repo, "rev-parse", "HEAD") != tip || len(b844Rows(t, home, "mvp.released")) != 1 {
		t.Fatalf("resume %d %s %s", c, o, e)
	}
	if c, _, _ := runCaptured(t, "mvp", "release", "--run", "r-design"); c != 1 || len(b844Rows(t, home, "mvp.released")) != 1 {
		t.Fatal("repeat release was not refused")
	}
}
func TestB848Refusals(t *testing.T) {
	for _, mode := range []string{"check", "timeout", "unlanded", "partial", "stale", "dirty", "tag", "missing-command"} {
		t.Run(mode, func(t *testing.T) {
			command := "true"
			if mode == "check" {
				command = "exit 7"
			}
			if mode == "timeout" {
				command = "exec sleep 5"
			}
			if mode == "missing-command" {
				command = ""
			}
			home, repo, head := b848Setup(t, command)
			want := "run_check"
			switch mode {
			case "unlanded":
				// A later signed lifecycle event revokes earlier land evidence.
				_, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}})
				if err != nil {
					t.Fatal(err)
				}
				want = "B1"
			case "partial":
				data, err := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
				if err != nil {
					t.Fatal(err)
				}
				lines := []string{}
				for _, line := range strings.Split(string(data), "\n") {
					var r map[string]any
					_ = json.Unmarshal([]byte(line), &r)
					if r["event"] != "gate.done" {
						lines = append(lines, line)
					}
				}
				writeHomeFile(t, home, ".code-forge/ledger/repo.jsonl", strings.Join(lines, "\n"))
				_, err = state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "gate.done"}, {Key: "scope", Value: "changed"}, {Key: "all_ok", Value: true}})
				if err != nil {
					t.Fatal(err)
				}
				want = "full green gate"
			case "stale":
				writeHomeFile(t, repo, "app.go", "package app\n")
				b848Git(t, repo, "add", "app.go")
				b848Git(t, repo, "commit", "-qm", "changed app")
				head = b848Git(t, repo, "rev-parse", "HEAD")
				want = "full green gate"
			case "dirty":
				writeHomeFile(t, repo, "untracked.txt", "pending")
				want = "clean"
			case "tag":
				b848Git(t, repo, "tag", "mvp-test")
				want = "tag"
			}
			before, err := os.ReadFile(filepath.Join(repo, "CHANGELOG.md"))
			if err != nil {
				t.Fatal(err)
			}
			c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design")
			if c != 1 || !strings.Contains(e, want) {
				t.Fatalf("refusal %d %s %s want %q", c, o, e, want)
			}
			after, _ := os.ReadFile(filepath.Join(repo, "CHANGELOG.md"))
			if string(before) != string(after) || b848Git(t, repo, "rev-parse", "HEAD") != head || len(b844Rows(t, home, "mvp.released")) != 0 {
				t.Fatal("failed release changed repository or evidence")
			}
			if mode != "tag" && b848Git(t, repo, "tag", "--list") != "" {
				t.Fatal("failed release tagged")
			}
		})
	}
}
func TestB848Config(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	fixed := cfxRun("old.yml", b791Fixed)
	if fixed.unsafe != "" || fixed.loadErr != "" {
		t.Fatalf("fixer %v", fixed)
	}
	if fixed.after != b791Fixed || len(fixed.applied) != 0 {
		t.Fatalf("fixer added optional release defaults: %s", fixed.after)
	}
	cfg, _, err := config.ParseTextOrdered(fixed.after, "old.yml")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := cfg["mvp"].(map[string]any)
	if _, present := m["release"]; present {
		t.Fatalf("fixer added release policy %v", m)
	}
	if _, present := m["run_check"]; present {
		t.Fatalf("fixer added run check policy %v", m)
	}
	if err := config.ValidateSchema(cfg, ""); err != nil {
		t.Fatal(err)
	}
	if again := cfxRun("old.yml", fixed.after); again.after != fixed.after {
		t.Fatal("non-idempotent fixer")
	}
	for _, policy := range []string{
		"  release:\n    tag: custom # keep\n",
		"  run_check:\n    command: echo ok # keep\n",
		"  run_check:\n    timeout: 5m # keep\n",
	} {
		original := b791Fixed + policy
		if got := cfxRun("old.yml", original); got.after != original || got.unsafe != "" || got.loadErr != "" || len(got.applied) != 0 || len(got.left) != 0 {
			t.Fatalf("fixer changed explicit policy: %+v", got)
		}
	}
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if side.code != 0 {
		t.Fatalf("init %d %s", side.code, side.stderr)
	}
	template := strings.Split(b939Config(t, side), "\nhome:\n")[0]
	generated, _, err := config.ParseTextOrdered(template, ".code-forge.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := config.ValidateSchema(generated, ""); err != nil {
		t.Fatal(err)
	}
	m, _ = generated["mvp"].(map[string]any)
	rel, _ := m["release"].(map[string]any)
	check, _ := m["run_check"].(map[string]any)
	if rel["tag"] != "mvp-1.0.0" || check["command"] != "" || check["timeout"] != "2m" {
		t.Fatalf("init release defaults %v", m)
	}
}

func TestB848ChangelogHeadings(t *testing.T) {
	for _, body := range []string{"## [0.9]\n\n- Old.\n", "## [Unreleased]\n\n- Pending.\n\n## [0.9]\n\n- Old.\n", ""} {
		t.Run(body, func(t *testing.T) {
			home, repo, _ := b848Setup(t, "true")
			writeHomeFile(t, repo, "CHANGELOG.md", body)
			b848Git(t, repo, "add", "CHANGELOG.md")
			b848Git(t, repo, "commit", "-qm", "changelog shape")
			// CHANGELOG is documentation, so the app's full gate fingerprint stays valid.
			if c, o, e := runCaptured(t, "mvp", "release", "--run", "r-design"); c != 0 {
				t.Fatalf("release %d %s %s", c, o, e)
			}
			data, err := os.ReadFile(filepath.Join(repo, "CHANGELOG.md"))
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			release, old := strings.Index(text, "## [mvp-test]"), strings.Index(text, "## [0.9]")
			if release < 0 || (old >= 0 && release > old) || strings.HasPrefix(text, "\n") || !strings.Contains(text, strings.TrimSpace(body)) && !strings.Contains(body, "Unreleased") {
				t.Fatalf("section order %q", text)
			}
			if len(b844Rows(t, home, "mvp.released")) != 1 {
				t.Fatal("missing release")
			}
		})
	}
}
