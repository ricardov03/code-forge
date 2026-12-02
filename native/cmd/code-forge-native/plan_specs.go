package main

import (
	"bytes"
	"fmt"
	"strings"
)

// planRenderSpecs preserves every brief byte, including paragraph delimiters,
// CRLFs and a missing final newline. An extra newline belongs to the fence,
// not the quote. Each source paragraph gets a stable sequential S id.
func planRenderSpecs(brief []byte, ref, sha string) string {
	fence := "~~~"
	for bytes.Contains(brief, []byte(fence)) {
		fence += "~"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "\n## Specs\n\nSource: `%s` · sha256: `%s`\n", ref, sha)
	id := 0
	for _, clause := range planSpecParagraphs(brief) {
		if len(clause) == 0 {
			continue
		}
		id++
		fmt.Fprintf(&out, "\n### S%d\n\n%sspec\n", id, fence)
		out.Write(clause)
		out.WriteString("\n" + fence + "\n")
	}
	return out.String()
}

// Keep every blank-line delimiter with the preceding paragraph, including
// CRLF and whitespace-only lines. Leading blanks belong to the first quote.
func planSpecParagraphs(brief []byte) [][]byte {
	clauses := [][]byte{}
	start, offset := 0, 0
	hasText, blank := false, false
	for _, line := range bytes.SplitAfter(brief, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			if hasText && blank {
				clauses = append(clauses, brief[start:offset])
				start = offset
			}
			hasText, blank = true, false
		} else if hasText {
			blank = true
		}
		offset += len(line)
	}
	if start < len(brief) {
		clauses = append(clauses, brief[start:])
	}
	return clauses
}
