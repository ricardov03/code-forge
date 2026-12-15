package gatecheck

import (
	"strings"
	"testing"
)

func TestB1354NodeTemplateAndCommentKeepReadsScanned(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	key := "x.k" + "ey"
	cases := []struct {
		name, script string
		want         int
	}{
		{"template", "const note = `writeFileSync(out, \"`; fs.readFileSync('" + key + "'); const tail = `\"`;", 1},
		{"line comment", "// writeFileSync(out, \"\"\"\nfs.readFileSync('" + key + "'); // \"\"\"", 1},
		{"block comment", "/* writeFileSync(out, \" */ fs.readFileSync('" + key + "'); /* \" */", 1},
		{"plain payload", "fs.writeFileSync(out, \"" + key + "\")", 0},
		{"markers inside payload", "fs.writeFileSync(out, \"" + key + " ` // /*\")", 0},
	}
	for _, tc := range cases {
		for _, mode := range []string{"inline", "heredoc"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				command := "node -e '" + strings.ReplaceAll(tc.script, "'", "'\"'\"'") + "'"
				if mode == "heredoc" {
					command = "node - <<'EOF'\n" + tc.script + "\nEOF"
				}
				hits, ok := Transcript(b1173JSONL(t, command))
				if !ok || len(hits) != tc.want {
					t.Fatalf("Transcript = %v, supported=%v; want %d sensitive-path-read hits", hits, ok, tc.want)
				}
				for _, hit := range hits {
					if hit.Code != "rule_break" || !strings.HasSuffix(hit.Detail, ": sensitive-path-read") {
						t.Fatalf("unexpected blocker: %+v", hit)
					}
				}
			})
		}
	}
}
