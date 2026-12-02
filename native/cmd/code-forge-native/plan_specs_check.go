package main

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

var planSpecID = regexp.MustCompile(`\bS[1-9][0-9]*\b`)
var planSpecHeading = regexp.MustCompile(`^### (S[1-9][0-9]*)$`)
var planSpecFence = regexp.MustCompile(`^(~{3,})spec$`)

type planSpec struct{ id, quote string }

// Quotes are read from raw bytes, not the Markdown section parser: that
// parser normalizes CRLF, whereas a spec is an exact source excerpt.
func planReadSpecs(text string) ([]planSpec, []string, bool) {
	lines := strings.SplitAfter(text, "\n")
	specs := []planSpec{}
	errs := []string{}
	seen := map[string]bool{}
	active := false
	present := false
	pending := ""
	fence := ""
	var quote strings.Builder
	outsideFence := ""
	for _, raw := range lines {
		line := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
		if fence != "" {
			if line == fence {
				payload := quote.String()
				if !strings.HasSuffix(payload, "\n") {
					errs = append(errs, "Specs: "+pending+" quote needs a closing delimiter")
				} else {
					payload = strings.TrimSuffix(payload, "\n")
				}
				specs = append(specs, planSpec{pending, payload})
				pending = ""
				fence = ""
				quote.Reset()
			} else {
				quote.WriteString(raw)
			}
			continue
		}
		if !active {
			if outsideFence != "" {
				if planMarkdownFenceClose(line, outsideFence) {
					outsideFence = ""
				}
				continue
			}
			if delimiter, ok := planMarkdownFence(line); ok {
				outsideFence = delimiter
				continue
			}
			if line == "## Specs" {
				active = true
				present = true
			}
			continue
		}
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ") {
			break
		}
		if m := planSpecHeading.FindStringSubmatch(line); m != nil {
			if pending != "" {
				errs = append(errs, "Specs: "+pending+" has no verbatim quote")
			}
			pending = m[1]
			if seen[pending] {
				errs = append(errs, "Specs: duplicate "+pending)
			}
			seen[pending] = true
			continue
		}
		if m := planSpecFence.FindStringSubmatch(line); m != nil {
			if pending == "" {
				errs = append(errs, "Specs: quote needs an S# heading")
				continue
			}
			fence = m[1]
			continue
		}
	}
	if fence != "" {
		errs = append(errs, "Specs: unterminated quote for "+pending)
	} else if pending != "" {
		errs = append(errs, "Specs: "+pending+" has no verbatim quote")
	}
	if present && len(specs) == 0 {
		errs = append(errs, "Specs: no S# clauses")
	}
	return specs, errs, present
}

// Recognize fenced code in Markdown so quoted tables and headings cannot
// become executable plan structure. Closing fences have no language suffix.
func planMarkdownFence(line string) (string, bool) {
	line = strings.TrimLeft(line, " ")
	if len(line) < 3 || (line[0] != '~' && line[0] != '`') {
		return "", false
	}
	n := 0
	for n < len(line) && line[n] == line[0] {
		n++
	}
	if n < 3 {
		return "", false
	}
	return line[:n], true
}

func planCheckSpecs(text string, blocks []planBlock, brief []byte, hasBrief bool) []string {
	specs, errs, present := planReadSpecs(text)
	anyCitation := false
	for _, b := range blocks {
		anyCitation = anyCitation || planSpecID.MatchString(b.acceptance)
	}
	// Existing plans without specs retain their pre-spec validation rules.
	if !present && !anyCitation {
		return nil
	}
	byID := map[string]bool{}
	used := map[string]bool{}
	for _, s := range specs {
		byID[s.id] = true
		if !hasBrief {
			errs = append(errs, "Specs: cannot verify "+s.id+" without the facts brief")
		} else if s.quote == "" || !bytes.Contains(brief, []byte(s.quote)) {
			errs = append(errs, "Specs: "+s.id+" quote is not in brief")
		}
	}
	for _, b := range blocks {
		for _, clause := range splitClauses(b.acceptance) {
			ids := planSpecID.FindAllString(clause, -1)
			if len(ids) == 0 {
				errs = append(errs, fmt.Sprintf("block %s: acceptance clause must cite S#: %s", b.id, clause))
			}
			for _, id := range ids {
				if !byID[id] {
					errs = append(errs, "block "+b.id+": missing "+id+" in Specs")
				} else {
					used[id] = true
				}
			}
		}
	}
	for _, s := range specs {
		if !used[s.id] {
			errs = append(errs, "Specs: uncited "+s.id)
		}
	}
	return errs
}

func planMarkdownFenceClose(line, fence string) bool {
	line = strings.TrimSpace(line)
	delimiter, ok := planMarkdownFence(line)
	return ok && delimiter[0] == fence[0] && len(delimiter) >= len(fence) && strings.TrimSpace(line[len(delimiter):]) == ""
}
