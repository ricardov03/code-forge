package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/reviewq"
)

// A batch bridge for the legacy Python checker. Keep path semantics in the
// product packages used by close and review-file, not in a second matcher.
func ledgerRules(in io.Reader, out, stderr io.Writer) int {
	var request struct {
		Blocks map[string]struct {
			OwnedFiles []any          `json:"owned_files"`
			OwnedKinds map[string]any `json:"owned_kinds"`
		} `json:"blocks"`
		Files  map[string][]string `json:"files"`
		Config struct {
			Hash      string                    `json:"hash"`
			Snapshots map[string]map[string]any `json:"snapshots"`
			Pins      map[string]string         `json:"pins"`
		} `json:"config"`
	}
	fail := func(err error) int { fmt.Fprintln(stderr, "ledger rules:", err); return 2 }
	if err := json.NewDecoder(in).Decode(&request); err != nil {
		return fail(err)
	}
	var cfg map[string]any
	if hash := request.Config.Hash; hash != "" {
		if pin := request.Config.Pins[""]; pin != "" {
			hash = pin
		}
		cfg = request.Config.Snapshots[hash]
		if cfg == nil || config.Hash(cfg) != hash {
			// review-file disables exclusions on a corrupt frozen snapshot.
			cfg = map[string]any{"review": map[string]any{"exclude": []any{}}}
		}
	}
	type ruling struct {
		Owned    bool `json:"owned"`
		Excluded bool `json:"excluded"`
	}
	results := map[string]map[string]ruling{}
	for id, files := range request.Files {
		entry := request.Blocks[id]
		kinds := ledger.Object{}
		for path, kind := range entry.OwnedKinds {
			kinds.Set(path, kind)
		}
		results[id] = map[string]ruling{}
		for _, file := range files {
			rule, supported := reviewq.Exclusion(cfg, file)
			if !supported {
				return fail(fmt.Errorf("invalid review.exclude in run snapshot"))
			}
			results[id][file] = ruling{owned.OwnsFile(entry.OwnedFiles, kinds, file), rule != ""}
		}
	}
	if err := json.NewEncoder(out).Encode(results); err != nil {
		return fail(err)
	}
	return 0
}
