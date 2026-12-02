package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestB1054FactsCopiesSpecsVerbatim(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	// Literal errors, markup, non-ASCII, a fence and CRLF are payload bytes.
	brief := []byte("Show exactly: `missing | account` — ñ.\r\n\r\nExample: ~~~spec\n{\"error\":\"Keep  two spaces\"}\n\nEnd without newline")
	base := fcWorkspace(t, "anthropic", string(brief))
	t.Setenv("FAKE_ANSWER", `{"facts":[]}`)
	code, out, e := runCaptured(t, "facts", "--brief", "brief.md", "--out", "spec.facts.md")
	if code != 0 {
		t.Fatalf("facts %d %s %s", code, out, e)
	}
	sheet, err := os.ReadFile(filepath.Join(base, "repo/spec.facts.md"))
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(sheet, []byte("\n## Specs\n"))
	if start < 0 {
		t.Fatal("facts sheet omitted Specs")
	}
	specs := sheet[start:]
	wantSource := fmt.Sprintf("Source: `brief.md` · sha256: `%x`", sha256.Sum256(brief))
	if !bytes.Contains(specs, []byte(wantSource)) {
		t.Fatalf("wrong source pointer/hash: %s", specs)
	}
	for _, id := range []string{"S1", "S2", "S3"} {
		if bytes.Count(specs, []byte("\n### "+id+"\n")) != 1 {
			t.Fatalf("missing/duplicate %s: %s", id, specs)
		}
	}
	lines := strings.Split(string(specs), "\n")
	fencePattern := regexp.MustCompile(`^(~{3,})spec$`)
	var copied []byte
	count := 0
	for i := 0; i < len(lines); i++ {
		m := fencePattern.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		first := i + 1
		i++
		for i < len(lines) && lines[i] != m[1] {
			i++
		}
		if i == len(lines) {
			t.Fatal("unterminated quote")
		}
		quote := strings.Join(lines[first:i], "\n")
		// The final newline separates payload from closing fence. Paragraph
		// delimiters remain inside each quote, so concatenation is byte-exact.
		copied = append(copied, []byte(quote)...)
		count++
	}
	if count != 3 || !bytes.Equal(copied, brief) {
		t.Fatalf("byte copy mismatch:\nwant %q\ngot  %q", brief, copied)
	}
}
