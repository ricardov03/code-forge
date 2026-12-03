// Package mvp contains the deterministic MVP run policy.
package mvp

import (
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
)

// Freeze records policy independently of reloadable project configuration.
// It is run state, not a user-editable config switch.
func Freeze(cfg ledger.Object) ledger.Object {
	return ledger.Object{{Key: "version", Value: 1}, {Key: "config", Value: clone(cfg)}, {Key: "tests", Value: true}, {Key: "security", Value: true}, {Key: "review", Value: true}, {Key: "hand_mutations", Value: false}}
}

func clone(o ledger.Object) ledger.Object {
	data, _ := ledger.Stringify(o, false)
	out, _ := ledger.DecodeObject(data)
	return out
}

// Config returns a fresh copy so callers cannot mutate the frozen policy.
func Config(record ledger.Object) (ledger.Object, bool) {
	p, ok := record.Get("mvp_profile").(ledger.Object)
	if !ok || record.Get("mode") != "mvp" {
		return nil, false
	}
	cfg, ok := p.Get("config").(ledger.Object)
	return clone(cfg), ok
}

// Select chooses the existing light/code kinds. Unknown ownership is full
// review: glob expansion could otherwise conceal a protected path.
func Select(record ledger.Object, files []string, lines int64, kind, level string) (string, string) {
	cfg, active := Config(record)
	if !active {
		return kind, level
	}
	high := obj(obj(obj(cfg.Get("proof")).Get("tiers")).Get("high")).Get("paths")
	paths, _ := high.([]any)
	full := len(files) == 0 || len(files) > 5 || lines > 200 || lines < 1
	for _, file := range files {
		if strings.ContainsAny(file, "*?[]{}") || owned.PathKind(text(record.Get("workspace")), file) == "dir" || strings.HasSuffix(file, "/") || protected(file) || owned.OwnsFile(paths, nil, file) {
			full = true
		}
		// Cover a directory owned without a trailing slash as well.
		for _, raw := range paths {
			if h, ok := raw.(string); ok && owned.OwnsFile([]any{file}, nil, h) {
				full = true
			}
		}
	}
	if full {
		if level < "L2" {
			level = "L2"
		}
		return "code", level
	}
	if kind == "trivial" && level == "L0" {
		return kind, level
	}
	if level < "L1" {
		level = "L1"
	}
	if kind == "" || kind == "code" || kind == "light" || kind == "trivial" {
		return "light", level
	}
	return kind, level
}

func obj(v any) ledger.Object { o, _ := v.(ledger.Object); return o }

// Keep conservative routing independent of the review engine (which imports
// blockopen). The engine remeasures risk again before any speed shortcut.
func protected(file string) bool {
	lower := strings.ToLower(strings.ReplaceAll(file, "\\", "/"))
	for _, word := range []string{"auth", "security", "secret", "credential", "crypto", "payment", "billing", "money", "invoice", "wallet", "transaction", "migration", "policy", "policies", "middleware"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

func text(v any) string { s, _ := v.(string); return s }
