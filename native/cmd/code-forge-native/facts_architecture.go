package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/archdoc"
	"github.com/ricardov03/code-forge/native/config"
)

func fcScanDecision(s []rune) []fcMatch {
	matches := []fcMatch{}
	for i := 0; i < len(s); i++ {
		if i > 0 && fcWord(s[i-1]) {
			continue
		}
		if !strings.HasPrefix(string(s[i:]), "decision A") {
			continue
		}
		start := i + len("decision A")
		end := start
		for end < len(s) && fcDigit(s[end]) {
			end++
		}
		if end > start && s[start] != '0' && (end == len(s) || !fcWord(s[end])) {
			matches = append(matches, fcMatch{i, end})
			i = end - 1
		}
	}
	return matches
}

// Resolve within the snapshot; an absolute or escaping config path must
// never turn a delegate check into a read of the host filesystem.
func fcArchitectureSource(root string) (string, error) {
	cfg, _ := config.Load(root)
	file := architectureConfiguredFile(cfg)
	if file == "" {
		file = archdoc.DefaultFile
	}
	clean := filepath.Clean(file)
	if filepath.IsAbs(file) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("architecture.file must be relative to the project")
	}
	return filepath.Join(root, clean), nil
}

func fcArchitectureFact(base fcFact, root string) fcFact {
	file, err := fcArchitectureSource(root)
	if err == nil {
		var rows []archdoc.Decision
		rows, err = archdoc.Read(file)
		if err == nil {
			base.command = "code-forge architect check"
			base.tag = "NOT-FOUND"
			for _, d := range rows {
				if base.claim == "decision "+d.ID {
					base.excerpt = d.ID + " " + d.Status + ": " + d.Choice
					if d.Status == "accepted" {
						base.tag = "VERIFIED"
					}
					return base
				}
			}
			base.excerpt = "decision id absent from architecture file"
			return base
		}
	}
	why := err.Error()
	base.tag = "UNVERIFIABLE"
	base.why = &why
	return base
}
