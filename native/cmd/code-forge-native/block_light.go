package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
)

var lightSecretPath = regexp.MustCompile(`(?i)(^|/)\.env|\.(pem|key|p12)$|(^|/)(credentials|id_rsa|id_ed25519|id_ecdsa)`)

// lightLimits is Node's light block check, shared by block ready and block
// close: the block's owned changed files and their diff +/- lines against the
// base, measured against light.max_files (5) and light.max_lines (300). It
// returns the light_limits blocker when either limit is passed. ok is false
// for a path or diff the Node packet reader refuses with its own diagnostic.
func lightLimits(top, base, prefix string, entry ledger.Object, changed []string, cfg map[string]any) ([]gatecheck.Blocker, bool) {
	lines, count := 0, 0
	if entry.Get("kind") == "trivial" {
		owned, _ := entry.Get("owned_files").([]any)
		if len(owned) > 2 {
			return []gatecheck.Blocker{{Code: "trivial_limits", Detail: "trivial owns at most two files; reopen as code at attempt n+1"}}, true
		}
		for _, v := range owned {
			if f, ok := v.(string); !ok || review.RulesRisk(f, 0, 0, cfg) != 0 {
				return []gatecheck.Blocker{{Code: "trivial_limits", Detail: "trivial requires risk zero and no path floor; reopen as code at attempt n+1"}}, true
			}
		}
	}
	for _, file := range changed {
		if !gatecheck.Owns(prefix, entry, file) {
			continue
		}
		if strings.ContainsAny(file, "*?[]") || strings.HasPrefix(file, ":") || lightSecretPath.MatchString(file) {
			return nil, false
		}
		count++
		env := append(gitx.ChildEnv(), "GIT_LITERAL_PATHSPECS=1")
		listed, e := gitx.WithEnv(top, env, "ls-files", "-z", "--", file)
		if e != nil {
			return nil, false
		}
		argv := []string{"diff", "--no-color", "--no-ext-diff", base, "--", file}
		if listed == "" {
			argv = []string{"diff", "--no-color", "--no-ext-diff", "--no-index", "--", "/dev/null", file}
		}
		diff, e := gitx.WithEnv(top, env, argv...)
		if e != nil {
			command, ok := e.(*gitx.CommandError)
			if !ok || listed != "" || command.Code != 1 {
				return nil, false
			}
		}
		hunk := false
		for _, line := range strings.Split(diff, "\n") {
			if strings.HasPrefix(line, "@@") {
				hunk = true
			} else if hunk && (strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-")) {
				lines++
			}
		}
	}
	maxFiles, maxLines := float64(5), float64(300)
	trivial := entry.Get("kind") == "trivial"
	if v, ok := blockMap(cfg["light"])["max_files"].(float64); ok {
		maxFiles = v
	}
	if v, ok := blockMap(cfg["light"])["max_lines"].(float64); ok {
		maxLines = v
	}
	if trivial {
		maxFiles, maxLines = 2, 40
	}
	if float64(count) > maxFiles || float64(lines) > maxLines {
		if trivial {
			return []gatecheck.Blocker{{Code: "trivial_limits", Detail: fmt.Sprintf("%d files, %d lines exceed trivial block limits (2 files, 40 lines); reopen as code at attempt n+1", count, lines)}}, true
		}
		return []gatecheck.Blocker{{Code: "light_limits", Detail: fmt.Sprintf("%d files, %d lines exceed light block limits", count, lines)}}, true
	}
	return nil, true
}

// A finding or a later risk/coder signal ends the trivial shortcut, even if
// another review subsequently accepts the content. Criticals remain blockers.
func trivialSignals(run, id string, entry ledger.Object, rows []gatecheck.Row, key []byte) []gatecheck.Blocker {
	if entry.Get("kind") != "trivial" {
		return nil
	}
	for _, r := range rows {
		if r["run"] != run || r["block"] != id || !gatecheck.Verified(r, key) {
			continue
		}
		signal := r["event"] == "coder.escalate" || r["event"] == "block.escalate"
		if r["event"] == "decision" && r["question"] == "risk" {
			score, ok := r["answer"].(float64)
			signal = signal || !ok || score != 0
		}
		if r["event"] == "review.result" {
			for _, k := range []string{"findings", "open"} {
				if fs, ok := r[k].([]any); ok && len(fs) > 0 {
					signal = true
				}
			}
		}
		if r["event"] == "review.round" {
			if n, ok := r["open_after"].(float64); ok && n > 0 {
				signal = true
			}
		}
		if signal {
			return []gatecheck.Blocker{{Code: "trivial_escalation", Detail: "trivial received a finding or escalation; stop and reopen as code at attempt n+1"}}
		}
	}
	return nil
}
