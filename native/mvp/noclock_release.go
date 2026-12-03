package mvp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// ReleaseNoClock releases only the first undelivered module. It uses the same
// full-gate, local-check and atomic Git publication helpers as ordinary release.
func ReleaseNoClock(home, run, root string, stamps []string, now time.Time) (ReleaseResult, error) {
	result := ReleaseResult{}
	err := state.UpdateRun(home, run, func(record *ledger.Object) error {
		workspace, err := filepath.EvalSymlinks(text(record.Get("workspace")))
		canonical, e := filepath.EvalSymlinks(root)
		if err != nil || e != nil || workspace != canonical || record.Get("status") != "active" {
			return fmt.Errorf("release requires this active run's workspace")
		}
		a, p, err := NoClockApproved(home, run, *record)
		if err != nil {
			return err
		}
		rows, err := SignedRows(home, run, *record)
		if err != nil {
			return err
		}
		module, ok := nextModule(p, rows)
		if !ok {
			if record.Get("mvp_no_clock_done") == true {
				return fmt.Errorf("all no-clock modules already released")
			}
			for i := len(rows) - 1; i >= 0; i-- {
				row := rows[i]
				if row["event"] == "mvp.released" && row["scope_sha"] == a.ScopeSHA {
					result.Tag, _ = row["tag"].(string)
					result.Commit, _ = row["commit"].(string)
					for _, m := range p.Modules {
						if m.Name == row["module"] {
							result.Blocks = append([]string{}, m.Blocks...)
						}
					}
					record.Set("mvp_release", ledger.ObjectFromMap(row))
					break
				}
			}
			return noClockFinish(home, run, record, rows, now)
		}
		result.Blocks = append([]string{}, module.Blocks...)
		index := 0
		for i, m := range p.Modules {
			if m.Name == module.Name {
				index = i + 1
			}
		}
		cfg, ok := Config(*record)
		if !ok {
			c := obj(record.Get("config"))
			cfg = obj(obj(c.Get("snapshots")).Get(text(c.Get("hash"))))
		}
		policy := obj(cfg.Get("mvp"))
		baseTag := text(obj(policy.Get("release")).Get("tag"))
		if baseTag == "" {
			baseTag = "mvp-1.0.0"
		}
		result.Tag = fmt.Sprintf("%s-module-%d", baseTag, index)
		// Resume an interrupted publication only for this module's signed intent.
		for i := len(rows) - 1; i >= 0; i-- {
			r := rows[i]
			if r["event"] != "mvp.release_intent" || r["scope_sha"] != a.ScopeSHA || r["module"] != module.Name || r["tag"] != result.Tag {
				continue
			}
			commit, _ := r["commit"].(string)
			if commit == "" {
				continue
			}
			tagged, e := releaseGit(root, nil, nil, "rev-parse", "--verify", "refs/tags/"+result.Tag)
			if e == nil && tagged == commit {
				if err = releaseClean(root, commit); err != nil {
					return err
				}
				result.Commit = commit
				return noClockReleaseRecord(home, run, record, result, a.ScopeSHA, module, p, rows, now)
			}
		}
		head, err := releaseGit(root, nil, nil, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		tree, err := releaseGit(root, nil, nil, "rev-parse", "HEAD^{tree}")
		if err != nil {
			return err
		}
		subjects := map[string]string{}
		for _, id := range module.Blocks {
			landed := ""
			for _, r := range rows {
				if r["block"] != id {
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
				return fmt.Errorf("module %s block %s has not landed", module.Name, id)
			}
			if _, err = releaseGit(root, nil, nil, "merge-base", "--is-ancestor", landed, head); err != nil {
				return fmt.Errorf("block %s is not landed in this history", id)
			}
			subjects[id], err = releaseGit(root, nil, nil, "show", "-s", "--format=%s", landed)
			if err != nil {
				return err
			}
		}
		if err = releaseClean(root, head); err != nil {
			return err
		}
		if !releaseFullGate(rows, tree, stamps) {
			return fmt.Errorf("a current full green gate run is required")
		}
		if _, err = releaseGit(root, nil, nil, "check-ref-format", "refs/tags/"+result.Tag); err != nil {
			return fmt.Errorf("invalid release tag")
		}
		if _, err = releaseGit(root, nil, nil, "show-ref", "--verify", "--quiet", "refs/tags/"+result.Tag); err == nil {
			return fmt.Errorf("release tag already exists")
		}
		check := obj(policy.Get("run_check"))
		command := text(check.Get("command"))
		timeout := text(check.Get("timeout"))
		if timeout == "" {
			timeout = "2m"
		}
		duration, err := time.ParseDuration(timeout)
		if err != nil || duration <= 0 {
			return fmt.Errorf("mvp.run_check.timeout must be positive")
		}
		if strings.TrimSpace(command) == "" {
			return fmt.Errorf("configure mvp.run_check.command")
		}
		if err = releaseCheck(root, command, duration); err != nil {
			return err
		}
		if err = releaseClean(root, head); err != nil {
			return err
		}
		path := filepath.Join(root, "CHANGELOG.md")
		info, err := os.Lstat(path)
		exists := err == nil
		mode := os.FileMode(0644)
		old := []byte{}
		if exists {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("CHANGELOG.md must be regular")
			}
			mode = info.Mode().Perm()
			old, err = os.ReadFile(path)
		} else if os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			return err
		}
		section := fmt.Sprintf("## [%s] - %s\n\n### Added\n\n", result.Tag, now.UTC().Format("2006-01-02"))
		for _, id := range module.Blocks {
			section += fmt.Sprintf("- %s: %s\n", id, strings.TrimPrefix(subjects[id], id+": "))
		}
		section += "\n"
		content := string(old)
		at := len(content)
		padded := "\n" + content
		if first := strings.Index(padded, "\n## "); first >= 0 {
			at = first
			if strings.HasPrefix(padded[first+1:], "## [Unreleased]") {
				if next := strings.Index(padded[first+2:], "\n## "); next >= 0 {
					at = first + 1 + next
				} else {
					at = len(content)
				}
			}
		}
		prefix := strings.TrimRight(content[:at], "\n")
		if prefix != "" {
			prefix += "\n\n"
		}
		result.Commit, err = releaseCommit(root, head, result.Tag, []byte(prefix+section+strings.TrimLeft(content[at:], "\n")), old, exists, mode, func(commit string) error {
			_, e := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "mvp.release_intent"}, {Key: "scope_sha", Value: a.ScopeSHA}, {Key: "module", Value: module.Name}, {Key: "tag", Value: result.Tag}, {Key: "commit", Value: commit}})
			return e
		})
		if err != nil {
			return err
		}
		return noClockReleaseRecord(home, run, record, result, a.ScopeSHA, module, p, rows, now)
	})
	return result, err
}

func noClockReleaseRecord(home, run string, record *ledger.Object, result ReleaseResult, sha string, module Module, p NoClockPlan, rows []map[string]any, now time.Time) error {
	at := now.UTC().Format(time.RFC3339Nano)
	row := ledger.Object{{Key: "event", Value: "mvp.released"}, {Key: "ts", Value: at}, {Key: "scope_sha", Value: sha}, {Key: "module", Value: module.Name}, {Key: "blocks", Value: result.Blocks}, {Key: "tag", Value: result.Tag}, {Key: "commit", Value: result.Commit}}
	if _, err := state.WriteSigned(home, run, row); err != nil {
		return err
	}
	record.Set("mvp_release", row)
	final := true
	for _, m := range p.Modules {
		if m.Name != module.Name && !releasedModule(rows, sha, m.Name) {
			final = false
		}
	}
	if final {
		return noClockFinish(home, run, record, rows, now)
	}
	return nil
}

// Recover completion after a signed final release but an interrupted run save.
func noClockFinish(home, run string, record *ledger.Object, rows []map[string]any, now time.Time) error {
	at := now.UTC().Format(time.RFC3339Nano)
	record.Set("mvp_no_clock_done", true)
	grant := obj(record.Get("autopilot")).Clone()
	if grant.Get("status") == "active" {
		signed := false
		for _, row := range rows {
			if row["event"] == "autopilot.expire" && row["grant_id"] == grant.Get("grant_id") && row["reason"] == "done" {
				signed = true
				if ts, ok := row["ts"].(string); ok {
					at = ts
				}
			}
		}
		if !signed {
			if _, err := state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "autopilot.expire"}, {Key: "grant_id", Value: grant.Get("grant_id")}, {Key: "reason", Value: "done"}, {Key: "ts", Value: at}}); err != nil {
				return err
			}
		}
		grant.Set("status", "expired")
		grant.Set("expired_at", at)
		grant.Set("done_at", at)
		record.Set("autopilot", grant)
	}
	return nil
}
