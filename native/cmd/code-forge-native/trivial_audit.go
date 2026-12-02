package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/filelock"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
	"github.com/ricardov03/code-forge/native/yamledit"
)

// The first 64 SHA-256 bits modulo ten select a reproducible 1-in-10 sample.
func trivialSample(project, run, id string) bool {
	sum := sha256.Sum256([]byte(project + "\x00" + run + "\x00" + id))
	return binary.BigEndian.Uint64(sum[:8])%10 == 0
}

func trivialAuditLanded(home, run, root string, ids []string) error {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return err
	}
	return trivialAuditEntries(home, run, root, ids, record)
}

func trivialAuditEntries(home, run, root string, ids []string, record ledger.Object) error {
	project := blockString(record.Get("project"))
	key, err := blockclose.ReadKey(home, run)
	if err != nil {
		return err
	}
	var auditErr error
	for _, id := range ids {
		entry := blockObject(blockObject(record.Get("blocks")).Get(id))
		if entry.Get("kind") != "trivial" {
			continue
		}
		// The exact landed commit is stable even if a later block changes this file.
		marker := blockObject(entry.Get("landed"))
		commit := blockString(marker.Get("commit"))
		if commit == "" {
			commit = blockString(marker.Get("merge"))
		}
		if commit == "" {
			commit, err = gitx.Run(root, "rev-parse", "HEAD")
			if err != nil {
				return err
			}
			commit = strings.TrimSpace(commit)
		}
		err = filelock.WithLock("trivial-audit:"+project+"\x00"+run+"\x00"+id+"\x00"+commit, func() error {
			rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), project)
			if err != nil {
				return err
			}
			for _, v := range rows {
				r, ok := v.(map[string]any)
				if !ok || r["run"] != run || r["block"] != id || r["commit"] != commit || r["event"] != "trivial.audit" || !gatecheck.Verified(r, key) {
					continue
				}
				if r["selected"] == false || r["status"] == "reviewed" {
					findings, _ := r["findings"].([]any)
					if r["selected"] == true && len(findings) > 0 {
						if err := trivialDisable(home, run, root, id, commit); err != nil {
							return err
						}
						return fmt.Errorf("trivial audit %s has escaped findings; repair them before continuing", id)
					}
					if r["selected"] == true && r["approved"] != true {
						return fmt.Errorf("trivial full audit %s did not approve the content", id)
					}
					return nil
				}
			}
			row := ledger.Object{{Key: "event", Value: "trivial.audit"}, {Key: "block", Value: id}, {Key: "commit", Value: commit}, {Key: "selected", Value: trivialSample(project, run, id)}}
			if !trivialSample(project, run, id) {
				_, err := state.WriteSigned(home, run, row)
				return err
			}
			result, hashes, err := trivialFullAudit(home, run, root, id, commit, entry, project)
			if err != nil {
				return err
			}
			row.Set("status", result.Get("status"))
			row.Set("approved", result.Get("approved"))
			row.Set("findings", result.Get("findings"))
			row.Set("content_hashes", hashes)
			findings, _ := result.Get("findings").([]any)
			row.Set("approved", result.Get("approved") == true && len(findings) == 0)
			// Record findings before changing config: an edit failure must not lose evidence.
			if _, err := state.WriteSigned(home, run, row); err != nil {
				return err
			}
			// Even advisory escaped findings end the shortcut for this project.
			if result.Get("status") == "reviewed" && len(findings) > 0 {
				if err := trivialDisable(home, run, root, id, commit); err != nil {
					return err
				}
			}

			if result.Get("status") != "reviewed" {
				return fmt.Errorf("trivial audit %s unavailable; promoted content needs a full audit retry", id)
			}
			if len(findings) > 0 {
				return fmt.Errorf("trivial audit %s found escaped findings; project trivial lane disabled", id)
			}
			if result.Get("approved") != true {
				return fmt.Errorf("trivial full audit %s did not approve the content", id)
			}
			return nil
		}, filelock.Options{})
		if err != nil && auditErr == nil {
			auditErr = err
		}
	}
	return auditErr
}

func trivialFullAudit(home, run, root, id, commit string, entry ledger.Object, project string) (ledger.Object, ledger.Object, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return nil, nil, err
	}
	runRoot, err := contextRunRoot(run, nil)
	if err != nil {
		return nil, nil, err
	}
	parent, err := os.MkdirTemp(runRoot, "trivial-audit-")
	if err != nil {
		return nil, nil, err
	}
	tree := filepath.Join(parent, "tree")
	if _, err := gitx.Run(root, "worktree", "add", "--detach", tree, commit); err != nil {
		return nil, nil, err
	}
	defer func() {
		if _, err := gitx.Run(root, "worktree", "remove", tree); err != nil {
			fmt.Fprintf(safeStderr, "trivial audit: kept checkout %s: %v\n", tree, err)
		}
	}()
	base := blockString(entry.Get("base_sha"))
	if base == "" {
		return nil, nil, fmt.Errorf("trivial audit needs block base")
	}
	changed, err := gitx.ChangedFiles(tree, base)
	if err != nil {
		return nil, nil, err
	}
	files := []string{}
	hashes := ledger.Object{}
	for _, file := range changed {
		if gatecheck.Owns("", entry, file) {
			files = append(files, file)
			hash, err := gitx.ContentHash(tree, file)
			if err != nil {
				return nil, nil, err
			}
			hashes.Set(file, hash)
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("trivial audit %s has no changed owned files", id)
	}
	write := func(row ledger.Object) error {
		row = row.Clone()
		row.Set("block", id)
		row.Set("source", "trivial-audit")
		row.Set("commit", commit)
		_, err := state.WriteSigned(home, run, row)
		return err
	}
	opts := session.Opts{Cfg: cfg, Run: &run, Block: &id, Slug: project, RunRoot: runRoot, TimeoutMs: 300000}
	deps := session.Deps{Home: home, RunID: run, Stderr: safeStderr, WriteRow: write, RunRoot: func() (string, error) { return runRoot, nil }, PidsRoot: func() (string, error) { return runRoot, nil }}
	result, err := worker.FullTrivialAudit(review.LightInput{RepoRoot: tree, Files: files, Base: base, Cfg: cfg, WorkDir: filepath.Join(parent, "packets")}, review.Deps{Spawn: session.ReviewSpawn(opts, deps), WriteRow: write})
	return result, hashes, err
}

func trivialDisable(home, run, root, id, commit string) error {
	file := filepath.Join(config.ProjectRootFor(root), config.Filename)
	return filelock.WithLock("trivial-switch:"+file, func() error {
		record, err := state.ReadRun(home, run)
		if err != nil {
			return err
		}
		key, err := blockclose.ReadKey(home, run)
		if err != nil {
			return err
		}
		rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge/ledger"), blockString(record.Get("project")))
		if err != nil {
			return err
		}
		for _, v := range rows {
			r, ok := v.(map[string]any)
			if ok && r["run"] == run && r["block"] == id && r["commit"] == commit && r["event"] == "trivial.disabled" && gatecheck.Verified(r, key) {
				return nil
			}
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		text, err := trivialDisableText(data)
		if err != nil {
			return err
		}
		info, err := os.Stat(file)
		if err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(file), ".trivial-disabled-")
		if err != nil {
			return err
		}
		name := tmp.Name()
		defer os.Remove(name)
		if err := tmp.Chmod(info.Mode().Perm()); err != nil {
			tmp.Close()
			return err
		}
		if _, err := tmp.WriteString(text); err != nil {
			tmp.Close()
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := os.Rename(name, file); err != nil {
			return err
		}
		_, err = state.WriteSigned(home, run, ledger.Object{{Key: "event", Value: "trivial.disabled"}, {Key: "block", Value: id}, {Key: "commit", Value: commit}, {Key: "reason", Value: "escaped full-audit finding"}, {Key: "config", Value: "trivial.enabled: false"}})
		return err
	}, filelock.Options{})
}

// Combine finish supplies the lane commits instead of auditing a later tip's
// version. This also runs on an already-promoted finish to retry unavailable audits.
func trivialAuditCombined(home, run, root string, lanes []string) error {
	var auditErr error
	for _, laneID := range lanes {
		if err := trivialAuditLane(home, root, laneID); err != nil && auditErr == nil {
			auditErr = err
		}
	}
	return auditErr
}

func trivialAuditLane(home, root, laneID string) error {
	record, err := state.ReadRun(home, laneID)
	if err != nil {
		return err
	}
	hasTrivial := false
	for _, f := range blockObject(record.Get("blocks")) {
		if blockObject(f.Value).Get("kind") == "trivial" {
			hasTrivial = true
		}
	}
	if !hasTrivial {
		return nil
	}
	lane, err := laneVerify(home, laneID)
	if err != nil {
		return err
	}
	blocks := blockObject(record.Get("blocks"))
	ids := []string{}
	for _, b := range lane.blocks {
		if b.entry.Get("kind") != "trivial" {
			continue
		}
		entry := b.entry.Clone()
		entry.Set("landed", ledger.Object{{Key: "commit", Value: b.last}})
		blocks.Set(b.id, entry)
		ids = append(ids, b.id)
	}
	record.Set("blocks", blocks)
	return trivialAuditEntries(home, laneID, root, ids, record)
}

// Preserve mapping order/comments for JSON and flow-style YAML when the
// usual block-mapping splicer cannot edit the project's chosen layout.
func trivialDisableText(data []byte) (string, error) {
	if text, err := yamledit.SetOrSplice(string(data), []string{"trivial", "enabled"}, false); err == nil {
		return text, nil
	}
	if json.Valid(data) {
		obj, err := ledger.DecodeObject(data)
		if err != nil {
			return "", err
		}
		trivial := blockObject(obj.Get("trivial")).Clone()
		trivial.Set("enabled", false)
		obj.Set("trivial", trivial)
		out, err := ledger.Stringify(obj, true)
		return string(out) + "\n", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("trivial switch needs a config mapping")
	}
	root := doc.Content[0]
	var trivial *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "trivial" {
			trivial = root.Content[i+1]
			if trivial.Kind == yaml.AliasNode {
				plain, _, err := config.ParseTextOrdered(string(data), config.Filename)
				if err != nil {
					return "", err
				}
				encoded, err := yaml.Marshal(plain["trivial"])
				if err != nil {
					return "", err
				}
				var copy yaml.Node
				if err := yaml.Unmarshal(encoded, &copy); err != nil {
					return "", err
				}
				trivial = copy.Content[0]
				root.Content[i+1] = trivial
			}
			break
		}
	}
	if trivial == nil {
		trivial = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "trivial"}, trivial)
	}
	if trivial.Kind != yaml.MappingNode {
		return "", fmt.Errorf("trivial switch needs a mapping")
	}
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
	found := false
	for i := 0; i+1 < len(trivial.Content); i += 2 {
		if trivial.Content[i].Value == "enabled" {
			value.HeadComment = trivial.Content[i+1].HeadComment
			value.LineComment = trivial.Content[i+1].LineComment
			value.FootComment = trivial.Content[i+1].FootComment
			trivial.Content[i+1] = value
			found = true
			break
		}
	}
	if !found {
		trivial.Content = append(trivial.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "enabled"}, value)
	}
	out, err := yaml.Marshal(&doc)
	return string(out), err
}
