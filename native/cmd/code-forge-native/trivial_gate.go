package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/queue"
	"github.com/ricardov03/code-forge/native/ticket"
)

// Regression clauses use B1034's textual regression: interface. Neither
// changed-file discovery nor a missing test may widen a trivial gate.
func trivialNamedSelection(cwd, module string, block ledger.Object, listed []string) (*gatesNamedSelection, error) {
	wanted, behaviour, regression := map[string]bool{}, map[string]bool{}, map[string]bool{}
	clauses, _ := block.Get("acceptance").([]any)
	for _, c := range clauses {
		clause := blockObject(c)
		reg := strings.HasPrefix(strings.ToLower(strings.TrimSpace(blockString(clause.Get("clause")))), "regression:")
		tests, _ := clause.Get("tests").([]any)
		for _, v := range tests {
			s, ok := v.(string)
			if !ok || !regexp.MustCompile(`^Test[A-Z0-9_][A-Za-z0-9_]*$`).MatchString(s) {
				return nil, fmt.Errorf("trivial gate requires exact named Test ids")
			}
			wanted[s] = true
			if reg {
				regression[s] = true
			} else {
				behaviour[s] = true
			}
		}
	}
	if len(behaviour) != 1 || len(regression) == 0 {
		return nil, fmt.Errorf("trivial gate requires one named behaviour test and a regression: clause with named tests")
	}
	found := map[string]bool{}
	packages := map[string]*gatesNamedPackage{}
	for _, file := range listed {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		abs := filepath.Join(cwd, filepath.FromSlash(file))
		rel, err := filepath.Rel(module, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		names, err := gatesGoTestNames(abs)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if !wanted[name] {
				continue
			}
			if found[name] {
				return nil, fmt.Errorf("trivial test %s is ambiguous across packages", name)
			}
			found[name] = true
			pkg := "./" + filepath.ToSlash(filepath.Dir(rel))
			if pkg == "./." {
				pkg = "."
			}
			if packages[pkg] == nil {
				packages[pkg] = &gatesNamedPackage{Package: pkg, File: file}
			}
			packages[pkg].Names = append(packages[pkg].Names, name)
		}
	}
	out := &gatesNamedSelection{Module: module}
	for name := range wanted {
		if !found[name] {
			return nil, fmt.Errorf("trivial named test %s was not found; no package fallback", name)
		}
		out.Names = append(out.Names, name)
	}
	for _, p := range packages {
		sort.Strings(p.Names)
		out.Packages = append(out.Packages, *p)
	}
	sort.Strings(out.Names)
	sort.Slice(out.Packages, func(i, j int) bool { return out.Packages[i].Package < out.Packages[j].Package })
	return out, nil
}

// Publishing before the test command starts lets the existing worker run the
// quick batch concurrently. Close still joins results and verifies signatures
// and the current bytes independently of the gate's success.
func trivialQueueReviews(cwd, root, run, id string, entry ledger.Object) error {
	base := blockString(entry.Get("base_sha"))
	if base == "" {
		return fmt.Errorf("trivial block needs its recorded base")
	}
	changed, err := gitx.ChangedFiles(cwd, base)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".code-forge", "queue")
	for _, file := range changed {
		if !gatecheck.Owns("", entry, file) {
			continue
		}
		hash, err := gitx.ContentHash(cwd, file)
		if err != nil {
			return err
		}
		p := ticket.Parts{Run: run, Block: id, File: file, ContentHash: hash}
		if cwd != root {
			p.Tree = &cwd
		}
		if rev, ok := entry.Get("acceptance_revision").(string); ok {
			p.AcceptanceRevision = &rev
		}
		p, identity, err := queue.Resolve(dir, p, nil)
		if err != nil {
			return err
		}
		if err := queue.Publish(dir, p, identity, time.Now()); err != nil {
			return err
		}
	}
	return nil
}

func trivialWarmPrompt(root, run, id string, entry ledger.Object, cfg map[string]any, slug string) (string, error) {
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	result, err := contextpack.Assemble(root, run, id, entry, cfg, "", bin, version)
	if err != nil {
		return "", err
	}
	var tmp *string
	if s, ok := blockMap(cfg["tmp"])["root"].(string); ok {
		tmp = &s
	}
	runRoot, err := contextRunRoot(run, tmp)
	if err != nil {
		return "", err
	}
	result.Path = filepath.Join(runRoot, "context", id+".md")
	last, err := contextpack.LastPack(os.Getenv("HOME"), run, slug, id)
	if err != nil {
		return "", err
	}
	message, err := contextpack.Publish(os.Getenv("HOME"), run, id, result, last)
	if err != nil {
		return "", err
	}
	if message != "" {
		return "", fmt.Errorf("%s", strings.TrimSpace(message))
	}
	return result.Text, nil
}
