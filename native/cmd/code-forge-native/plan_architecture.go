package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/archdoc"
)

var architectureID = regexp.MustCompile(`\bA[1-9][0-9]*\b`)

func architectureConfiguredFile(cfg map[string]any) string {
	section, _ := cfg["architecture"].(map[string]any)
	file, _ := section["file"].(string)
	return file
}

func planArchitectureErrors(root, text string, cfg map[string]any) []string {
	file := architectureConfiguredFile(cfg)
	if file == "" {
		return nil
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	rows, err := archdoc.Read(file)
	if err != nil {
		return []string{fmt.Sprintf("architecture: %v; run code-forge architect first", err)}
	}
	_, sections, _ := parsePlan(text)
	cited := map[string]bool{}
	for _, sec := range sections {
		heading := strings.ToLower(sec.title)
		if strings.Contains(heading, "architecture decision") {
			for _, id := range architectureID.FindAllString(sec.body, -1) {
				cited[id] = true
			}
		}
	}
	byID := map[string]archdoc.Decision{}
	for _, d := range rows {
		byID[d.ID] = d
	}
	errs := []string{}
	// File order and textual citation order make diagnostics deterministic.
	for _, id := range architectureID.FindAllString(text, -1) {
		if cited[id] {
			if _, ok := byID[id]; !ok {
				errs = append(errs, "architecture: unknown decision "+id)
				delete(cited, id)
			}
		}
	}
	for _, d := range rows {
		if !d.DoNotRevisit || len(d.Forbid) == 0 {
			continue
		}
		superseded := false
		seen := map[string]bool{}
		currentNumber, _ := strconv.Atoi(strings.TrimPrefix(d.ID, "A"))
		for next := d.SupersededBy; next != "" && !seen[next]; next = byID[next].SupersededBy {
			seen[next] = true
			n, _ := strconv.Atoi(strings.TrimPrefix(next, "A"))
			if cited[next] && n > currentNumber {
				superseded = true
			}
		}
		if superseded {
			continue
		}
		for _, pattern := range d.Forbid {
			compiled, err := regexp.Compile("(?i)" + pattern)
			if err != nil {
				errs = append(errs, "architecture: "+d.ID+" invalid forbid pattern")
				continue
			}
			if compiled.MatchString(text) {
				errs = append(errs, "architecture: plan violates "+d.ID+" forbid: "+pattern)
				break
			}
		}
	}
	return errs
}
